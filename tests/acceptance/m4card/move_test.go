package m4card

import (
	"cmp"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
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
			} else if len(extra) != 1 {
				t.Errorf("more than the month and the number:\n%s", text)
			}
			w.putInInbox(early("2027-02", buy{"12-29", "MARKET", 800}))
			if code, out := w.kv(terminal, "import", "--inbox", "--dry-run"); code != 0 || strings.Contains(out, "final file") {
				t.Errorf("a dry run has nothing to say about it: exit code %d\n%s", code, out)
			}
		})
	}
}

// linesAbout counts the lines about a stored purchase: first its ID, as in kv review, and
// then its date, its amount, and the shop.
func (w *world) linesAbout(lines []string, b buy) (n int) {
	w.t.Helper()
	var id string
	w.database(func(db *sql.DB) error {
		return db.QueryRow("SELECT id FROM transactions WHERE description = ?", b.shop).Scan(&id)
	})
	for _, line := range lines {
		words := strings.Fields(line)
		if len(words) > 0 && strings.TrimPrefix(words[0], "#") == id && slices.Contains(words, "2026-"+b.day) &&
			slices.Contains(words, fmt.Sprintf("-%d,%03d", b.yen/1000, b.yen%1000)) && slices.Contains(words, b.shop) {
			n++
		}
	}
	return n
}

// Without a terminal, kv says the same about two people who have files of the same form,
// but other shops, days, amounts, names, cards, and accounts. So its output tells none of
// them, in whatever way it is written.
func TestNothingPrivateWithoutATerminal(t *testing.T) {
	type person struct {
		id, name, meDay string
		buys            []buy
		hide            *strings.Replacer
		missing         [2]string       // the days that no file covers: with the files for January, and with those for March
		values          map[string]bool // every field of the files
	}
	one := person{"card", "Example Card", "20",
		[]buy{{"12-05", "CANCELLED", 7654}, {"12-06", "OTHER", 3210}, {"12-07", "SHOP", 501}, {"12-28", "MARKET", 700}},
		strings.NewReplacer(), [2]string{"2026-11-25 to 2026-12-04", "2026-11-25 to 2026-11-27"}, map[string]bool{}}
	two := person{"hobby", "Second Plastic", "13",
		[]buy{{"11-29", "BOOKS", 81}, {"11-30", "TRAIN", 92000}, {"12-14", "HOTEL", 6543}, {"12-19", "CAFE", 99}},
		strings.NewReplacer(cp932("ご本人"), cp932("ご家族"), cp932("ご家族"), cp932("ご本人"), "EXAMPLE TARO", "SOMEONE ELSE",
			"EXAMPLE HANAKO", "NOBODY", "1234-56", "9876-54", "6543-21", "1111-11", "EXAMPLE CARD", "ANOTHER CARD",
			"Example Card", "Second Plastic", "EXAMPLE STORE", "BAKERY", "EXAMPLE SHOP", "GARDEN", "EXAMPLE TOLL", "BRIDGE",
			cp932("カフェ　テスト"), "THEATER", "EXAMPLE REMARK", "FOR TWO", ",10.00,USD,150.0000,12/05", ",9.00,EUR,166.6667,12/09",
			"2026/12/05", "2026/12/12", "2026/12/5,", "2026/12/12,", "2026/12/04", "2026/12/11", "2026/12/4,", "2026/12/11,",
			"2026/12/03", "2026/12/10", "2026/11/28", "2026/11/27",
			"1234", "2345", "1500", "1700", "300,", "400,", "3034", "4445", "3534", "5045", "500", "600"),
		[2]string{"2026-11-25 to 2026-11-28", "2026-11-25 to 2026-11-26"}, map[string]bool{}}

	outputs := func(p person, move bool) (out []string) {
		hidden := func(f file) *file {
			f.text = p.hide.Replace(f.text)
			for _, v := range strings.FieldsFunc(f.text, func(r rune) bool { return strings.ContainsRune(",\"\r\n", r) }) {
				p.values[strings.ReplaceAll(strings.TrimPrefix(v, "-"), "/0", "/")] = true
			}
			return &f
		}
		a, b, c, d := p.buys[0], p.buys[1], p.buys[2], p.buys[3]
		var me *file
		if move {
			me = hidden(meFile("2026-11", buy{"11-" + p.meDay, a.shop, a.yen}))
		}
		w := makeWorld(t, p.id, p.name, me)
		unknown := meFile("2026-10", buy{"10-" + p.meDay, a.shop, a.yen}) // from an account that is not in kv.json
		unknown.text = strings.ReplaceAll(unknown.text, "Example Card", p.name+" 2")
		march := slices.Clone(earlyLines)
		for i := range march {
			march[i] = strings.ReplaceAll(march[i], "'27/01", "'27/03")
		}
		for i, step := range []struct {
			add  *file // into the inbox
			code int
			args string
		}{
			{hidden(early("2027-01", a, b, c)), 0, "import --inbox --dry-run"},
			{nil, 0, "import --inbox"},
			{hidden(final("2027-01", c)), 0, "import --inbox --dry-run"},
			{nil, 0, "import --inbox"}, // two rows are not in it
			{hidden(early("2027-02", d)), 0, "import --inbox"},
			{hidden(final("2027-02", d)), 0, "import --inbox"}, // everything is in it
			{hidden(final("2027-02", d)), 0, "import --inbox"}, // again
			{hidden(raw("202703.csv", march...)), 0, "import --inbox"},
			{hidden(raw("202703.csv", finalLines...)), 0, "import --inbox"}, // foreign purchases, remarks
			{hidden(final("2027-01", b, c)), 1, "import --inbox --dry-run"}, // a second final file
			{nil, 1, "import --inbox"},
			{hidden(raw("202704.csv", finalLines[:3]...)), 1, "import --inbox"}, // cut off
			{hidden(early("2027-05", a, buy{b.day, b.shop, -b.yen})), 1, "import --inbox"},
			{hidden(unknown), 1, "import --inbox"},
		} {
			if step.add != nil {
				w.putInInbox(*step.add)
			}
			code, text := w.kv(false, strings.Fields(step.args)...)
			if code != step.code {
				t.Errorf("step %d: exit code %d, want %d:\n%s", i+1, code, step.code, text)
			}
			if strings.Contains(text, "vpass") { // the same for everybody
				t.Errorf("step %d: the output has the account ref:\n%s", i+1, text)
			}
			if step.code != 0 && !strings.Contains(step.args, "--dry-run") { // a refused file stays there
				if err := os.RemoveAll(filepath.Join(w.dir, "inbox")); err != nil {
					t.Fatal(err)
				}
			}
			// After the move, kv tells everybody which days no file covers (design §6.7): from
			// the cutover to the day before the first purchase. Any other day makes a difference.
			days := p.missing[0]
			if i >= 7 {
				days = p.missing[1]
			}
			out = append(out, strings.Replace(text, days, "", 1))
		}
		return out
	}
	for _, move := range []bool{false, true} {
		a, b := outputs(one, move), outputs(two, move)
		for i := range a {
			if a[i] != b[i] {
				t.Errorf("after ME %t, step %d: the output depends on what is in the files or in kv.json:\n%s\n%s", move, i+1, a[i], b[i])
			}
		}
	}

	// The test can only see what is not the same for both.
	same := strings.FieldsFunc(cp932("1回払い １ 1 0 '27/1 '27/2 '27/3 '27/5 ご本人 ご家族 食費 カフェ "+
		"計算対象 日付 内容 金額（円） 保有金融機関 大項目 中項目 メモ 振替 ID"), func(r rune) bool { return r == ' ' })
	for v := range one.values {
		if two.values[v] && !slices.Contains(same, v) {
			t.Errorf("this test has %q in the files of both", v)
		}
	}
}

// A database from before this milestone. Nothing in it changes, and kv still knows which
// files it imported. testdata/m3.sql was made with that version, from made-up files.
func TestDatabaseFromM3(t *testing.T) {
	dump, err := os.ReadFile("testdata/m3.sql")
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, dir: t.TempDir(), card: "card", name: "Example Card"}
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
