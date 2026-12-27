package m3categories

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/migrate"
)

// The review has one line for each shop with rows that count in totals and have no
// category. The newest is first.
func TestReview(t *testing.T) {
	w := newWorld(t, standard())
	w.wantReview()
	w.load(october(
		me{day: "10-01", text: "MARKET", category: "食費/食費"}, // only a major category is a category
		me{day: "10-02", text: "BOOKS", category: "趣味/本"},
		me{day: "10-03", text: "OLD", category: "未分類/未分類"},
		me{day: "10-04", text: "TO THE BANK", category: "振替/振替", transfer: true},
		me{day: "10-05", text: "PAID FOR WORK", category: "仕事/仕事", out: true},
	), cardFile("card_1", "11-28 BOOKS", "11-26 BOOKS", "11-29 SHOP", "11-27 ＳＨＯＰ", "11-30 SHOP @B",
		"12-01 TRANSFER transfer", "12-02 NOT MINE out"))
	w.wantReview("11-30 SHOP @B x1", "11-29 SHOP x2", "11-28 BOOKS x3", "10-03 OLD x1")

	// Of these rows, the ME categories that kv.json has no place for.
	if got := w.review().Unmapped; !slices.Equal(got, []string{"未分類/未分類", "趣味/本"}) {
		t.Errorf("without a mapping: %q", got)
	}

	w.set("11-29 SHOP", "食費", 1)
	w.set("10-03 OLD", "学び", 0)
	w.wantReview("11-30 SHOP @B x1", "11-28 BOOKS x3")
	if got := w.review().Unmapped; !slices.Equal(got, []string{"趣味/本"}) {
		t.Errorf("without a mapping: %q", got)
	}
	w.set("11-29 SHOP", "", 0) // what the user set to uncategorized is there again
	w.wantReview("11-30 SHOP @B x1", "11-29 SHOP x1", "11-28 BOOKS x3")
	w.set("10-01 MARKET", "", 0) // its ME category has a place, so only the row is listed
	w.wantReview("11-30 SHOP @B x1", "11-29 SHOP x1", "11-28 BOOKS x3", "10-01 MARKET x1")
	if got := w.review().Unmapped; !slices.Equal(got, []string{"趣味/本"}) {
		t.Errorf("without a mapping: %q", got)
	}
}

// A choice that kv does not understand changes nothing.
func TestCategorizeRefuses(t *testing.T) {
	w := newWorld(t, standard())
	w.load(cardFile("card_1", "11-26 CAFE", "11-27 CAFE"))
	for _, category := range []string{"外食", "食費/カフェ", "食費/", "/外食", " 食費", "none"} {
		if _, err := w.store.Categorize(w.id("11-26 CAFE"), category); err == nil {
			t.Errorf("%q was taken", category)
		}
	}
	if _, err := w.store.Categorize(12345, "食費"); err == nil {
		t.Error("a row that is not there was taken")
	}
	w.want("11-26 CAFE: -", "11-27 CAFE: -")

	// The same last name, two categories.
	w.set("11-26 CAFE", "その他", 1)
	w.set("11-26 CAFE", "車/その他", 0)
	w.want("11-26 CAFE: 車/その他 (user)", "11-27 CAFE: その他 (rule)")
}

// A file that comes in again, and a row that the user adds as a separate purchase.
func TestImportedAgain(t *testing.T) {
	w := newWorld(t, standard())
	files := []file{october(me{day: "10-05", text: "CAFE", category: "食費/カフェ"}),
		cardFile("card_1", "11-26 CAFE", "11-26 SHOP", "11-27 SHOP", "11-28 ODD")}
	w.load(files...)
	w.set("11-26 SHOP", "交際", 1)
	w.set("11-28 ODD", "", 0)
	want := []string{"10-05 CAFE: 食費/外食 (source)", "11-26 CAFE: 食費/外食 (history)", "11-26 SHOP: 交際 (user)",
		"11-27 SHOP: 交際 (rule)", "11-28 ODD: - (user)"}
	facts := w.facts()
	w.load(files...)
	w.want(want...)
	w.options.Again = true
	w.load(files...)
	w.want(want...)
	w.wantFacts(facts)
	w.options.Again = false

	w.load(cardFile("card_2", "11-26 CAFE", "11-26 SHOP"))
	matched, err := w.store.Matched()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range matched[len(matched)-2:] {
		if err := w.store.AddMatched(m.Batch, m.Line); err != nil {
			t.Fatal(err)
		}
	}
	w.want(append(want, "11-26 CAFE: 食費/外食 (history)", "11-26 SHOP: 交際 (rule)")...)
}

// A dry run says what would come in, and changes no category.
func TestDryRun(t *testing.T) {
	w := newWorld(t, standard())
	w.load(cardFile("card_1", "11-26 CAFE"))
	w.options.DryRun = true
	w.load(october(me{day: "10-05", text: "CAFE", category: "食費/カフェ"}))
	w.want("11-26 CAFE: -")
}

// Whatever happens to categories, the database still has what the ME files say. The
// helpers check after each change that nothing but the category is different.
func TestVerifyAfterwards(t *testing.T) {
	w := newWorld(t, small())
	export := t.TempDir()
	files := []file{october(me{day: "10-05", text: "CAFE", category: "食費/カフェ"}, me{day: "10-06", text: "PARTY", category: "交際費/交際費"},
		me{day: "10-07", text: "TO THE BANK", category: "交際費/交際費", transfer: true}, me{day: "10-08", text: "WORK", category: "趣味/本", out: true}),
		meFile("2026-11")}
	for _, f := range files {
		w.write(filepath.Join(export, f.name), f.text)
	}
	w.load(files...)
	w.set("10-05 CAFE", "交際", 0)
	w.set("10-06 PARTY", "", 0)
	w.set("10-07 TO THE BANK", "食費", 0)
	o := small()
	o.mapping = map[string]string{"趣味/本": "学び"}
	w.mustReopen(o)
	o.tree[1].Name, o.changes = "つきあい", map[string]string{"交際": "つきあい"}
	w.mustReopen(o)
	w.want("10-05 CAFE: つきあい (user)", "10-06 PARTY: - (user)", "10-07 TO THE BANK: 食費 (user)", "10-08 WORK: 学び (source)")
	results, err := migrate.Verify(w.store, export)
	if err != nil || len(results) == 0 {
		t.Fatalf("%+v, %v", results, err)
	}
	for _, r := range results {
		if !r.Same() {
			t.Errorf("%+v", r)
		}
	}
}

// A database from before this milestone. Its rows get their categories when it is
// opened for the first time, and nothing else in it changes. testdata/m2.sql was made
// with that version, from made-up files.
func TestDatabaseFromM2(t *testing.T) {
	dump, err := os.ReadFile("testdata/m2.sql")
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, dir: t.TempDir()}
	w.database(func(db *sql.DB) error { _, err := db.Exec(string(dump)); return err })
	before := w.tables()
	delete(before, "settings") // which kv.json was used last
	w.mustOpen(standard())
	w.wantTables(before)
	w.want("10-05 CAFE: 食費/外食 (source)", "10-06 BOOKS: -", "11-26 CAFE: 食費/外食 (history)", "11-26 ＳＨＯＰ: -", "11-27 SHOP: -")
	w.set("11-27 SHOP", "学び", 1) // also finds the other spelling in an old row
	w.wantRow("11-26 ＳＨＯＰ", "学び (rule)")
}

// The commands, as the user sees them.
func TestCommands(t *testing.T) {
	w := newWorld(t, standard())
	// Give the rows numbers that cannot be a date, an amount, or a count: from 54322 on.
	w.load(cardFile("card_0", "11-25 FIRST"))
	w.set("11-25 FIRST", "学び", 0)
	w.database(func(db *sql.DB) error {
		_, err := db.Exec("UPDATE sqlite_sequence SET seq = 54321 WHERE name = 'transactions'")
		return err
	})
	var lines []string
	for i := range 21 {
		lines = append(lines, fmt.Sprintf("11-26 SHOP%02d", i))
	}
	lines = append(lines, "11-27 SHOP00", "11-25 CAFE", "11-26 CAFE") // 24 rows, 22 shops
	w.putInInbox(cardFile("card_1", lines...))
	shops := func(out string) int { return len(regexp.MustCompile(`(?m)^.*(SHOP|CAFE).*$`).FindAllString(out, -1)) }
	kv := func(want string, args ...string) string {
		t.Helper()
		code, out := w.kv(true, args...)
		if code != 0 || !regexp.MustCompile(want).MatchString(out) {
			t.Errorf("kv %s: exit code %d, want %q in\n%s", strings.Join(args, " "), code, want, out)
		}
		return out
	}

	kv(`\b24 rows\b`, "import", "--inbox") // it says how many rows have no category
	if out := kv(`\b2 more\b`, "review"); shops(out) != 20 {
		t.Errorf("%d lines, want 20:\n%s", shops(out), out)
	}
	if out := kv("SHOP00", "review", "--all"); shops(out) != 22 || strings.Contains(out, " more") {
		t.Errorf("%d lines, want 22:\n%s", shops(out), out)
	}
	// The line of a shop has the number of its newest row, for kv categorize.
	line := regexp.MustCompile(`(?m)^.*SHOP00.*$`).FindString(kv("SHOP00", "review"))
	id := regexp.MustCompile(`\b543\d\d\b`).FindString(line)
	if want := fmt.Sprint(w.id("11-27 SHOP00")); id != want {
		t.Fatalf("the line of SHOP00 has the number %q, want %s: %q", id, want, line)
	}
	kv(`\b1\b`, "categorize", id, "食費/外食") // one other row was filled
	w.wantRow("11-27 SHOP00", "食費/外食 (user)")
	w.wantRow("11-26 SHOP00", "食費/外食 (rule)")
	kv("", "categorize", fmt.Sprint(w.id("11-26 CAFE")), "食費")
	if out := kv("SHOP", "review"); shops(out) != 20 || strings.Contains(out, " more") {
		t.Errorf("20 shops are left, so there are no more:\n%s", out)
	}
	kv("", "categorize", id, "none")
	w.wantRow("11-27 SHOP00", "- (user)")

	for _, args := range [][]string{{"categorize", id, "外食"}, {"categorize", "12345", "食費"}, {"categorize", "x", "食費"},
		{"categorize", id}, {"review", "--no-such-flag"}} {
		if code, out := w.kv(true, args...); code == 0 {
			t.Errorf("kv %s worked:\n%s", strings.Join(args, " "), out)
		}
	}
}

// Descriptions are for a person only (design §8).
func TestWithoutATerminal(t *testing.T) {
	w := newWorld(t, standard())
	w.putInInbox(cardFile("card_1", "11-26 CAFE", "11-27 CAFE"))
	if code, out := w.kv(false, "import", "--inbox"); code != 0 || !strings.Contains(out, "2 rows") || strings.Contains(out, "CAFE") {
		t.Errorf("import: exit code %d\n%s", code, out)
	}
	for _, args := range [][]string{{"review"}, {"review", "--all"}, {"categorize", fmt.Sprint(w.id("11-26 CAFE")), "食費"}} {
		if code, out := w.kv(false, args...); code == 0 || !strings.Contains(out, "person") || strings.Contains(out, "CAFE") {
			t.Errorf("kv %s: exit code %d\n%s", strings.Join(args, " "), code, out)
		}
	}
	w.want("11-26 CAFE: -", "11-27 CAFE: -")
}
