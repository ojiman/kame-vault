// Package m3categories holds the acceptance tests for categories (design §6.8,
// §6.10, §9). The owner reviews them as the definition of "correct"; after that,
// agents may not edit them.
//
// All data is made up. As in m2migrate, ME periods start on the 25th or on the
// business day before it, and ME counts up to 2026-11-24. So the ME rows here are
// from October (the ME period 2026-10), and the rows of the card company are from
// 25 November on.
package m3categories

import (
	"bytes"
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/japanese"

	"github.com/ojiman/kame-vault/internal/cli"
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

// me is one transaction in an ME export: day is "10-05" for 2026-10-05, and
// category is what ME says. The account is "Example Card" unless another is given.
type me struct {
	day, text, category string
	id                  string // made from the day and the text if empty
	account             string
	transfer, out       bool // a transfer; not in totals
}

// meFile is the ME export of one period.
func meFile(period string, rows ...me) file {
	flag := map[bool]string{true: "1", false: "0"}
	text := `"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"` + "\n"
	for _, r := range rows {
		major, minor, _ := strings.Cut(r.category, "/")
		text += fmt.Sprintf(`"%s","2026/%s","%s","-1000","%s","%s","%s","","%s","%s"`+"\n",
			flag[!r.out], strings.ReplaceAll(r.day, "-", "/"), r.text, cmp.Or(r.account, "Example Card"),
			major, minor, flag[r.transfer], cmp.Or(r.id, r.day+r.text))
	}
	out, err := japanese.ShiftJIS.NewEncoder().String(text)
	if err != nil {
		panic(err)
	}
	return file{"mf_cf_" + period + ".csv", out}
}

func october(rows ...me) file { return meFile("2026-10", rows...) }

// card is a plugin for made-up card files. The first line is "TESTCARD". Every other
// line is a row like "11-26 SHOP", then "transfer" or "out" (of totals) if the file
// says so. It is a row of card A, or of card B with "@B" at the end.
type card struct{}

func cardFile(name string, lines ...string) file {
	return file{name + ".csv", "TESTCARD\n" + strings.Join(lines, "\n") + "\n"}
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
	for i, text := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if i == 0 || text == "" {
			continue
		}
		t := pluginkit.Transaction{Line: i + 1, AccountRef: "CARD-A", Amount: pluginkit.Money{Minor: -500, Currency: "JPY"}}
		yes, no := true, false
		var ok bool
		if text, ok = strings.CutSuffix(text, " @B"); ok {
			t.AccountRef = "CARD-B"
		}
		if text, ok = strings.CutSuffix(text, " transfer"); ok {
			t.Hints.IsTransfer = &yes
		}
		if text, ok = strings.CutSuffix(text, " out"); ok {
			t.Hints.IncludeInTotals = &no
		}
		var date string
		date, t.Description, _ = strings.Cut(text, " ")
		if t.Date, err = pluginkit.ParseDate("2026-"+date, "2006-01-02"); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		res.Transactions = append(res.Transactions, t)
	}
	return res, nil
}

// --- A data folder ------------------------------------------------------------

type major struct {
	Name  string   `json:"name"`
	Minor []string `json:"minor,omitempty"`
}

// settings are the parts of kv.json that change in these tests. A nil part is not
// in the file.
type settings struct {
	tree    []major
	mapping map[string]string // of ME categories
	changes map[string]string
}

// standard has the default tree, and a place for most ME categories used here.
func standard() settings {
	return settings{mapping: map[string]string{
		"食費/食料品":     "食費/食料品",
		"食費/カフェ":     "食費/外食",
		"食費/外食":      "食費/外食",
		"食費/食費":      "食費", // only a major category
		"交際費/交際費":    "交際",
		"その他/雑費":     "その他",
		"自動車/その他自動車": "車/その他",
	}}
}

func (o settings) json(t *testing.T) string {
	t.Helper()
	type object map[string]any
	var accounts, refs []object
	for id, kind := range map[string]string{"card_a": "card", "card_b": "card", "bank": "bank"} {
		accounts = append(accounts, object{"id": id, "name": "Example " + id, "kind": kind, "currency": "JPY"})
	}
	for _, r := range [][3]string{{"mf_me", "Example Card", "card_a"}, {"mf_me", "Example Bank", "bank"},
		{"test_card", "CARD-A", "card_a"}, {"test_card", "CARD-B", "card_b"}} {
		refs = append(refs, object{"plugin": r[0], "ref": r[1], "account": r[2]})
	}
	file := object{
		"accounts": accounts, "account_refs": refs,
		"period": object{"start_day": 1, "shift": "none"},
		"migration": object{"cutover": "2026-11",
			"me_period": object{"start_day": 25, "shift": "previous_business_day"}},
	}
	if o.tree != nil {
		file["categories"] = o.tree
	}
	if o.mapping != nil {
		file["source_categories"] = object{"mf_me": o.mapping}
	}
	if o.changes != nil {
		file["category_changes"] = o.changes
	}
	out, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

type world struct {
	t       *testing.T
	dir     string // the data folder
	store   *store.Store
	options importer.Options
}

// newWorld makes a data folder where the cutover is confirmed, with an ME file for
// November that has no rows.
func newWorld(t *testing.T, o settings) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir()}
	w.options.Plugins = []pluginkit.Plugin{card{}, mfme.New()}
	if err := w.reopen(o); err != nil {
		t.Fatalf("open: %v", err)
	}
	w.putInInbox(meFile("2026-11"))
	if _, err := migrate.Confirm(w.store); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	return w
}

// reopen closes the store, replaces kv.json, and opens the store again.
func (w *world) reopen(o settings) error {
	w.t.Helper()
	w.close()
	w.write(filepath.Join(w.dir, "kv.json"), o.json(w.t))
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

func (w *world) close() {
	w.t.Helper()
	if w.store != nil {
		if err := w.store.Close(); err != nil {
			w.t.Fatalf("close: %v", err)
		}
		w.store = nil
	}
}

func (w *world) mustReopen(o settings) {
	w.t.Helper()
	facts := w.facts()
	if err := w.reopen(o); err != nil {
		w.t.Fatalf("open: %v", err)
	}
	w.wantFacts(facts)
}

// mustNotReopen checks that kv refuses a kv.json and leaves the database as it was.
// After that the store is open again with the settings that worked before.
func (w *world) mustNotReopen(refused, before settings) {
	w.t.Helper()
	rows := w.rows()
	w.close()
	tables := w.tables()
	if err := w.reopen(refused); err == nil {
		w.t.Error("kv took a kv.json that it has to refuse")
	}
	w.close()
	w.wantTables(tables)
	w.mustOpen(before)
	w.want(rows...)
}

func (w *world) mustOpen(o settings) {
	w.t.Helper()
	if err := w.reopen(o); err != nil {
		w.t.Fatalf("open: %v", err)
	}
}

// database opens the database without kv. It is for what no command can do yet, and
// for looking at what kv has stored.
func (w *world) database(f func(db *sql.DB) error) {
	w.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(w.dir, store.FileName))
	if err != nil {
		w.t.Fatal(err)
	}
	if err := errors.Join(f(db), db.Close()); err != nil {
		w.t.Fatal(err)
	}
}

// table is the contents of one table: the columns, and all rows as sorted text.
type table struct {
	columns string
	rows    []string
}

// tables reads all tables of the database, by name.
func (w *world) tables() map[string]table {
	w.t.Helper()
	out := map[string]table{}
	w.database(func(db *sql.DB) error {
		names, err := texts(db, "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
		for _, name := range names {
			columns, err := texts(db, "SELECT name FROM pragma_table_info('"+name+"')")
			if err != nil {
				return err
			}
			t := table{columns: strings.Join(columns, ", ")}
			if t.rows, err = texts(db, "SELECT json_array("+t.columns+") FROM "+name+" ORDER BY 1"); err != nil {
				return err
			}
			out[name] = t
		}
		return err
	})
	if len(out["transactions"].rows) == 0 {
		w.t.Fatal("this test needs a database with transactions")
	}
	return out
}

// wantTables checks that everything from before is still there with the same values.
// There may be new tables and new columns.
func (w *world) wantTables(before map[string]table) {
	w.t.Helper()
	w.database(func(db *sql.DB) error {
		for name, t := range before {
			rows, err := texts(db, "SELECT json_array("+t.columns+") FROM "+name+" ORDER BY 1")
			if err != nil {
				return err
			}
			if !slices.Equal(rows, t.rows) {
				w.t.Errorf("the table %s changed:\n  %s\nbefore:\n  %s", name, strings.Join(rows, "\n  "), strings.Join(t.rows, "\n  "))
			}
		}
		return nil
	})
}

// texts returns the only column of a query.
func texts(db *sql.DB, query string) ([]string, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// write makes a file with the time of an export after the end of November in ME.
func (w *world) write(path, text string) {
	w.t.Helper()
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600),
		os.Chtimes(path, at, at)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) putInInbox(files ...file) {
	w.t.Helper()
	for _, f := range files {
		w.write(filepath.Join(w.dir, "inbox", f.name), f.text)
	}
}

// load imports files one by one. All of them have to go in.
func (w *world) load(files ...file) {
	w.t.Helper()
	for _, f := range files {
		path := filepath.Join(w.t.TempDir(), f.name)
		w.write(path, f.text)
		reports, err := importer.Files(w.store, []string{path}, w.options)
		if err != nil || len(reports) != 1 || reports[0].Status == importer.Refused {
			w.t.Fatalf("import %s: %+v, %v", f.name, reports, err)
		}
	}
}

func (w *world) inbox() {
	w.t.Helper()
	reports, err := importer.Inbox(w.store, w.options)
	if err != nil {
		w.t.Fatalf("inbox: %v", err)
	}
	for _, r := range reports {
		if r.Status == importer.Refused {
			w.t.Fatalf("%s was refused: %s", r.File, r.Reason)
		}
	}
}

func (w *world) transactions() []store.Transaction {
	w.t.Helper()
	txs, err := w.store.Transactions()
	if err != nil {
		w.t.Fatalf("transactions: %v", err)
	}
	return txs
}

// name is how a row is called in these tests: "11-26 SHOP", and the account after "@"
// if it is not card A.
func name(tx store.Transaction) string {
	out := strings.TrimPrefix(tx.Date.String(), "2026-") + " " + tx.Description
	return out + map[string]string{"card_b": " @B", "bank": " @bank"}[tx.Account]
}

// rows returns the category of every row and where it comes from, sorted by date:
// "11-26 SHOP: 食費/外食 (user)". A row without a category has "-".
func (w *world) rows() []string {
	w.t.Helper()
	out := []string{}
	for _, tx := range w.transactions() {
		text := name(tx) + ": " + cmp.Or(tx.Category, "-")
		if tx.CategoryBy != "" {
			text += " (" + tx.CategoryBy + ")"
		}
		out = append(out, text)
	}
	slices.Sort(out)
	return out
}

// want checks all rows.
func (w *world) want(want ...string) {
	w.t.Helper()
	want = append([]string{}, want...)
	slices.Sort(want)
	if got := w.rows(); !slices.Equal(got, want) {
		w.t.Errorf("rows:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// wantRow checks one row: wantRow("11-26 SHOP", "食費/外食 (user)").
func (w *world) wantRow(row, want string) {
	w.t.Helper()
	if !slices.Contains(w.rows(), row+": "+want) {
		w.t.Errorf("want %s: %s in\n  %s", row, want, strings.Join(w.rows(), "\n  "))
	}
}

// id finds a row by its name.
func (w *world) id(row string) int64 {
	w.t.Helper()
	for _, tx := range w.transactions() {
		if name(tx) == row {
			return tx.ID
		}
	}
	w.t.Fatalf("there is no row %q", row)
	return 0
}

// set is the user's own choice for a row; an empty category is "uncategorized". It
// checks how many other rows got the category.
func (w *world) set(row, category string, filled int) {
	w.t.Helper()
	facts := w.facts()
	n, err := w.store.Categorize(w.id(row), category)
	if err != nil {
		w.t.Fatalf("set %s to %q: %v", row, category, err)
	}
	if n != filled {
		w.t.Errorf("set %s to %q: %d other rows filled, want %d", row, category, n, filled)
	}
	w.wantRow(row, cmp.Or(category, "-")+" (user)")
	w.wantFacts(facts)
}

// facts is everything about the rows except for the category.
func (w *world) facts() string {
	w.t.Helper()
	txs := w.transactions()
	for i := range txs {
		txs[i].Category, txs[i].CategoryBy = "", ""
	}
	out, err := json.Marshal(txs)
	if err != nil {
		w.t.Fatal(err)
	}
	return string(out)
}

func (w *world) wantFacts(want string) {
	w.t.Helper()
	if got := w.facts(); got != want {
		w.t.Errorf("more than the category changed:\n%s\nbefore:\n%s", got, want)
	}
}

func (w *world) review() store.Review {
	w.t.Helper()
	r, err := w.store.Review()
	if err != nil {
		w.t.Fatalf("review: %v", err)
	}
	return r
}

// wantReview checks the lines of the review, in their order: "11-26 SHOP x3".
func (w *world) wantReview(want ...string) {
	w.t.Helper()
	var got []string
	for _, g := range w.review().Groups {
		got = append(got, name(g.Newest)+" x"+strconv.Itoa(g.Rows))
	}
	if !slices.Equal(got, want) {
		w.t.Errorf("review: %q, want %q", got, want)
	}
}

// kv runs a command, at a terminal or without one.
func (w *world) kv(terminal bool, args ...string) (code int, output string) {
	var out bytes.Buffer
	code = cli.Run(args, cli.Env{DataDir: w.dir, Terminal: terminal, Plugins: w.options.Plugins, Stdout: &out, Stderr: &out})
	return code, out.String()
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
