// Package m6bank holds the acceptance tests for bank files: the rows and balances of a file
// (docs/plugins/sony_bank.md), the check of the rows by the balances (design §6.6), and
// marking transfers (design §6.8). The owner reviews them as the definition of "correct";
// after that, agents may not edit them.
//
// All data is made up. In these tests a day is month and day: "11/20" is in 2026, "1/10" in
// 2027. Where there is ME history, ME counts up to 2026-11-24, as in m4card.
//
// What the tests expect of the output, besides the numbers and names in it:
//   - kv shows a row as in kv review: its number first, then its date, amount, description.
//   - kv transfer <row> asks before it changes something. "y" is a yes; "n", an empty line,
//     and no answer are a no, and that is not an error. If other rows came in before the
//     answer, the message has the word "changed" or "change".
//   - A line about balances has the word "balance", one about marked rows "transfer". Where rows
//     do not fit, a person sees one line with the ID of the account, the two days
//     (2027-01-10), and the difference (-3,000). Without a terminal there is only the number
//     of such places.
//   - On the page, data-field="number" is the number of a row.
package m6bank

import (
	"bytes"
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
	"github.com/ojiman/kame-vault/plugins"
)

// --- Made-up files ------------------------------------------------------------

type file struct{ name, text string }

func cp932(text string) string {
	out, err := japanese.ShiftJIS.NewEncoder().String(text)
	if err != nil {
		panic(err)
	}
	return out
}

// lines is a bank file with exactly these lines.
func lines(all ...string) file {
	return file{"FutsuRireki.csv", cp932(strings.Join(all, "\r\n") + "\r\n")}
}

const headings = `"取引日","摘要","参考情報","通貨","預入額","引出額","差引残高"`

// move is money in or out: move{"1/10", "CARD", -500}.
type move struct {
	day, text string
	yen       int
}

// year adds the year to a day: "2026/11/20", "2027/1/10".
func year(day string) string {
	if month, _, _ := strings.Cut(day, "/"); len(month) == 2 {
		return "2026/" + day
	}
	return "2027/" + day
}

// statement is a file of the bank. The account has this much before the first move, and
// the moves are in the order in which they happened.
func statement(before int, moves ...move) file {
	all := []string{}
	for _, m := range moves {
		before += m.yen
		in, out := fmt.Sprintf("%d.000000", m.yen), ""
		if m.yen < 0 {
			in, out = "", fmt.Sprintf("%d.000000", -m.yen)
		}
		p := strings.Split(year(m.day), "/")
		all = append(all, fmt.Sprintf(`"%s年%s月%s日","%s","","JPY","%s","%s","%d.000000"`, p[0], p[1], p[2], m.text, in, out, before))
	}
	slices.Reverse(all)
	return lines(append([]string{headings}, all...)...)
}

// cardFile is the file of a payment month (202702) of the card, before it is final.
func cardFile(month string, moves ...move) file {
	var all []string
	for _, m := range moves {
		all = append(all, fmt.Sprintf("%s,%s,ご本人,1回払い,,'%s/%s,%d,%d,,,,,", year(m.day), m.text, month[2:4], month[4:], -m.yen, -m.yen))
	}
	return file{month + ".csv", cp932(strings.Join(all, "\r\n") + "\r\n")}
}

// meFile is the ME export of one period. Everything in it is 食費/カフェ.
func meFile(period string, moves ...move) file {
	text := `"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"` + "\n"
	for _, m := range moves {
		p := strings.Split(m.day, "/")
		text += fmt.Sprintf(`"1","2026/%02s/%02s","%s","%d","Example Bank","食費","カフェ","","0","%s"`+"\n", p[0], p[1], m.text, m.yen, m.day+m.text)
	}
	return file{"mf_cf_" + period + ".csv", cp932(text)}
}

// other is a file of another bank, which can say more about its rows.
func other(rows ...otherRow) file {
	text, err := json.Marshal(rows)
	if err != nil {
		panic(err)
	}
	return file{"other.csv", string(text)}
}

type otherRow struct {
	Day, Text string
	Yen       int64
	Account   string // the ID of the account
	Transfer  *bool  // nil = the file does not say it
	InTotals  *bool  // the same
	Left      int64  // the balance after the last row of a day, in that row; 0 = the file has none
}

// otherBank is a plugin for these files.
type otherBank struct{}

func (otherBank) Info() pluginkit.Info {
	return pluginkit.Info{ID: "other", Name: "Other", Kind: pluginkit.KindBank}
}
func (otherBank) Detect(name string, _ []byte) bool { return strings.HasPrefix(name, "other") }
func (otherBank) Parse(r io.Reader, _ string) (*pluginkit.Result, error) {
	var rows []otherRow
	if err := json.NewDecoder(r).Decode(&rows); err != nil {
		return nil, errors.New("not a file of the other bank")
	}
	res := &pluginkit.Result{}
	for i, x := range rows {
		date, err := pluginkit.ParseDate(year(x.Day), "2006/1/2")
		if err != nil {
			return nil, err
		}
		res.Transactions = append(res.Transactions, pluginkit.Transaction{Line: i + 1, AccountRef: x.Account, Date: date,
			Amount: pluginkit.Money{Minor: x.Yen, Currency: "JPY"}, Description: x.Text,
			Hints: pluginkit.Hints{IsTransfer: x.Transfer, IncludeInTotals: x.InTotals}})
		if x.Left != 0 {
			day := 0
			for _, y := range rows {
				if y.Account == x.Account && y.Day == x.Day {
					day++
				}
			}
			res.Balances = append(res.Balances, pluginkit.Balance{Line: i + 1, AccountRef: x.Account, Date: date,
				Amount: pluginkit.Money{Minor: x.Left, Currency: "JPY"}, Rows: day})
		}
	}
	return res, nil
}

// --- A data folder ------------------------------------------------------------

type object = map[string]any

// world is a data folder with two banks, bank and second, and a card.
type world struct {
	t       *testing.T
	dir     string
	config  *config.Config
	store   *store.Store
	plugins []pluginkit.Plugin
	asked   string // what the last command said before it read the answer
	waiting func() // runs once at that moment
}

func settings() object {
	account := func(id, name, kind string) object {
		return object{"id": id, "name": name, "kind": kind, "currency": "JPY"}
	}
	ref := func(plugin, ref, account string) object {
		return object{"plugin": plugin, "ref": ref, "account": account}
	}
	return object{
		"accounts": []object{account("bank", "Example Bank", "bank"), account("second", "Second Bank", "bank"), account("card", "Example Card", "card")},
		"account_refs": []object{ref("sony_bank", "ordinary", "bank"), ref("other", "second", "second"), ref("other", "bank", "bank"),
			ref("smbc_card", "vpass", "card")},
		"check": object{"from": "2026-11-25"},
	}
}

func newWorld(t *testing.T) *world { t.Helper(); return makeWorld(t, settings()) }

func makeWorld(t *testing.T, file object) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), plugins: append(plugins.All(), otherBank{})}
	w.open(file)
	return w
}

// afterMove is a data folder where the bank has ME history up to 11/24. The cutover is
// confirmed with an ME file for the last period with these rows.
func afterMove(t *testing.T, last ...move) *world {
	t.Helper()
	w := makeWorld(t, moveSettings())
	w.putInInbox(meFile("2026-11", last...))
	if _, err := migrate.Confirm(w.store); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	return w
}

func moveSettings() object {
	s := settings()
	s["account_refs"] = append(s["account_refs"].([]object), object{"plugin": "mf_me", "ref": "Example Bank", "account": "bank"})
	s["source_categories"] = object{"mf_me": object{"食費/カフェ": "食費/外食"}}
	s["migration"] = object{"cutover": "2026-11", "me_period": object{"start_day": 25, "shift": "previous_business_day"}}
	return s
}

func (w *world) open(file object) {
	w.t.Helper()
	text, err := json.Marshal(file)
	if err != nil {
		w.t.Fatal(err)
	}
	w.write(filepath.Join(w.dir, "kv.json"), string(text))
	if w.config, err = config.Load(w.dir); err != nil {
		w.t.Fatalf("kv.json: %v", err)
	}
	if w.store, err = store.Open(w.dir, w.config); err != nil {
		w.t.Fatalf("open: %v", err)
	}
	w.t.Cleanup(func() { w.store.Close() })
}

// write makes a file with the time of an export after the end of November in ME.
func (w *world) write(path, text string) {
	w.t.Helper()
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600), os.Chtimes(path, at, at)); err != nil {
		w.t.Fatal(err)
	}
}

// putInInbox puts files into the inbox. A second file with the same name gets " (1)".
func (w *world) putInInbox(files ...file) {
	w.t.Helper()
	for _, f := range files {
		path := filepath.Join(w.dir, "inbox", f.name)
		for i := 1; ; i++ {
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				break
			}
			path = filepath.Join(w.dir, "inbox", strings.TrimSuffix(f.name, ".csv")+fmt.Sprintf(" (%d).csv", i))
		}
		w.write(path, f.text)
	}
}

// try imports one file and returns what happened.
func (w *world) try(f file) importer.FileReport {
	w.t.Helper()
	path := filepath.Join(w.t.TempDir(), f.name)
	w.write(path, f.text)
	reports, err := importer.Files(w.store, []string{path}, importer.Options{Plugins: w.plugins})
	if err != nil || len(reports) != 1 {
		w.t.Fatalf("import %s: %+v, %v", f.name, reports, err)
	}
	return reports[0]
}

// load imports files one by one. All of them have to go in.
func (w *world) load(files ...file) {
	w.t.Helper()
	for _, f := range files {
		if r := w.try(f); r.Status == importer.Refused {
			w.t.Fatalf("%s was refused: %s %q", f.name, r.Reason, r.FromPlugin)
		}
	}
}

// refuse imports a file that kv must not take, and checks that nothing changed. It returns
// everything that kv says about it.
func (w *world) refuse(f file) string {
	w.t.Helper()
	before := w.dump()
	var r importer.FileReport
	for range 2 {
		if r = w.try(f); r.Status != importer.Refused {
			w.t.Errorf("%s was not refused: %+v", f.name, r)
		}
	}
	w.sameAs(before)
	return strings.Join(append(r.FromPlugin, r.Reason, r.PublicReason), "\n")
}

// kv runs a command at a terminal, and gives this answer to a question.
func (w *world) kv(answer string, args ...string) (code int, output string) {
	return w.run(true, strings.NewReader(answer), args...)
}

func (w *world) run(terminal bool, answer io.Reader, args ...string) (code int, output string) {
	var out bytes.Buffer
	w.asked = ""
	if answer != nil {
		answer = &person{w: w, out: &out, answer: answer}
	}
	code = cli.Run(args, cli.Env{DataDir: w.dir, Terminal: terminal, Plugins: w.plugins, Stdin: answer, Stdout: &out, Stderr: &out})
	return code, out.String()
}

// person answers a question, and remembers what was there to read before.
type person struct {
	w      *world
	out    *bytes.Buffer
	answer io.Reader
	read   bool
}

func (p *person) Read(b []byte) (int, error) {
	if !p.read {
		p.read, p.w.asked = true, p.out.String()
		if p.w.waiting != nil {
			p.w.waiting()
			p.w.waiting = nil
		}
	}
	return p.answer.Read(b)
}

// mustKv is kv for a command that has to work. A question gets a yes.
func (w *world) mustKv(args ...string) string {
	w.t.Helper()
	before := w.transactions()
	code, output := w.kv("y\n", args...)
	if code != 0 {
		w.t.Fatalf("kv %s: exit code %d\n%s", strings.Join(args, " "), code, output)
	}
	if args[0] == "transfer" && len(args) > 1 {
		w.sawAllChanges(before, args)
	}
	return output
}

// sawAllChanges checks that the person saw every row that got the mark or lost it before the
// question, and no other row. The row that they named can be there in any case.
func (w *world) sawAllChanges(before []store.Transaction, args []string) {
	w.t.Helper()
	marked := map[int64]bool{}
	for _, tx := range before {
		marked[tx.ID] = tx.IsTransfer
	}
	for _, tx := range w.transactions() {
		seen, changed := w.linesWith(w.asked, tx), marked[tx.ID] != tx.IsTransfer
		named := slices.Contains(args, strconv.FormatInt(tx.ID, 10))
		if changed && seen != 1 || !changed && !named && seen != 0 {
			w.t.Errorf("kv %s: %s was shown %d times before the question; changed: %t\n%s", strings.Join(args, " "), text(tx), seen, changed, w.asked)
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

func short(d pluginkit.Date) string {
	if d == (pluginkit.Date{}) {
		return "-"
	}
	return fmt.Sprintf("%d/%d", d.Month, d.Day)
}

// text writes a row as "1/10 CARD -500".
func text(tx store.Transaction) string {
	return fmt.Sprintf("%s %s %d", short(tx.Date), tx.Description, tx.Amount.Minor)
}

func wantList(t *testing.T, what string, got, want []string) {
	t.Helper()
	got, want = slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n  %s\nwant:\n  %s", what, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// want checks all stored rows.
func (w *world) want(want ...string) {
	w.t.Helper()
	var got []string
	for _, tx := range w.transactions() {
		got = append(got, text(tx))
	}
	wantList(w.t, "rows", got, want)
}

// wantTransfers checks which rows are transfers.
func (w *world) wantTransfers(want ...string) {
	w.t.Helper()
	var got []string
	for _, tx := range w.transactions() {
		if tx.IsTransfer {
			got = append(got, text(tx))
		}
	}
	wantList(w.t, "transfers", got, want)
}

// row finds a row by its text, and id its number.
func (w *world) row(want string) store.Transaction {
	w.t.Helper()
	for _, tx := range w.transactions() {
		if text(tx) == want {
			return tx
		}
	}
	w.t.Fatalf("there is no row %q", want)
	return store.Transaction{}
}

func (w *world) id(want string) string {
	w.t.Helper()
	return strconv.FormatInt(w.row(want).ID, 10)
}

// wantCategory checks the category of a row, and where it comes from: "食費 rule".
func (w *world) wantCategory(row, want string) {
	w.t.Helper()
	if tx := w.row(row); strings.TrimSpace(tx.Category+" "+tx.CategoryBy) != want {
		w.t.Errorf("%s has the category %q by %q, want %q", row, tx.Category, tx.CategoryBy, want)
	}
}

// spending is the money out in the totals of all periods, as the page counts it.
func (w *world) spending() (yen int64) {
	w.t.Helper()
	periods, err := w.store.Periods()
	if err != nil {
		w.t.Fatal(err)
	}
	for _, p := range periods {
		list, err := w.store.List(store.Filter{Period: p})
		if err != nil {
			w.t.Fatal(err)
		}
		yen += max(list.Out, -list.Out)
	}
	return yen
}

func (w *world) wantSpending(want int64) {
	w.t.Helper()
	if got := w.spending(); got != want {
		w.t.Errorf("spending: %d yen, want %d", got, want)
	}
}

// leaveOut leaves a row out of totals, as the page does it.
func (w *world) leaveOut(row string) {
	w.t.Helper()
	if err := w.store.SetIncludeInTotals(w.row(row).ID, false); err != nil {
		w.t.Fatal(err)
	}
}

// addMatched adds the only row that was not added yet, with kv matched add.
func (w *world) addMatched() string {
	w.t.Helper()
	rows, err := w.store.Matched()
	rows = slices.DeleteFunc(rows, func(m store.MatchedRow) bool { return m.Added })
	if err != nil || len(rows) != 1 {
		w.t.Fatalf("%d rows that were not added, want 1: %v", len(rows), err)
	}
	return w.mustKv("matched", "add", fmt.Sprintf("%d:%d", rows[0].Batch, rows[0].Line))
}

// wantBalances checks all stored balances: "1/10 500".
func (w *world) wantBalances(want ...string) {
	w.t.Helper()
	balances, err := w.store.Balances()
	if err != nil {
		w.t.Fatal(err)
	}
	var got []string
	for _, b := range balances {
		if b.Account != "bank" || b.Amount.Currency != "JPY" {
			w.t.Errorf("a balance of another account or currency: %+v", b)
		}
		got = append(got, fmt.Sprintf("%s %d", short(b.Date), b.Amount.Minor))
	}
	wantList(w.t, "balances", got, want)
}

// wantChecked checks which rows of the bank kv has checked against the balances
// ("after 1/10 up to 1/24", or "nothing"), and where they do not fit
// ("after 1/10 up to 1/17: -300").
func (w *world) wantChecked(days string, gaps ...string) {
	w.t.Helper()
	want := []string{"bank " + days}
	for _, g := range gaps {
		want = append(want, "bank "+g)
	}
	w.wantAllChecked(want...)
}

// wantAllChecked does it for all accounts: "bank after 1/10 up to 1/24".
func (w *world) wantAllChecked(want ...string) {
	w.t.Helper()
	checks, err := w.store.CheckBalances()
	if err != nil {
		w.t.Fatal(err)
	}
	var got []string
	for _, c := range checks {
		if c.To == (pluginkit.Date{}) {
			got = append(got, c.Account+" nothing")
		} else {
			got = append(got, fmt.Sprintf("%s after %s up to %s", c.Account, short(c.After), short(c.To)))
		}
		for _, g := range c.Gaps {
			got = append(got, fmt.Sprintf("%s after %s up to %s: %d", c.Account, short(g.After), short(g.To), g.Difference.Minor))
		}
	}
	wantList(w.t, "checked days, and places that do not fit", got, want)
}

// linesAbout counts the lines of an output that show this row, with its number, date,
// amount, and description.
func (w *world) linesAbout(output, row string) int {
	w.t.Helper()
	return w.linesWith(output, w.row(row))
}

func (w *world) linesWith(output string, tx store.Transaction) (n int) {
	for line := range strings.SplitSeq(output, "\n") {
		words := strings.Fields(line)
		if len(words) > 0 && strings.TrimPrefix(words[0], "#") == strconv.FormatInt(tx.ID, 10) &&
			slices.Contains(words, tx.Date.String()) && slices.Contains(words, yen(tx.Amount.Minor)) && strings.Contains(strings.Join(words, " "), strings.Join(strings.Fields(tx.Description), " ")) {
			n++
		}
	}
	return n
}

// yen writes an amount as kv does: -1,234.
func yen(n int64) string {
	s, sign := strconv.FormatInt(max(n, -n), 10), ""
	if n < 0 {
		sign = "-"
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

// database opens the database without kv.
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

// dump returns the rows of every table.
func (w *world) dump() map[string][]string {
	w.t.Helper()
	out := map[string][]string{}
	w.database(func(db *sql.DB) error {
		tables, err := column(db, "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
		for _, table := range tables {
			columns, err := column(db, "SELECT name FROM pragma_table_info('"+table+"')")
			if err != nil {
				return err
			}
			if out[table], err = column(db, "SELECT json_array("+strings.Join(columns, ", ")+") FROM "+table+" ORDER BY 1"); err != nil {
				return err
			}
		}
		return err
	})
	return out
}

// sameAs checks that the tables of an earlier dump did not change.
func (w *world) sameAs(before map[string][]string) {
	w.t.Helper()
	now := w.dump()
	for table, rows := range before {
		if table != "settings" && !slices.Equal(now[table], rows) { // settings: which kv.json was used last
			w.t.Errorf("the table %s changed:\n  %s\nbefore:\n  %s", table, strings.Join(now[table], "\n  "), strings.Join(rows, "\n  "))
		}
	}
}

// column returns the only column of a query.
func column(db *sql.DB, query string) ([]string, error) {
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

// inEveryOrder imports the files in every order, and then all of them once more. It runs
// the check each time.
func inEveryOrder(t *testing.T, start func(t *testing.T) *world, files []file, check func(w *world)) {
	t.Helper()
	for _, order := range orders(len(files)) {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			t.Parallel()
			w := start(t)
			for range 2 {
				for _, i := range order {
					w.load(files[i])
				}
				check(w)
			}
		})
	}
}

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
