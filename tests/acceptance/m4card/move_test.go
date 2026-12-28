package m4card

import (
	"cmp"
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/plugins"
)

// Purchases around the cutover. ME counts up to 24 November.
var (
	october    = meFile("2026-10", buy{"10-10", "CAFE", 400})
	november   = meFile("2026-11", novemberBuys...)
	unfinished = meFile("2026-12", buy{"11-25", "SHOP", 500}, buy{"11-28", "BOOKS", 900}) // ME stopped here
	december   = final("2026-12", buy{"11-20", "CAFE", 450}, buy{"11-24", "LAST", 600}, buy{"11-25", "SHOP", 500})
	january    = early("2027-01", buy{"12-05", "CAFE", 480}, buy{"11-28", "BOOKS", 900}, buy{"11-22", "LATE", 300})

	novemberBuys = []buy{{"11-20", "CAFE", 450}, {"11-22", "LATE", 300}, {"11-24", "LAST", 600}}
	moved        = []string{
		"ME: 10-10 CAFE -400", "ME: 11-20 CAFE -450", "ME: 11-22 LATE -300", "ME: 11-24 LAST -600",
		"2026-12: 11-25 SHOP -500", "2027-01: 11-28 BOOKS -900", "2027-01: 12-05 CAFE -480",
	}
)

// Every purchase is there once: from ME before the cutover, from the card after it. What
// the cutover skips is not reported as missing in a final file.
func TestAfterME(t *testing.T) {
	files := []file{october, november, unfinished, december, january}
	start := func(t *testing.T) *world { return afterMove(t, novemberBuys...) }
	inEveryOrder(t, start, files, func(w *world) {
		w.want(moved...)
		w.wantNotInFinal()
	})
	w := start(t)
	w.putInInbox(october, unfinished, december, january) // the one of November is there
	w.inbox()
	w.want(moved...)
	w.wantNotInFinal()

	// The final file of January has the late purchase of November too.
	w.load(final("2027-01", buy{"11-22", "LATE", 300}, buy{"11-28", "BOOKS", 900}))
	w.wantNotInFinal("2027-01: 12-05 CAFE -480")
}

// New purchases get a category from what ME said about the shop, or from the user.
func TestCategories(t *testing.T) {
	w := afterMove(t, novemberBuys...)
	w.load(november, december, january)
	category := func() string {
		var out []string
		for _, tx := range w.transactions() {
			if tx.StatementMonth != "" {
				out = append(out, tx.Description+": "+cmp.Or(tx.Category, "-")+" "+tx.CategoryBy)
			}
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	if got := category(); got != "BOOKS: - , CAFE: 食費/外食 history, SHOP: - " {
		t.Errorf("categories: %q", got)
	}
	if _, err := w.store.Categorize(w.id("2027-01: 11-28 BOOKS -900"), "学び"); err != nil {
		t.Fatal(err)
	}
	w.load(final("2027-01", buy{"12-05", "CAFE", 480}, buy{"11-28", "BOOKS", 900}, buy{"12-10", "BOOKS", 950}))
	if got := category(); got != "BOOKS: 学び rule, BOOKS: 学び user, CAFE: 食費/外食 history, SHOP: - " {
		t.Errorf("categories after a correction: %q", got)
	}
}

// After an import, a person sees which rows are not in the final file. Without a
// terminal, for example for an AI, there are only the month and the number.
func TestWhatTheUserSees(t *testing.T) {
	const number = `(?m)^.*2027-01.*\b2 .*final.*$`
	private := regexp.MustCompile(`CANCELLED|OTHER|7,?654|3,?210|12-0[567]|vpass|Example|TARO`)
	for _, terminal := range []bool{true, false} {
		t.Run(fmt.Sprintf("terminal %t", terminal), func(t *testing.T) {
			w := newWorld(t)
			kv := func(args ...string) string {
				t.Helper()
				code, out := w.kv(terminal, args...)
				if code != 0 {
					t.Errorf("kv %s: exit code %d\n%s", strings.Join(args, " "), code, out)
				}
				if !terminal && private.MatchString(out) {
					t.Errorf("kv %s says %q without a terminal:\n%s", strings.Join(args, " "), private.FindString(out), out)
				}
				return out
			}
			w.putInInbox(early("2027-01", buy{"12-05", "CANCELLED", 7654}, buy{"12-06", "OTHER", 3210}, buy{"12-07", "SHOP", 500}))
			if out := kv("import", "--inbox"); strings.Contains(out, "final") {
				t.Errorf("nothing is final yet:\n%s", out)
			}
			w.putInInbox(final("2027-01", buy{"12-07", "SHOP", 500}))
			out := kv("import", "--inbox")
			again := kv("import", "--inbox", "--dry-run") // changes nothing, and has nothing to say
			if !regexp.MustCompile(number).MatchString(out) || strings.Contains(again, "final") {
				t.Errorf("the number of rows is not there, or it is there in a dry run:\n%s\n%s", out, again)
			}
			w.putInInbox(early("2027-02", buy{"12-28", "MARKET", 700}))
			if out = kv("import", "--inbox"); !regexp.MustCompile(number).MatchString(out) {
				t.Errorf("the number of rows is gone after the next import:\n%s", out)
			}
			for _, row := range []string{"2026-12-05.*-7,654.*CANCELLED", "2026-12-06.*-3,210.*OTHER"} {
				if got := regexp.MustCompile(row).MatchString(out); got != terminal {
					t.Errorf("%s: shown %t, want %t:\n%s", row, got, terminal, out)
				}
			}
			if strings.Contains(out, "SHOP") {
				t.Errorf("a row that is in the final file is shown:\n%s", out)
			}
		})
	}
}

// A database from before this milestone. Nothing in it changes, and kv still knows which
// files it imported. testdata/m3.sql was made with that version, from made-up files.
func TestDatabaseFromM3(t *testing.T) {
	dump, err := os.ReadFile("testdata/m3.sql")
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, dir: t.TempDir()}
	w.options.Plugins = plugins.All()
	w.database(func(db *sql.DB) error { _, err := db.Exec(string(dump)); return err })
	before := w.dump()
	w.open(true)
	for table, rows := range before {
		if table == "settings" { // which kv.json was used last
			continue
		}
		if got := w.dump()[table]; !slices.Equal(got, rows) {
			t.Errorf("the table %s changed:\n  %s\nbefore:\n  %s", table, strings.Join(got, "\n  "), strings.Join(rows, "\n  "))
		}
	}
	for _, f := range []file{october, november} {
		if r := w.try(f); r.Status != importer.AlreadyImported {
			t.Errorf("%s: %+v", f.name, r)
		}
	}
	w.load(unfinished, december, january)
	w.want(moved...)
	w.wantNotInFinal()
}

// dump returns the rows of every table, with the columns that were there before M4.
func (w *world) dump() map[string][]string {
	w.t.Helper()
	out := map[string][]string{}
	w.database(func(db *sql.DB) error {
		tables, err := column(db, "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
		for _, table := range tables {
			columns, err := column(db, "SELECT name FROM pragma_table_info('"+table+"') WHERE name NOT LIKE '%statement%'")
			if err != nil {
				return err
			}
			if out[table], err = column(db, "SELECT json_array("+strings.Join(columns, ", ")+") FROM "+table+" ORDER BY 1"); err != nil {
				return err
			}
		}
		return err
	})
	if len(out["transactions"]) == 0 {
		w.t.Fatal("this test needs a database with transactions")
	}
	return out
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
