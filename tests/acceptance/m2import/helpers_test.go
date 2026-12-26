// Package m2import holds the acceptance tests for the import part of milestone
// M2 (design §6.4). The owner reviews them as the definition of "correct";
// after that, agents may not edit them.
//
// All data is made up. Dates are in 2026 because periods need the holiday
// calendar.
package m2import

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
)

// --- A made-up card company ---------------------------------------------------

// card is a plugin for made-up files. The first line is "TESTCARD". Every other
// line is: account,date,amount,currency,description,ID,flags
// The flags are "" (the file does not say), "in", "out" (of totals), "transfer".
// A month in the file name (card_2026-11.csv, or "card_2026-11 (1).csv" for a
// second download) is the Coverage.
type card struct {
	id        string
	missLine  int    // a bug: this line is silently left out
	failLine  int    // a bug: this line cannot be read
	whileRead func() // runs in the middle of Parse
}

const firstLine = "TESTCARD"

var monthInName = regexp.MustCompile(`^card_([0-9]{4}-[0-9]{2})( \([0-9]\))?\.csv$`)

func (c card) Info() pluginkit.Info {
	return pluginkit.Info{ID: c.id, Name: "Test Card", Kind: pluginkit.KindCard}
}

func (c card) Detect(name string, head []byte) bool {
	return strings.HasPrefix(name, "card") && strings.HasSuffix(name, ".csv") &&
		bytes.HasPrefix(head, []byte(firstLine))
}

func (c card) Parse(r io.Reader, name string) (*pluginkit.Result, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, errors.New("cannot read the file")
	}
	if c.whileRead != nil {
		c.whileRead()
	}
	res := &pluginkit.Result{}
	if m := monthInName.FindStringSubmatch(name); m != nil {
		p, err := pluginkit.ParsePeriod(m[1])
		if err != nil {
			return nil, err
		}
		next := p.Next()
		res.Coverage = &pluginkit.DateRange{
			From: pluginkit.Date{Year: p.Year, Month: p.Month, Day: 1},
			To:   pluginkit.Date{Year: next.Year, Month: next.Month, Day: 1}.AddDays(-1),
		}
	}
	for i, text := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		line := i + 1
		if line == 1 || line == c.missLine {
			continue
		}
		f, err := csv.NewReader(strings.NewReader(text)).Read()
		if err != nil || len(f) != 7 || line == c.failLine {
			return nil, fmt.Errorf("line %d: cannot be read", line)
		}
		date, err := pluginkit.ParseDate(f[1], "2006-01-02")
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		minor, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("line %d: not an amount", line)
		}
		yes, no := true, false
		var hints pluginkit.Hints
		switch f[6] {
		case "in":
			hints = pluginkit.Hints{IncludeInTotals: &yes, IsTransfer: &no}
		case "out":
			hints = pluginkit.Hints{IncludeInTotals: &no, IsTransfer: &no}
		case "transfer":
			hints = pluginkit.Hints{IncludeInTotals: &yes, IsTransfer: &yes}
		}
		res.Transactions = append(res.Transactions, pluginkit.Transaction{
			Line: line, AccountRef: f[0], Date: date,
			Amount:      pluginkit.Money{Minor: minor, Currency: f[3]},
			Description: f[4], ExternalID: f[5], Hints: hints,
		})
	}
	return res, nil
}

// buy is one line of a file: spending on card A in November 2026.
func buy(day, yen int, shop string) string { return buyFlag(day, yen, shop, "") }

func buyFlag(day, yen int, shop, flag string) string {
	return fmt.Sprintf("CARD-A,2026-11-%02d,%d,JPY,%s,,%s", day, -yen, shop, flag)
}

func buyID(day, yen int, shop, id string) string {
	return fmt.Sprintf("CARD-A,2026-11-%02d,%d,JPY,%s,%s,in", day, -yen, shop, id)
}

func content(lines ...string) string {
	return strings.Join(append([]string{firstLine}, lines...), "\n") + "\n"
}

// --- A data folder ------------------------------------------------------------

const defaultConfig = `{
  "accounts": [
    {"id": "card_a", "name": "Example Card A", "institution": "Example Cards", "kind": "card", "currency": "JPY", "is_liability": true},
    {"id": "card_b", "name": "Example Card B", "institution": "Example Cards", "kind": "card", "currency": "JPY", "is_liability": true}
  ],
  "account_refs": [
    {"plugin": "test_card", "ref": "CARD-A", "account": "card_a"},
    {"plugin": "test_card", "ref": "CARD-B", "account": "card_b"}
  ],
  "period": {"start_day": 1, "shift": "none"}
}`

type world struct {
	t         *testing.T
	dir       string // the data folder
	downloads string // a folder outside it
	store     *store.Store
	options   importer.Options
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), downloads: t.TempDir()}
	w.options.Plugins = []pluginkit.Plugin{card{id: "test_card"}}
	w.write(filepath.Join(w.dir, "kv.json"), defaultConfig)
	w.store = w.open()
	return w
}

func (w *world) open() *store.Store {
	w.t.Helper()
	s, err := openStore(w.dir)
	if err != nil {
		w.t.Fatalf("open: %v", err)
	}
	w.t.Cleanup(func() { s.Close() })
	return s
}

func openStore(dir string) (*store.Store, error) {
	cfg, err := config.Load(dir)
	if err != nil {
		return nil, err
	}
	return store.Open(dir, cfg)
}

// reopen closes the store, replaces kv.json, and opens the store again.
func (w *world) reopen(kvJSON string) error {
	w.t.Helper()
	if w.store != nil {
		if err := w.store.Close(); err != nil {
			w.t.Fatalf("close: %v", err)
		}
		w.store = nil
	}
	w.write(filepath.Join(w.dir, "kv.json"), kvJSON)
	s, err := openStore(w.dir)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { s.Close() })
	w.store = s
	return nil
}

func (w *world) write(path, text string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// download makes a file outside the data folder and returns its path.
func (w *world) download(name string, lines ...string) string {
	w.t.Helper()
	path := filepath.Join(w.downloads, name)
	w.write(path, content(lines...))
	return path
}

func (w *world) inboxPath(name string) string { return filepath.Join(w.dir, "inbox", name) }

// putInInbox makes a file in the inbox.
func (w *world) putInInbox(name string, lines ...string) {
	w.t.Helper()
	w.write(w.inboxPath(name), content(lines...))
}

func (w *world) archivePath(name string, lines ...string) string {
	sum := sha256.Sum256([]byte(content(lines...)))
	return filepath.Join(w.dir, "raw", hex.EncodeToString(sum[:]), name)
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// load imports one file and checks that the report covers every row in it.
func (w *world) load(name string, lines ...string) importer.FileReport {
	w.t.Helper()
	return w.loadWith(w.options, name, lines...)
}

func (w *world) again(name string, lines ...string) importer.FileReport {
	w.t.Helper()
	o := w.options
	o.Again = true
	return w.loadWith(o, name, lines...)
}

func (w *world) loadWith(o importer.Options, name string, lines ...string) importer.FileReport {
	w.t.Helper()
	reports, err := importer.Files(w.store, []string{w.download(name, lines...)}, o)
	if err != nil {
		w.t.Fatalf("import %s: %v", name, err)
	}
	if len(reports) != 1 {
		w.t.Fatalf("import %s: %d reports, want 1", name, len(reports))
	}
	r := reports[0]
	rows := len(lines)
	if o.Plugins[0].(card).missLine > 0 {
		rows--
	}
	if r.Status != importer.Imported {
		rows = 0
	}
	if sum := r.Inserted + r.AlreadyStored + r.Different + r.SkippedByCutover; sum != rows {
		w.t.Errorf("import %s: the report covers %d rows, want %d", name, sum, rows)
	}
	return r
}

func (w *world) inbox() []importer.FileReport {
	w.t.Helper()
	reports, err := importer.Inbox(w.store, w.options)
	if err != nil {
		w.t.Fatalf("inbox: %v", err)
	}
	return reports
}

// inboxOne is inbox for exactly one file.
func (w *world) inboxOne() importer.FileReport {
	w.t.Helper()
	reports := w.inbox()
	if len(reports) != 1 {
		w.t.Fatalf("inbox: %d reports, want 1", len(reports))
	}
	return reports[0]
}

// reportFor returns the report for a file. The order of reports is not fixed.
func reportFor(t *testing.T, reports []importer.FileReport, name string) importer.FileReport {
	t.Helper()
	for _, r := range reports {
		if r.File == name {
			return r
		}
	}
	t.Fatalf("no report for %s", name)
	return importer.FileReport{}
}

// want checks a report. The counts are inserted, already stored, different.
func want(t *testing.T, r importer.FileReport, status importer.Status, inserted, stored, different int) {
	t.Helper()
	if r.Status != status || r.Inserted != inserted || r.AlreadyStored != stored || r.Different != different {
		t.Errorf("%s: status %d, inserted %d, already stored %d, different %d; want %d, %d, %d, %d (reason: %s)",
			r.File, r.Status, r.Inserted, r.AlreadyStored, r.Different, status, inserted, stored, different, r.Reason)
	}
	if r.SkippedByCutover != 0 {
		t.Errorf("%s: %d rows skipped by a cutover, but none is set", r.File, r.SkippedByCutover)
	}
	if status == importer.Refused && r.Reason == "" {
		t.Errorf("%s: refused without a reason", r.File)
	}
}

// rows returns the stored transactions as sorted text, one per row:
// account date amount currency description, then "out" or "transfer".
func (w *world) rows() []string {
	w.t.Helper()
	txs, err := w.store.Transactions()
	if err != nil {
		w.t.Fatalf("transactions: %v", err)
	}
	out := []string{}
	for _, tx := range txs {
		text := fmt.Sprintf("%s %s %d %s %s", tx.Account, tx.Date, tx.Amount.Minor, tx.Amount.Currency, tx.Description)
		if !tx.IncludeInTotals {
			text += " out"
		}
		if tx.IsTransfer {
			text += " transfer"
		}
		out = append(out, text)
	}
	slices.Sort(out)
	return out
}

func (w *world) wantRows(want ...string) {
	w.t.Helper()
	if want == nil {
		want = []string{}
	}
	if got := w.rows(); !slices.Equal(got, want) {
		w.t.Errorf("stored rows:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func (w *world) matched() []store.MatchedRow {
	w.t.Helper()
	m, err := w.store.Matched()
	if err != nil {
		w.t.Fatalf("matched: %v", err)
	}
	return m
}

func nov(day int) pluginkit.Date { return pluginkit.Date{Year: 2026, Month: time.November, Day: day} }

// orders returns every order of the numbers 0 to n-1.
func orders(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	for _, o := range orders(n - 1) {
		for i := 0; i <= len(o); i++ {
			out = append(out, slices.Insert(slices.Clone(o), i, n-1))
		}
	}
	return out
}
