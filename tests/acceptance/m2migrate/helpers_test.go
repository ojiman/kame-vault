// Package m2migrate holds the acceptance tests for moving from Money Forward ME
// (design §6.7). The owner reviews them as the definition of "correct"; after
// that, agents may not edit them.
//
// All data is made up. In these tests, ME periods start on the 25th, or on the
// business day before it:
//
//	2026-10: 2026-09-25 to 2026-10-22
//	2026-11: 2026-10-23 to 2026-11-24
//	2026-12: 2026-11-25 to 2026-12-24
//
// So with the cutover 2026-11, the new sources start on 2026-11-25.
package m2migrate

import (
	"bytes"
	"encoding/json"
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

	"golang.org/x/text/encoding/japanese"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/migrate"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins/mfme"
)

// --- Made-up files ------------------------------------------------------------

// file is a statement file.
type file struct{ name, text string }

// meRow is one transaction in an ME export. The account is "Example Card" unless
// another one is given.
type meRow struct {
	date          string
	yen           int
	text, id      string
	account       string
	out, transfer bool // not in totals; a transfer
}

// meFile is the ME export of one period.
func meFile(period string, rows ...meRow) file {
	flag := map[bool]string{true: "1", false: "0"}
	text := `"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"` + "\n"
	for _, r := range rows {
		if r.account == "" {
			r.account = "Example Card"
		}
		text += fmt.Sprintf(`"%s","%s","%s","%d","%s","食費","食料品","","%s","%s"`+"\n", flag[!r.out],
			strings.ReplaceAll(r.date, "-", "/"), r.text, r.yen, r.account, flag[r.transfer], r.id)
	}
	return file{"mf_cf_" + period + ".csv", cp932(text)}
}

// assets is one day of the ME asset history: deposits and funds.
type assets struct {
	date          string
	deposit, fund int
}

func assetFile(days ...assets) file {
	text := `"日付","合計（円）","預金・現金（円）","株式(現物)（円）","投資信託（円）","暗号資産（円）","不動産（円）","年金（円）","ポイント（円）"` + "\n"
	for _, d := range days {
		text += fmt.Sprintf(`"%s","%d","%d","0","%d","0","0","0","0"`+"\n",
			strings.ReplaceAll(d.date, "-", "/"), d.deposit+d.fund, d.deposit, d.fund)
	}
	return file{"mf_asset_history_example.csv", cp932(text)}
}

func cp932(text string) string {
	out, err := japanese.ShiftJIS.NewEncoder().String(text)
	if err != nil {
		panic(err)
	}
	return out
}

// Three ME periods. December is still running. Its two rows are also in the card
// file, so they must not come in twice.
var (
	october  = meFile("2026-10", meRow{date: "2026-10-01", yen: -1000, text: "OCT STORE", id: "o1"})
	november = meFile("2026-11", novemberRows()...)
	december = meFile("2026-12",
		meRow{date: "2026-11-25", yen: -4000, text: "DEC STORE", id: "d1"},
		meRow{date: "2026-11-28", yen: -5000, text: "DEC BOOKS", id: "d2"})
	newCard = cardFile("card.csv", "",
		"CARD-A,2026-11-24,-3000,NOV LAST", // before the cutover: ME has it
		"CARD-A,2026-11-25,-4000,DEC STORE",
		"CARD-A,2026-11-28,-5000,DEC BOOKS")
)

// novemberRows has a row on the first and on the last day of the period.
func novemberRows() []meRow {
	return []meRow{
		{date: "2026-10-23", yen: -2000, text: "NOV FIRST", id: "n1"},
		{date: "2026-11-24", yen: -3000, text: "NOV LAST", id: "n2"},
		{date: "2026-11-10", yen: 9000, text: "NOV SALARY", id: "n3", account: "Example Bank"},
	}
}

// migrated is what has to be stored after october, november, and newCard.
var migrated = []string{
	"bank 2026-11-10 9000 NOV SALARY",
	"card_a 2026-10-01 -1000 OCT STORE",
	"card_a 2026-10-23 -2000 NOV FIRST",
	"card_a 2026-11-24 -3000 NOV LAST",
	"card_a 2026-11-25 -4000 DEC STORE",
	"card_a 2026-11-28 -5000 DEC BOOKS",
}

// card is a plugin for made-up card files. The first line is "TESTCARD", with the
// first and last covered day if the file says so. Every other line is:
// account,date,amount,description
type card struct{}

func cardFile(name, coverage string, lines ...string) file {
	return file{name, strings.TrimSpace("TESTCARD "+coverage) + "\n" + strings.Join(lines, "\n") + "\n"}
}

func (card) Info() pluginkit.Info {
	return pluginkit.Info{ID: "test_card", Name: "Test Card", Kind: pluginkit.KindCard}
}

func (card) Detect(name string, head []byte) bool { return bytes.HasPrefix(head, []byte("TESTCARD")) }

func (card) Parse(r io.Reader, name string) (*pluginkit.Result, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, errors.New("cannot read the file")
	}
	res := &pluginkit.Result{}
	for i, text := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if i == 0 {
			if f := strings.Fields(text); len(f) == 3 {
				res.Coverage = &pluginkit.DateRange{From: day(f[1]), To: day(f[2])}
			}
			continue
		}
		f := strings.Split(text, ",")
		yen, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("line %d: not an amount", i+1)
		}
		res.Transactions = append(res.Transactions, pluginkit.Transaction{Line: i + 1, AccountRef: f[0],
			Date: day(f[1]), Amount: pluginkit.Money{Minor: yen, Currency: "JPY"}, Description: f[3]})
	}
	return res, nil
}

func day(s string) pluginkit.Date {
	d, err := pluginkit.ParseDate(s, "2006-01-02")
	if err != nil {
		panic(err)
	}
	return d
}

// --- A data folder ------------------------------------------------------------

// settings are the parts of kv.json that change in these tests.
type settings struct {
	cutover   string // empty: not set
	startDay  int    // of ME periods
	shift     string
	noPeriod  bool // no ME period rule at all
	appStart  int  // start day of the periods in kv; they are not the ME periods
	cardBIsME bool // card_b has history in ME too
}

func with(cutover string) settings {
	return settings{cutover: cutover, startDay: 25, shift: "previous_business_day", appStart: 1}
}

func (o settings) json() string {
	type object map[string]any
	account := func(id, name, kind string) object {
		return object{"id": id, "name": name, "kind": kind, "currency": "JPY"}
	}
	ref := func(plugin, ref, account string) object {
		return object{"plugin": plugin, "ref": ref, "account": account}
	}
	refs := []object{
		ref("mf_me", "Example Card", "card_a"), ref("mf_me", "Example Bank", "bank"),
		ref("test_card", "CARD-A", "card_a"), ref("test_card", "CARD-B", "card_b"),
	}
	if o.cardBIsME {
		refs = append(refs, ref("mf_me", "Example Card B", "card_b"))
	}
	migration := object{}
	if !o.noPeriod {
		migration["me_period"] = object{"start_day": o.startDay, "shift": o.shift}
	}
	if o.cutover != "" {
		migration["cutover"] = o.cutover
	}
	out, err := json.Marshal(object{
		"accounts": []object{account("card_a", "Example Card A", "card"), account("card_b", "Example Card B", "card"),
			account("bank", "Example Bank Account", "bank")},
		"account_refs": refs,
		"period":       object{"start_day": o.appStart, "shift": "none"},
		"migration":    migration,
	})
	if err != nil {
		panic(err)
	}
	return string(out)
}

type world struct {
	t       *testing.T
	dir     string // the data folder
	store   *store.Store
	options importer.Options
}

func newWorld(t *testing.T, o settings) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir()}
	w.options.Plugins = []pluginkit.Plugin{card{}, mfme.New()}
	if err := w.reopen(o); err != nil {
		t.Fatalf("open: %v", err)
	}
	return w
}

// reopen closes the store, replaces kv.json, and opens the store again.
func (w *world) reopen(o settings) error {
	w.t.Helper()
	if w.store != nil {
		if err := w.store.Close(); err != nil {
			w.t.Fatalf("close: %v", err)
		}
		w.store = nil
	}
	if err := os.WriteFile(filepath.Join(w.dir, "kv.json"), []byte(o.json()), 0o600); err != nil {
		w.t.Fatal(err)
	}
	cfg, err := config.Load(w.dir)
	if err != nil {
		return err
	}
	s, err := store.Open(w.dir, cfg)
	if err != nil {
		return err
	}
	w.t.Cleanup(func() { s.Close() })
	w.store = s
	return nil
}

func (w *world) mustReopen(o settings) {
	w.t.Helper()
	if err := w.reopen(o); err != nil {
		w.t.Fatalf("open: %v", err)
	}
}

// exported is the time of all files, unless a test needs another one: after the
// end of the ME period 2026-11.
var exported = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

func (w *world) writeAt(dir string, f file, at time.Time) string {
	w.t.Helper()
	path := filepath.Join(dir, f.name)
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(path, []byte(f.text), 0o600), os.Chtimes(path, at, at)); err != nil {
		w.t.Fatal(err)
	}
	return path
}

func (w *world) putInInbox(files ...file) {
	w.t.Helper()
	for _, f := range files {
		w.writeAt(filepath.Join(w.dir, "inbox"), f, exported)
	}
}

// load imports one file from outside the data folder.
func (w *world) load(f file) importer.FileReport {
	w.t.Helper()
	return w.loadAt(f, exported)
}

func (w *world) loadAt(f file, at time.Time) importer.FileReport {
	w.t.Helper()
	reports, err := importer.Files(w.store, []string{w.writeAt(w.t.TempDir(), f, at)}, w.options)
	if err != nil || len(reports) != 1 {
		w.t.Fatalf("import %s: %d reports, %v", f.name, len(reports), err)
	}
	return reports[0]
}

// mustLoad is load for files that have to go in.
func (w *world) mustLoad(files ...file) {
	w.t.Helper()
	for _, f := range files {
		if r := w.load(f); r.Status == importer.Refused {
			w.t.Fatalf("%s was refused: %s", f.name, r.Reason)
		}
	}
}

// inbox imports the inbox. There has to be one report for each of these files.
func (w *world) inbox(files ...file) []importer.FileReport {
	w.t.Helper()
	reports, err := importer.Inbox(w.store, w.options)
	if err != nil {
		w.t.Fatalf("inbox: %v", err)
	}
	var got, want []string
	for _, r := range reports {
		got = append(got, r.File)
	}
	for _, f := range files {
		want = append(want, f.name)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		w.t.Fatalf("reports for %q, want %q", got, want)
	}
	return reports
}

// confirm is kv migrate confirm, for a cutover that is fine.
func (w *world) confirm() {
	w.t.Helper()
	if _, err := migrate.Confirm(w.store); err != nil {
		w.t.Fatalf("confirm: %v", err)
	}
}

// want checks a report. The counts are inserted, already stored, different, and
// skipped because of the cutover.
func want(t *testing.T, r importer.FileReport, inserted, stored, different, skipped int) {
	t.Helper()
	if r.Status != importer.Imported || r.Inserted != inserted || r.AlreadyStored != stored ||
		r.Different != different || r.SkippedByCutover != skipped {
		t.Errorf("%s: status %d, inserted %d, already stored %d, different %d, skipped %d; want %d, %d, %d, %d (reason: %s)",
			r.File, r.Status, r.Inserted, r.AlreadyStored, r.Different, r.SkippedByCutover,
			inserted, stored, different, skipped, r.Reason)
	}
}

// hasWords is strings.Contains for whole words: "12 rows" does not have "2 rows".
func hasWords(text, words string) bool {
	return regexp.MustCompile(`\b` + regexp.QuoteMeta(words) + `\b`).MatchString(text)
}

// wantRefused checks that a file was refused for the right reason.
func wantRefused(t *testing.T, r importer.FileReport, reason string) {
	t.Helper()
	if r.Status != importer.Refused || !hasWords(r.Reason, reason) {
		t.Errorf("%s: status %d, reason %q; want it refused with %q", r.File, r.Status, r.Reason, reason)
	}
}

// rows returns the stored transactions as sorted text:
// account date amount description
func (w *world) rows() []string {
	w.t.Helper()
	txs, err := w.store.Transactions()
	if err != nil {
		w.t.Fatalf("transactions: %v", err)
	}
	out := []string{}
	for _, tx := range txs {
		out = append(out, fmt.Sprintf("%s %s %d %s", tx.Account, tx.Date, tx.Amount.Minor, tx.Description))
	}
	slices.Sort(out)
	return out
}

func (w *world) wantRows(want ...string) {
	w.t.Helper()
	if got := w.rows(); !slices.Equal(got, want) {
		w.t.Errorf("stored rows:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// wantSources checks that the ME accounts have rows from ME up to 24 November,
// and from the card company after that. The rows look the same in both.
func (w *world) wantSources() {
	w.t.Helper()
	txs, err := w.store.Transactions()
	if err != nil {
		w.t.Fatalf("transactions: %v", err)
	}
	for _, tx := range txs {
		want := "test_card"
		if tx.Date.Before(day("2026-11-25")) {
			want = "mf_me"
		}
		if tx.Account != "card_b" && tx.PluginID != want {
			w.t.Errorf("the row of %s in %s is from %s, want %s", tx.Date, tx.Account, tx.PluginID, want)
		}
	}
}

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
