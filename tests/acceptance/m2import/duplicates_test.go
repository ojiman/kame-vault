package m2import

import (
	"fmt"
	"slices"
	"testing"

	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/pluginkit"
)

// The same file twice: kv says so and adds nothing, also when asked to read it
// again.
func TestSameFileTwice(t *testing.T) {
	w := newWorld(t)
	lines := []string{buy(1, 500, "EXAMPLE STORE"), buy(2, 800, "EXAMPLE CAFE")}
	want(t, w.load("card.csv", lines...), importer.Imported, 2, 0, 0)
	want(t, w.load("card.csv", lines...), importer.AlreadyImported, 0, 0, 0)
	want(t, w.load("card_copy.csv", lines...), importer.AlreadyImported, 0, 0, 0)
	want(t, w.again("card.csv", lines...), importer.Imported, 0, 2, 0)
	w.wantRows(
		"card_a 2026-11-01 -500 JPY EXAMPLE STORE",
		"card_a 2026-11-02 -800 JPY EXAMPLE CAFE",
	)
}

// A plugin had a bug and missed a row. After the fix, reading the file again
// adds that row only.
func TestAgainAfterPluginFix(t *testing.T) {
	w := newWorld(t)
	lines := []string{buy(1, 500, "EXAMPLE STORE"), buy(2, 800, "EXAMPLE CAFE"), buy(3, 900, "EXAMPLE BOOKS")}
	fixed := w.options
	w.options.Plugins = []pluginkit.Plugin{card{id: "test_card", missLine: 3}}
	want(t, w.load("card.csv", lines...), importer.Imported, 2, 0, 0)
	w.options = fixed
	want(t, w.again("card.csv", lines...), importer.Imported, 1, 2, 0)
	w.wantRows(
		"card_a 2026-11-01 -500 JPY EXAMPLE STORE",
		"card_a 2026-11-02 -800 JPY EXAMPLE CAFE",
		"card_a 2026-11-03 -900 JPY EXAMPLE BOOKS",
	)
}

// This month's statement, downloaded every week: 10, 20, then 30 rows.
func TestWeeklyDownloadsOfOneMonth(t *testing.T) {
	w := newWorld(t)
	var month []string
	for day := 1; day <= 30; day++ {
		month = append(month, buy(day, 100*day, "EXAMPLE STORE"))
	}
	want(t, w.load("card_week1.csv", month[:10]...), importer.Imported, 10, 0, 0)
	want(t, w.load("card_week2.csv", month[:20]...), importer.Imported, 10, 10, 0)
	want(t, w.load("card_week3.csv", month...), importer.Imported, 10, 20, 0)
	if n := len(w.rows()); n != 30 {
		t.Errorf("%d rows stored, want 30", n)
	}
}

// Overlapping files, one of them twice, in every possible order: always the same
// rows. The coffee was really bought twice; only two of the files show both.
func TestAnyOrderGivesTheSameRows(t *testing.T) {
	coffee := buy(3, 400, "EXAMPLE CAFE")
	files := [][]string{
		{buy(1, 500, "EXAMPLE STORE"), coffee},
		{coffee, coffee, buy(5, 900, "EXAMPLE BOOKS")},
		{coffee, buy(5, 900, "EXAMPLE BOOKS"), coffee, buy(9, 700, "EXAMPLE STORE")},
		{buy(1, 500, "EXAMPLE STORE"), coffee}, // the first one again
	}
	for _, order := range orders(len(files)) {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			for _, i := range order {
				w.load(fmt.Sprintf("card_%d.csv", i), files[i]...)
			}
			w.wantRows(
				"card_a 2026-11-01 -500 JPY EXAMPLE STORE",
				"card_a 2026-11-03 -400 JPY EXAMPLE CAFE",
				"card_a 2026-11-03 -400 JPY EXAMPLE CAFE",
				"card_a 2026-11-05 -900 JPY EXAMPLE BOOKS",
				"card_a 2026-11-09 -700 JPY EXAMPLE STORE",
			)
		})
	}
}

// Two equal purchases on one day. In one file, kv sees that there are two.
func TestTwoEqualPurchasesInOneFile(t *testing.T) {
	w := newWorld(t)
	coffee := buy(3, 400, "EXAMPLE CAFE")
	want(t, w.load("card.csv", coffee, coffee), importer.Imported, 2, 0, 0)
	if m := w.matched(); len(m) != 0 {
		t.Errorf("%d matched rows, want none", len(m))
	}
}

// Two equal purchases, each alone in its own file. kv stores one, shows the
// other, and adds it when the user says so. Once.
func TestTwoEqualPurchasesInTwoFiles(t *testing.T) {
	w := newWorld(t)
	first := []string{buy(3, 400, "EXAMPLE CAFE")}
	second := []string{buy(3, 400, "EXAMPLE CAFE"), buy(4, 700, "EXAMPLE STORE")}
	want(t, w.load("card_1.csv", first...), importer.Imported, 1, 0, 0)
	r := w.load("card_2.csv", second...)
	want(t, r, importer.Imported, 1, 1, 0)

	m := w.matched()
	if len(m) != 1 {
		t.Fatalf("%d matched rows, want 1", len(m))
	}
	got := m[0]
	if got.Batch != r.Batch || got.Line != 2 || got.File != "card_2.csv" || got.Account != "card_a" ||
		got.Date != nov(3) || got.Amount.Minor != -400 || got.Description != "EXAMPLE CAFE" ||
		got.Stored != 1 || got.Added {
		t.Errorf("matched row: %+v", got)
	}

	// Reading the file again does not list the row a second time.
	w.again("card_2.csv", second...)
	if m := w.matched(); len(m) != 1 || m[0] != got {
		t.Errorf("matched rows after reading the file again: %+v, want only %+v", m, got)
	}

	if err := w.store.AddMatched(got.Batch, got.Line); err != nil {
		t.Fatalf("add: %v", err)
	}
	both := []string{
		"card_a 2026-11-03 -400 JPY EXAMPLE CAFE",
		"card_a 2026-11-03 -400 JPY EXAMPLE CAFE",
		"card_a 2026-11-04 -700 JPY EXAMPLE STORE",
	}
	w.wantRows(both...)
	if m := w.matched(); len(m) != 1 || !m[0].Added || m[0].Stored != 2 {
		t.Errorf("matched rows after adding: %+v", m)
	}

	if err := w.store.AddMatched(got.Batch, got.Line); err == nil {
		t.Error("the same row was added twice")
	}
	w.again("card_1.csv", first...)
	w.again("card_2.csv", second...)
	w.load("card_1.csv", first...)
	w.wantRows(both...)
	if m := w.matched(); len(m) != 1 || !m[0].Added || m[0].File != "card_2.csv" || m[0].Line != 2 {
		t.Errorf("matched rows after reading both files again: %+v, want only the added one", m)
	}
	if err := w.store.AddMatched(r.Batch, 99); err == nil {
		t.Error("a row that does not exist was added")
	}
}

// A row that the user left out of totals does not come back next week.
func TestRowLeftOutOfTotalsStaysOut(t *testing.T) {
	w := newWorld(t)
	w.load("card_1.csv", buyFlag(1, 500, "EXAMPLE STORE", "in"))
	txs, err := w.store.Transactions()
	if err != nil || len(txs) != 1 {
		t.Fatalf("transactions: %d, %v", len(txs), err)
	}
	if err := w.store.SetIncludeInTotals(txs[0].ID, false); err != nil {
		t.Fatal(err)
	}
	// It is the user's change, not a difference between files.
	want(t, w.load("card_2.csv", buyFlag(1, 500, "EXAMPLE STORE", "in"), buy(2, 800, "EXAMPLE CAFE")),
		importer.Imported, 1, 1, 0)
	w.wantRows(
		"card_a 2026-11-01 -500 JPY EXAMPLE STORE out",
		"card_a 2026-11-02 -800 JPY EXAMPLE CAFE",
	)
}

// What makes two rows equal: account, date, currency, amount, and description.
func TestWhatIsADuplicate(t *testing.T) {
	const row = "CARD-A,2026-11-01,-500,JPY,EXAMPLE STORE,,"
	for _, c := range []struct {
		name, first, second string
		same                bool
	}{
		{"other account", row, "CARD-B,2026-11-01,-500,JPY,EXAMPLE STORE,,", false},
		{"other date", row, "CARD-A,2026-11-02,-500,JPY,EXAMPLE STORE,,", false},
		{"other amount", row, "CARD-A,2026-11-01,-501,JPY,EXAMPLE STORE,,", false},
		{"refund", row, "CARD-A,2026-11-01,500,JPY,EXAMPLE STORE,,", false},
		{"other currency", row, "CARD-A,2026-11-01,-500,USD,EXAMPLE STORE,,", false},
		{"other shop", row, "CARD-A,2026-11-01,-500,JPY,EXAMPLE STORE 2,,", false},
		{"small letters", row, "CARD-A,2026-11-01,-500,JPY,Example Store,,", false},
		{"number in a circle", "CARD-A,2026-11-01,-500,JPY,SHOP 1,,", "CARD-A,2026-11-01,-500,JPY,SHOP ①,,", false},
		{"full-width letters", row, "CARD-A,2026-11-01,-500,JPY,ＥＸＡＭＰＬＥ　ＳＴＯＲＥ,,", true},
		{"half-width kana", "CARD-A,2026-11-01,-500,JPY,ガソリン,,", "CARD-A,2026-11-01,-500,JPY,ｶﾞｿﾘﾝ,,", true},
		{"more spaces", row, "CARD-A,2026-11-01,-500,JPY, EXAMPLE   STORE ,,", true},
		{"no space", row, "CARD-A,2026-11-01,-500,JPY,EXAMPLESTORE,,", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.load("card_1.csv", c.first)
			if c.same {
				want(t, w.load("card_2.csv", c.second), importer.Imported, 0, 1, 0)
			} else {
				want(t, w.load("card_2.csv", c.second), importer.Imported, 1, 0, 0)
			}
		})
	}
}

// With an ID, only the ID counts. When two files disagree about the same row,
// the first one stays and the report says so.
func TestKnownID(t *testing.T) {
	old := buyID(1, 100, "EXAMPLE STORE", "id-1")
	edited := buyID(1, 120, "EXAMPLE STORE", "id-1")
	other := buyID(1, 100, "EXAMPLE STORE", "id-2") // equal, but another purchase

	w := newWorld(t)
	want(t, w.load("card_1.csv", old), importer.Imported, 1, 0, 0)
	r := w.load("card_2.csv", other, edited)
	want(t, r, importer.Imported, 1, 0, 1)
	if !slices.Equal(r.DifferentLines, []int{3}) {
		t.Errorf("different lines %v, want [3]", r.DifferentLines)
	}
	want(t, w.load("card_3.csv", old, other), importer.Imported, 0, 2, 0)
	w.wantRows(
		"card_a 2026-11-01 -100 JPY EXAMPLE STORE",
		"card_a 2026-11-01 -100 JPY EXAMPLE STORE",
	)
	if m := w.matched(); len(m) != 0 {
		t.Errorf("%d matched rows, want none: an ID leaves nothing to decide", len(m))
	}

	// The other way round, the other amount stays.
	w = newWorld(t)
	want(t, w.load("card_2.csv", edited), importer.Imported, 1, 0, 0)
	want(t, w.load("card_1.csv", old), importer.Imported, 0, 0, 1)
	w.wantRows("card_a 2026-11-01 -120 JPY EXAMPLE STORE")
}

// One file that contradicts itself about an ID is refused.
func TestSameIDTwiceInOneFile(t *testing.T) {
	w := newWorld(t)
	r := w.load("card.csv", buyID(1, 100, "EXAMPLE STORE", "id-1"), buyID(1, 120, "EXAMPLE STORE", "id-1"))
	want(t, r, importer.Refused, 0, 0, 0)
	w.wantRows()
}

// Rows without an ID that are equal, but one file counts them in totals and the
// other does not: one purchase, the first file wins, and the report says so.
func TestFilesDisagreeAboutTotals(t *testing.T) {
	in, out := buyFlag(1, 500, "EXAMPLE STORE", "in"), buyFlag(1, 500, "EXAMPLE STORE", "out")

	w := newWorld(t)
	w.load("card_1.csv", in)
	want(t, w.load("card_2.csv", out), importer.Imported, 0, 0, 1)
	w.wantRows("card_a 2026-11-01 -500 JPY EXAMPLE STORE")

	w = newWorld(t)
	w.load("card_2.csv", out)
	want(t, w.load("card_1.csv", in), importer.Imported, 0, 0, 1)
	w.wantRows("card_a 2026-11-01 -500 JPY EXAMPLE STORE out")
}

// Two equal purchases, only one of them in totals. A second file shows one of
// the two. Rows with the same flags belong together, so the order does not matter.
func TestEqualRowsWithDifferentFlags(t *testing.T) {
	in, out := buyFlag(1, 500, "EXAMPLE STORE", "in"), buyFlag(1, 500, "EXAMPLE STORE", "out")
	both := []string{
		"card_a 2026-11-01 -500 JPY EXAMPLE STORE",
		"card_a 2026-11-01 -500 JPY EXAMPLE STORE out",
	}

	w := newWorld(t)
	w.load("card_1.csv", in)
	want(t, w.load("card_2.csv", in, out), importer.Imported, 1, 1, 0)
	w.wantRows(both...)

	// Here the row that fits is the second one.
	w = newWorld(t)
	w.load("card_1.csv", in)
	want(t, w.load("card_2.csv", out, in), importer.Imported, 1, 1, 0)
	w.wantRows(both...)

	w = newWorld(t)
	w.load("card_2.csv", in, out)
	want(t, w.load("card_1.csv", in), importer.Imported, 0, 1, 0)
	w.wantRows(both...)
}

// Nothing fits exactly: rows are paired in the order of their lines.
func TestRowsAreMatchedInLineOrder(t *testing.T) {
	w := newWorld(t)
	w.load("card_1.csv", buyFlag(1, 100, "EXAMPLE STORE", "out"))
	r := w.load("card_2.csv", buyFlag(1, 100, "EXAMPLE STORE", "in"), buyFlag(1, 100, "EXAMPLE STORE", "transfer"))
	want(t, r, importer.Imported, 1, 0, 1)
	if !slices.Equal(r.DifferentLines, []int{2}) {
		t.Errorf("different lines %v, want [2]", r.DifferentLines)
	}
	w.wantRows(
		"card_a 2026-11-01 -100 JPY EXAMPLE STORE out",
		"card_a 2026-11-01 -100 JPY EXAMPLE STORE transfer",
	)
}
