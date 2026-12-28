// Package m4card holds the acceptance tests for card statements (design §6.4,
// docs/plugins/smbc_card.md). The owner reviews them as the definition of "correct";
// after that, agents may not edit them.
//
// All data is made up. As in m2migrate, ME counts up to 2026-11-24, so where there is
// ME history, card rows count from 25 November on.
package m4card

import (
	"bytes"
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/japanese"

	"github.com/ojiman/kame-vault/internal/cli"
	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/migrate"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/plugins"
)

// --- Made-up files ------------------------------------------------------------

// file is a statement file.
type file struct{ name, text string }

func cp932(text string) string {
	out, err := japanese.ShiftJIS.NewEncoder().String(text)
	if err != nil {
		panic(err)
	}
	return out
}

// raw is a card file with exactly these lines.
func raw(name string, lines ...string) file {
	return file{name, cp932(strings.Join(lines, "\r\n") + "\r\n")}
}

// buy is a purchase: buy{"12-05", "SHOP", 500}. The day is in 2026.
type buy struct {
	day, shop string
	yen       int
}

// early is the file of a payment month ("2027-01") before the charges are final.
func early(month string, buys ...buy) file {
	var lines []string
	for _, b := range buys {
		m, d, _ := strings.Cut(b.day, "-")
		lines = append(lines, fmt.Sprintf("2026/%s/%s,%s,ご本人,1回払い,,'%s,%d,%d,,,,,",
			strings.TrimPrefix(m, "0"), strings.TrimPrefix(d, "0"), b.shop, strings.ReplaceAll(month[2:], "-", "/"), b.yen, b.yen))
	}
	return raw(strings.ReplaceAll(month, "-", "")+".csv", lines...)
}

// final is the final file of a payment month.
func final(month string, buys ...buy) file {
	lines, sum := []string{"EXAMPLE TARO,1234-56**-****-****,EXAMPLE CARD"}, 0
	for _, b := range buys {
		lines = append(lines, fmt.Sprintf("2026/%s,%s,%d,１,１,%d,", strings.ReplaceAll(b.day, "-", "/"), b.shop, b.yen, b.yen))
		sum += b.yen
	}
	lines = append(lines, fmt.Sprintf(",,,,,%d", sum), fmt.Sprintf(",,,,,%d,", sum))
	return raw(strings.ReplaceAll(month, "-", "")+".csv", lines...)
}

// meFile is the ME export of one period. Every purchase is in 食費/カフェ.
func meFile(period string, buys ...buy) file {
	text := `"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"` + "\n"
	for _, b := range buys {
		text += fmt.Sprintf(`"1","2026/%s","%s","-%d","Example Card","食費","カフェ","","0","%s"`+"\n",
			strings.ReplaceAll(b.day, "-", "/"), b.shop, b.yen, b.day+b.shop)
	}
	return file{"mf_cf_" + period + ".csv", cp932(text)}
}

// --- A data folder ------------------------------------------------------------

type world struct {
	t          *testing.T
	dir        string // the data folder
	card, name string // the ID and the name of the only account
	store      *store.Store
	options    importer.Options
}

// newWorld makes a data folder with one card, which has no ME history.
func newWorld(t *testing.T) *world {
	t.Helper()
	return makeWorld(t, "card", "Example Card", nil)
}

// afterMove makes a data folder where the card has ME history, and the cutover is
// confirmed with an ME file for the period 2026-11 with these purchases.
func afterMove(t *testing.T, november ...buy) *world {
	t.Helper()
	f := meFile("2026-11", november...)
	return makeWorld(t, "card", "Example Card", &f)
}

// makeWorld makes a data folder. The name of the card is also its name in ME. With an ME
// file, the cutover is confirmed with it.
func makeWorld(t *testing.T, id, name string, me *file) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), card: id, name: name}
	w.options.Plugins = plugins.All()
	w.open(me != nil)
	if me != nil {
		w.putInInbox(*me)
		if _, err := migrate.Confirm(w.store); err != nil {
			t.Fatalf("confirm: %v", err)
		}
	}
	return w
}

func (w *world) settings(move bool) string {
	w.t.Helper()
	type object map[string]any
	refs := []object{{"plugin": "smbc_card", "ref": "vpass", "account": w.card}}
	file := object{
		"accounts": []object{{"id": w.card, "name": w.name, "kind": "card", "currency": "JPY"}},
		"period":   object{"start_day": 1, "shift": "none"},
	}
	if move {
		refs = append(refs, object{"plugin": "mf_me", "ref": w.name, "account": w.card})
		file["source_categories"] = object{"mf_me": object{"食費/カフェ": "食費/外食"}}
		file["migration"] = object{"cutover": "2026-11", "me_period": object{"start_day": 25, "shift": "previous_business_day"}}
	}
	file["account_refs"] = refs
	out, err := json.Marshal(file)
	if err != nil {
		w.t.Fatal(err)
	}
	return string(out)
}

func (w *world) open(move bool) {
	w.t.Helper()
	w.write(filepath.Join(w.dir, "kv.json"), w.settings(move))
	cfg, err := config.Load(w.dir)
	if err != nil {
		w.t.Fatalf("kv.json: %v", err)
	}
	if w.store, err = store.Open(w.dir, cfg); err != nil {
		w.t.Fatalf("open: %v", err)
	}
	w.t.Cleanup(func() { w.store.Close() })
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

// putInInbox puts files into the inbox. A second file with the same name gets " (1)",
// as a browser does it, a third one " (2)".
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
	reports, err := importer.Files(w.store, []string{path}, w.options)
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

// refuse imports a file that kv must not take, and checks that nothing changed: the file
// is not known after that, so a second try is refused too. It returns everything that kv
// says about it.
func (w *world) refuse(f file) string {
	w.t.Helper()
	before, missing := w.dump(""), w.notInFinal()
	var r importer.FileReport
	for range 2 {
		if r = w.try(f); r.Status != importer.Refused {
			w.t.Errorf("%s was not refused: %+v", f.name, r)
		}
	}
	w.sameAs(before, "")
	if got := w.notInFinal(); !slices.Equal(got, missing) {
		w.t.Errorf("not in the final file: %q, before: %q", got, missing)
	}
	return strings.Join(append(r.FromPlugin, r.Reason, r.PublicReason), "\n")
}

func (w *world) inbox() {
	w.t.Helper()
	reports, err := importer.Inbox(w.store, w.options)
	if err != nil {
		w.t.Fatalf("inbox: %v", err)
	}
	for _, r := range reports {
		if r.Status == importer.Refused {
			w.t.Fatalf("%s was refused: %s %q", r.File, r.Reason, r.FromPlugin)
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

// texts writes rows as "2027-01: 12-05 SHOP -500", sorted. ME rows have no payment
// month: "ME: 11-10 SHOP -500".
func texts(txs []store.Transaction) []string {
	out := []string{}
	for _, tx := range txs {
		out = append(out, fmt.Sprintf("%s: %s %s %d", cmp.Or(tx.StatementMonth, "ME"),
			strings.TrimPrefix(tx.Date.String(), "2026-"), tx.Description, tx.Amount.Minor))
	}
	slices.Sort(out)
	return out
}

func (w *world) rows() []string {
	w.t.Helper()
	return texts(w.transactions())
}

// want checks all stored rows.
func (w *world) want(want ...string) {
	w.t.Helper()
	want = append([]string{}, want...)
	slices.Sort(want)
	if got := w.rows(); !slices.Equal(got, want) {
		w.t.Errorf("rows:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func (w *world) notInFinal() []string {
	w.t.Helper()
	txs, err := w.store.NotInFinal()
	if err != nil {
		w.t.Fatalf("not in the final file: %v", err)
	}
	return texts(txs)
}

// wantNotInFinal checks which rows kv reports as not in the final file.
func (w *world) wantNotInFinal(want ...string) {
	w.t.Helper()
	want = append([]string{}, want...)
	slices.Sort(want)
	if got := w.notInFinal(); !slices.Equal(got, want) {
		w.t.Errorf("not in the final file:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// id finds a row by its text.
func (w *world) id(row string) int64 {
	w.t.Helper()
	for _, tx := range w.transactions() {
		if texts([]store.Transaction{tx})[0] == row {
			return tx.ID
		}
	}
	w.t.Fatalf("there is no row %q", row)
	return 0
}

// leaveOut leaves a row out of totals. No command can do it yet; the web page will.
func (w *world) leaveOut(row string) {
	w.t.Helper()
	id := w.id(row)
	w.database(func(db *sql.DB) error {
		_, err := db.Exec("UPDATE transactions SET include_in_totals = 0 WHERE id = ?", id)
		return err
	})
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

// dump returns the rows of every table, without the columns whose name is like the
// pattern of SQL.
func (w *world) dump(without string) map[string][]string {
	w.t.Helper()
	out := map[string][]string{}
	w.database(func(db *sql.DB) error {
		tables, err := column(db, "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
		for _, table := range tables {
			columns, err := column(db, "SELECT name FROM pragma_table_info('"+table+"') WHERE name NOT LIKE '"+without+"'")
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
func (w *world) sameAs(before map[string][]string, without string) {
	w.t.Helper()
	now := w.dump(without)
	for table, rows := range before {
		if table == "settings" { // which kv.json was used last
			continue
		}
		if got := now[table]; !slices.Equal(got, rows) {
			w.t.Errorf("the table %s changed:\n  %s\nbefore:\n  %s", table, strings.Join(got, "\n  "), strings.Join(rows, "\n  "))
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

// inEveryOrder imports the files in every order, one by one, and then once more in the
// same order. It runs the check each time.
func inEveryOrder(t *testing.T, world func(t *testing.T) *world, files []file, check func(w *world)) {
	t.Helper()
	files = slices.Clone(files) // the parallel tests start when the caller is done
	for _, order := range orders(len(files)) {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			t.Parallel()
			w := world(t)
			for range 2 {
				for _, i := range order {
					w.load(files[i])
				}
				check(w)
			}
		})
	}
}
