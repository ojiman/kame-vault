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
	// run imports three files with kv: before the charges are final, the final file, and
	// one of the next month. It returns the lines of each output.
	run := func(w *world, terminal bool, early1, final1, early2 file) (out [3][]string) {
		for i, f := range []file{early1, final1, early2} {
			w.putInInbox(f)
			code, text := w.kv(terminal, "import", "--inbox")
			if code != 0 {
				w.t.Fatalf("exit code %d:\n%s", code, text)
			}
			out[i] = strings.Split(strings.TrimSpace(text), "\n")
		}
		return out
	}
	number := regexp.MustCompile(`^2027-01: 2 [a-z ,:]*not in the final file[a-z ,:]*$`)
	cancelled, other, shop := buy{"12-05", "CANCELLED", 7654}, buy{"12-06", "OTHER", 3210}, buy{"12-07", "SHOP", 500}
	first, next := early("2027-01", cancelled, other, shop), early("2027-02", buy{"12-28", "MARKET", 700})
	for _, terminal := range []bool{true, false} {
		t.Run(fmt.Sprintf("terminal %t", terminal), func(t *testing.T) {
			w := newWorld(t)
			got := run(w, terminal, first, final("2027-01", shop), next)

			// With a complete final file, the last import does the same. So every line that is
			// not in its output is about the rows that are not in the final file.
			complete := run(newWorld(t), terminal, first, final("2027-01", cancelled, other, shop), next)
			extra := slices.DeleteFunc(slices.Clone(got[2]), func(line string) bool { return slices.Contains(complete[2], line) })
			text := strings.Join(extra, "\n")
			if !slices.ContainsFunc(extra, number.MatchString) {
				t.Errorf("the number of rows is not there:\n%s", text)
			}
			// The same lines come with the final file itself, and none before it.
			for _, line := range extra {
				if slices.Contains(got[0], line) || !slices.Contains(got[1], line) {
					t.Errorf("%q: not with the final file, or already before it", line)
				}
			}
			if terminal {
				for _, b := range []buy{cancelled, other} {
					if n := w.linesAbout(extra, b); n != 1 {
						t.Errorf("%s: %d lines with its ID, date, amount, and shop, want 1:\n%s", b.shop, n, text)
					}
				}
				if strings.Contains(text, shop.shop) {
					t.Errorf("a row that is in the final file is shown:\n%s", text)
				}
			} else {
				if len(extra) != 1 {
					t.Errorf("more than the month and the number:\n%s", text)
				}
				// Other days, shops, amounts, holders, and cards: the output is the same, so nothing
				// in it tells them.
				others := func(f file) file {
					f.text = strings.NewReplacer(cp932("ご本人"), cp932("ご家族"), "EXAMPLE TARO", "SOMEONE ELSE",
						"1234-56", "9876-54", "EXAMPLE CARD", "ANOTHER CARD").Replace(f.text)
					return f
				}
				a, b, c := buy{"11-21", "BOOKS", 81}, buy{"11-30", "TRAIN", 92000}, buy{"12-14", "HOTEL", 6543}
				secret := run(newWorld(t), terminal, others(early("2027-01", a, b, c)), others(final("2027-01", c)), others(early("2027-02", buy{"12-19", "CAFE", 1})))
				for i := range got {
					if !slices.Equal(got[i], secret[i]) {
						t.Errorf("the output depends on what is in the file:\n%s\n\n%s", strings.Join(got[i], "\n"), strings.Join(secret[i], "\n"))
					}
					if text := strings.Join(got[i], "\n"); regexp.MustCompile("vpass|Example").MatchString(text) { // from kv.json
						t.Errorf("the output names the account:\n%s", text)
					}
				}
			}
			w.putInInbox(early("2027-02", buy{"12-29", "MARKET", 800}))
			if _, out := w.kv(terminal, "import", "--inbox", "--dry-run"); strings.Contains(out, "final file") {
				t.Errorf("a dry run has nothing to say about it:\n%s", out)
			}
		})
	}
}

// linesAbout counts the lines that have the date, the amount, and the shop of a stored
// purchase, and also its ID.
func (w *world) linesAbout(lines []string, b buy) (n int) {
	w.t.Helper()
	var id string
	w.database(func(db *sql.DB) error {
		return db.QueryRow("SELECT id FROM transactions WHERE description = ?", b.shop).Scan(&id)
	})
	amount := regexp.MustCompile(fmt.Sprintf(`(^|[^-+\d])-%d,%03d($|[^\d])`, b.yen/1000, b.yen%1000))
	for _, line := range lines {
		if strings.Contains(line, "2026-"+b.day) && amount.MatchString(line) && strings.Contains(line, b.shop) {
			rest := strings.NewReplacer("2026-"+b.day, "", b.shop, "").Replace(amount.ReplaceAllString(line, " "))
			if regexp.MustCompile(`\b` + id + `\b`).MatchString(rest) {
				n++
			}
		}
	}
	return n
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
	const newColumns = "%statement%"
	before := w.dump(newColumns)
	if len(before["transactions"]) == 0 {
		t.Fatal("this test needs a database with transactions")
	}
	w.open(true)
	w.sameAs(before, newColumns)
	for _, f := range []file{october, november} {
		if r := w.try(f); r.Status != importer.AlreadyImported {
			t.Errorf("%s: %+v", f.name, r)
		}
	}
	w.load(unfinished, december, january)
	w.want(moved...)
	w.wantNotInFinal()
}
