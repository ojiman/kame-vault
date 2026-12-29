package m4card

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins/smbccard"
)

// The same payment month, downloaded every week and once more when it is final. Every
// purchase is stored once, in whatever order the files come.
func TestEveryPurchaseOnce(t *testing.T) {
	a, b, c, d := buy{"11-28", "BOOKS", 900}, buy{"12-05", "SHOP", 500}, buy{"12-05", "SHOP", 500}, buy{"12-20", "MARKET", 700}
	inEveryOrder(t, newWorld, []file{
		early("2027-01", a),
		early("2027-01", b, a),
		early("2027-01", c, b, a), // two equal purchases on one day
		final("2027-01", a, b, c, d),
	}, func(w *world) {
		w.want("2027-01: 11-28 BOOKS -900", "2027-01: 12-05 SHOP -500", "2027-01: 12-05 SHOP -500", "2027-01: 12-20 MARKET -700")
		w.wantNotInFinal()
	})
}

// What is stored and what kv reports for the files of one or two months, in every order.
func TestBeforeAndAfter(t *testing.T) {
	shop, books := buy{"12-05", "SHOP", 500}, buy{"12-06", "BOOKS", 900}
	for name, c := range map[string]struct {
		files      []file
		rows       []string
		notInFinal []string
	}{
		"the shop is written in other letters": {
			files: []file{early("2027-01", buy{"12-05", "SHOP 1 カフェ", 500}), final("2027-01", buy{"12-05", "ＳＨＯＰ　１　カフェ", 500})},
			rows:  []string{"2027-01: 12-05 * -500"},
		},
		"cancelled": {
			files:      []file{early("2027-01", shop, books), final("2027-01", books)},
			rows:       []string{"2027-01: 12-05 SHOP -500", "2027-01: 12-06 BOOKS -900"},
			notInFinal: []string{"2027-01: 12-05 SHOP -500"},
		},
		"another amount": {
			files:      []file{early("2027-01", shop), final("2027-01", buy{"12-05", "SHOP", 510})},
			rows:       []string{"2027-01: 12-05 SHOP -500", "2027-01: 12-05 SHOP -510"},
			notInFinal: []string{"2027-01: 12-05 SHOP -500"},
		},
		"one of two equal ones cancelled": {
			files:      []file{early("2027-01", shop, shop), final("2027-01", shop)},
			rows:       []string{"2027-01: 12-05 SHOP -500", "2027-01: 12-05 SHOP -500"},
			notInFinal: []string{"2027-01: 12-05 SHOP -500"},
		},
		"cancelled before the last early file": {
			files:      []file{early("2027-01", shop), early("2027-01", books), final("2027-01", books)},
			rows:       []string{"2027-01: 12-05 SHOP -500", "2027-01: 12-06 BOOKS -900"},
			notInFinal: []string{"2027-01: 12-05 SHOP -500"},
		},
		"not final yet": {
			files: []file{early("2027-01", shop), early("2027-01", books)},
			rows:  []string{"2027-01: 12-05 SHOP -500", "2027-01: 12-06 BOOKS -900"},
		},
		"two equal purchases in two final months": {
			files: []file{final("2026-12", shop), final("2027-01", shop)},
			rows:  []string{"2026-12: 12-05 SHOP -500", "2027-01: 12-05 SHOP -500"},
		},
		"two equal purchases in two months, before and after": {
			files: []file{early("2026-12", shop), final("2026-12", shop), early("2027-01", shop), final("2027-01", shop)},
			rows:  []string{"2026-12: 12-05 SHOP -500", "2027-01: 12-05 SHOP -500"},
		},
		"moved to the next month": {
			files:      []file{early("2026-12", shop, books), final("2026-12", books), final("2027-01", shop)},
			rows:       []string{"2026-12: 12-05 SHOP -500", "2026-12: 12-06 BOOKS -900", "2027-01: 12-05 SHOP -500"},
			notInFinal: []string{"2026-12: 12-05 SHOP -500"},
		},
		"moved, but the first month is not final": {
			files: []file{early("2026-12", shop, books), early("2027-01", shop)},
			rows:  []string{"2026-12: 12-05 SHOP -500", "2026-12: 12-06 BOOKS -900", "2027-01: 12-05 SHOP -500"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			inEveryOrder(t, newWorld, c.files, func(w *world) {
				if len(c.rows) == 1 && strings.Contains(c.rows[0], "*") { // the first spelling stays
					if n := len(w.rows()); n != 1 {
						w.t.Errorf("%d rows, want 1: %q", n, w.rows())
					}
				} else {
					w.want(c.rows...)
				}
				w.wantNotInFinal(c.notInFinal...)
			})
		})
	}
}

// The user decides about a row that is not in the final file. After that, kv does not
// report it any more.
func TestTheUserDecides(t *testing.T) {
	shop, books := buy{"12-05", "SHOP", 500}, buy{"12-06", "BOOKS", 900}
	w := newWorld(t)
	w.load(early("2027-01", shop, shop, books), final("2027-01", shop))
	both := []string{"2027-01: 12-05 SHOP -500", "2027-01: 12-06 BOOKS -900"}
	w.wantNotInFinal(both...)
	w.load(early("2027-02", buy{"12-28", "MARKET", 700})) // still there after another month
	w.wantNotInFinal(both...)
	w.leaveOut("2027-01: 12-06 BOOKS -900")
	w.wantNotInFinal("2027-01: 12-05 SHOP -500")
	w.leaveOut("2027-01: 12-05 SHOP -500")
	w.wantNotInFinal()
	w.load(early("2027-01", shop, shop, books)) // and it does not come back
	w.wantNotInFinal()
	if n := len(w.rows()); n != 4 {
		t.Errorf("%d rows, want 4: %q", n, w.rows())
	}

	// A row that the user added as a separate purchase is not in the final file either.
	w = newWorld(t)
	w.load(early("2027-01", shop), final("2027-01", shop))
	matched, err := w.store.Matched()
	if err != nil || len(matched) != 1 {
		t.Fatalf("matched rows: %+v, %v", matched, err)
	}
	if err := w.store.AddMatched(matched[0].Batch, matched[0].Line); err != nil {
		t.Fatal(err)
	}
	w.want("2027-01: 12-05 SHOP -500", "2027-01: 12-05 SHOP -500")
	w.wantNotInFinal()
}

// A payment month has one final list. A file with another one is refused, whichever of
// them comes first.
func TestSecondFinalFile(t *testing.T) {
	shop, books := buy{"12-05", "SHOP", 500}, buy{"12-06", "BOOKS", 900}
	first := final("2027-01", shop, books)
	for name, second := range map[string]file{
		"another amount": final("2027-01", buy{"12-05", "SHOP", 510}, books),
		"one row more":   final("2027-01", shop, books, shop),
		"one row less":   final("2027-01", shop),
	} {
		t.Run(name, func(t *testing.T) {
			for _, files := range [][2]file{{first, second}, {second, first}} {
				w := newWorld(t)
				w.load(files[0])
				w.refuse(files[1])
				w.options.Again = true // does not help
				w.refuse(files[1])
				w.options.Again = false
				w.load(early("2027-02", shop), final("2027-02", shop)) // another month goes in as before
				w.wantNotInFinal()
			}
		})
	}
	w := newWorld(t)
	w.load(first, final("2027-01", books, shop)) // the same rows in another order
	w.want("2027-01: 12-05 SHOP -500", "2027-01: 12-06 BOOKS -900")
	w.wantNotInFinal()
}

// broken is the plugin with a mistake: it does not see purchases at NEW SHOP, and reads
// 510 yen as 500.
type broken struct{ pluginkit.Plugin }

func (b broken) Parse(r io.Reader, name string) (*pluginkit.Result, error) {
	res, err := b.Plugin.Parse(r, name)
	if err == nil {
		res.Transactions = slices.DeleteFunc(res.Transactions, func(t pluginkit.Transaction) bool { return t.Description == "NEW SHOP" })
		for i := range res.Transactions {
			if a := &res.Transactions[i].Amount; a.Minor == -510 {
				a.Minor = -500
			}
		}
	}
	return res, err
}

// After a plugin was fixed, --again replaces the final list, but only with the file that
// the list was made from.
func TestAgainAfterPluginFix(t *testing.T) {
	shop, missed := buy{"12-05", "SHOP", 500}, buy{"12-06", "NEW SHOP", 900}
	old, fixed := []pluginkit.Plugin{broken{smbccard.New()}}, []pluginkit.Plugin{smbccard.New()}
	complete, other := final("2027-01", shop, missed), final("2027-01", shop)

	w := newWorld(t)
	w.options.Plugins = old
	w.load(complete, other) // the same rows for the broken plugin
	w.want("2027-01: 12-05 SHOP -500")
	w.options.Plugins, w.options.Again = fixed, true
	w.load(complete)
	w.want("2027-01: 12-05 SHOP -500", "2027-01: 12-06 NEW SHOP -900")
	w.wantNotInFinal()
	w.refuse(other)

	w = newWorld(t)
	w.options.Plugins = old
	w.load(other, complete) // now the list is made from the other file
	w.options.Plugins, w.options.Again = fixed, true
	w.refuse(complete)
	w.want("2027-01: 12-05 SHOP -500")

	// The old amount is still stored, but it is not in the new list.
	w = newWorld(t)
	w.options.Plugins = old
	wrong := final("2027-01", buy{"12-05", "SHOP", 510})
	w.load(wrong)
	w.want("2027-01: 12-05 SHOP -500")
	w.options.Plugins, w.options.Again = fixed, true
	w.load(wrong)
	w.want("2027-01: 12-05 SHOP -500", "2027-01: 12-05 SHOP -510")
	w.wantNotInFinal("2027-01: 12-05 SHOP -500")
}

// kv matched looks at one payment month only.
func TestMatchedRows(t *testing.T) {
	shop := buy{"12-05", "SHOP", 500}
	december, january := final("2026-12", shop), final("2027-01", shop)
	if december.text != january.text {
		t.Fatal("this test needs two files with the same bytes")
	}
	w := newWorld(t)
	w.load(early("2026-12", shop), early("2027-01", shop), december, january)
	// matched returns the only row that was matched in the final file of a month.
	matched := func(name string) store.MatchedRow {
		t.Helper()
		rows, err := w.store.Matched()
		rows = slices.DeleteFunc(rows, func(m store.MatchedRow) bool { return m.File != name })
		if err != nil || len(rows) != 1 {
			t.Fatalf("matched rows of %s: %+v, %v", name, rows, err)
		}
		return rows[0]
	}
	if a, b := matched(december.name).Stored, matched(january.name).Stored; a != 1 || b != 1 {
		t.Errorf("stored: %d in December, %d in January, want 1 and 1", a, b)
	}
	if m := matched(january.name); w.store.AddMatched(m.Batch, m.Line) != nil {
		t.Fatal("the row of January cannot be added")
	}
	w.want("2026-12: 12-05 SHOP -500", "2027-01: 12-05 SHOP -500", "2027-01: 12-05 SHOP -500")
	if a, b := matched(december.name).Stored, matched(january.name).Stored; a != 1 || b != 2 {
		t.Errorf("stored after adding one: %d in December, %d in January, want 1 and 2", a, b)
	}
}

// The same file is told, also if only its name says that it is for another month.
func TestSameFile(t *testing.T) {
	w := newWorld(t)
	files := []file{early("2027-01", buy{"12-05", "SHOP", 500}), final("2026-12", buy{"11-05", "SHOP", 500}), final("2027-01", buy{"11-05", "SHOP", 500})}
	for _, f := range files {
		if r := w.try(f); r.Status != importer.Imported || r.Inserted != 1 {
			t.Errorf("%s: %+v", f.name, r)
		}
	}
	for _, f := range files {
		if r := w.try(f); r.Status != importer.AlreadyImported {
			t.Errorf("%s again: %+v", f.name, r)
		}
	}
}
