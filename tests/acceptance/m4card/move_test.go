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
	cancelled, other, shop := buy{"12-05", "CANCELLED", 7654}, buy{"12-06", "OTHER", 3210}, buy{"12-07", "SHOP", 500}
	for _, terminal := range []bool{true, false} {
		t.Run(fmt.Sprintf("terminal %t", terminal), func(t *testing.T) {
			// run imports three files with kv: before the charges are final, the final file,
			// and one of the next month. It returns the lines of each output.
			run := func(w *world, last file) (out [3][]string) {
				for i, f := range []file{early("2027-01", cancelled, other, shop), last, early("2027-02", buy{"12-28", "MARKET", 700})} {
					w.putInInbox(f)
					code, text := w.kv(terminal, "import", "--inbox")
					if code != 0 {
						t.Fatalf("exit code %d:\n%s", code, text)
					}
					out[i] = strings.Split(strings.TrimSpace(text), "\n")
				}
				return out
			}
			w, complete := newWorld(t), newWorld(t)
			got, want := run(w, final("2027-01", shop)), run(complete, final("2027-01", cancelled, other, shop))

			// The last import does the same in both worlds. So every line that is only in the
			// output of the first one is about the rows that are not in the final file.
			extra := slices.DeleteFunc(slices.Clone(got[2]), func(line string) bool { return slices.Contains(want[2], line) })
			lines := []string{`^2027-01: 2 [a-z ,:]*not in the final file[a-z ,:]*$`}
			if terminal {
				for _, row := range []struct{ shop, text string }{{"CANCELLED", "2026-12-05.*-7,654.*CANCELLED"}, {"OTHER", "2026-12-06.*-3,210.*OTHER"}} {
					var id string
					w.database(func(db *sql.DB) error {
						return db.QueryRow("SELECT id FROM transactions WHERE description = ?", row.shop).Scan(&id)
					})
					lines = append(lines, `^\s*`+id+`\s.*`+row.text)
				}
			}
			ok := len(extra) == len(lines)
			for i := 0; ok && i < len(lines); i++ {
				ok = regexp.MustCompile(lines[i]).MatchString(extra[i])
			}
			if !ok {
				t.Errorf("about the rows that are not in the final file:\n%s\nwant lines like\n%s", strings.Join(extra, "\n"), strings.Join(lines, "\n"))
			}
			// The same lines come with the final file itself, and none before it.
			for _, line := range extra {
				if slices.Contains(got[0], line) || !slices.Contains(got[1], line) {
					t.Errorf("%q: not with the final file, or already before it", line)
				}
			}
			w.putInInbox(early("2027-02", buy{"12-29", "MARKET", 800}))
			if _, out := w.kv(terminal, "import", "--inbox", "--dry-run"); strings.Contains(out, "final file") {
				t.Errorf("a dry run has nothing to say about it:\n%s", out)
			}
			private := regexp.MustCompile(`CANCELLED|OTHER|SHOP|MARKET|7,?654|3,?210|vpass|Example|TARO|\d[-/.月]\d\d?[-/.月]\d`)
			for _, out := range got {
				if text := strings.Join(out, "\n"); !terminal && private.MatchString(text) {
					t.Errorf("kv says %q without a terminal:\n%s", private.FindString(text), text)
				}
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
	if len(before["transactions"]) == 0 {
		t.Fatal("this test needs a database with transactions")
	}
	w.open(true)
	w.sameAs(before)
	for _, f := range []file{october, november} {
		if r := w.try(f); r.Status != importer.AlreadyImported {
			t.Errorf("%s: %+v", f.name, r)
		}
	}
	w.load(unfinished, december, january)
	w.want(moved...)
	w.wantNotInFinal()
}
