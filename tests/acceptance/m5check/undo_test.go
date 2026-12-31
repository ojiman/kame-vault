package m5check

import (
	"path/filepath"
	"strings"
	"testing"
)

// shops makes one shop for each place that a category can come from (design §6.8). The row
// that the tests change is the one of 12-10.
func shops(t *testing.T) *world {
	t.Helper()
	w := moved(t, settings(), tx{Day: "2026-11-01", Text: "HISTORY", Amount: -401, Category: "食費/外食"},
		tx{Day: "2026-11-02", Text: "HISTORY TOO", Amount: -401, Category: "食費/外食"})
	var rows []tx
	for _, shop := range []string{"NOTHING", "SOURCE", "SOURCE TOO", "RULE", "HISTORY", "HISTORY TOO", "USER", "USER NONE", "OTHER"} {
		category := ""
		if strings.HasPrefix(shop, "SOURCE") {
			category = "食費"
		}
		rows = append(rows, tx{Day: "2026-12-10", Text: shop, Amount: -410, Category: category},
			tx{Day: "2026-12-11", Text: shop, Amount: -411}, tx{Day: "2026-12-12", Text: shop, Amount: -412})
	}
	w.load(rows...)
	// What the user has set before, and with it a learned category.
	w.mustKv("categorize", w.on("12-11", "SOURCE TOO"), "日用品")
	w.mustKv("categorize", w.on("12-11", "HISTORY TOO"), "日用品")
	w.mustKv("categorize", w.on("12-11", "RULE"), "日用品")
	w.mustKv("categorize", w.on("12-10", "USER"), "日用品")
	w.mustKv("categorize", w.on("12-10", "USER NONE"), "none")
	return w
}

// on is the number of the row of a day in 2026.
func (w *world) on(day, text string) string {
	w.t.Helper()
	txs, err := w.store.Transactions()
	if err != nil {
		w.t.Fatal(err)
	}
	for _, x := range txs {
		if x.Date.String() == "2026-"+day && x.Description == text {
			return itoa(x.ID)
		}
	}
	w.t.Fatalf("there is no row %s %s", day, text)
	return ""
}

// categorize sets a category on the page, and returns the page after it.
func (b *browser) categorize(id, category string) *page {
	b.t.Helper()
	p := b.open(december)
	return b.done(p.fill(p.form(p.root.with("data-row", id)[0], "category"), category))
}

// undoOf returns the undo that a page offers.
func (b *browser) undoOf(p *page) request {
	b.t.Helper()
	form := p.undo()
	if form == nil {
		b.t.Fatal("the change of a category cannot be taken back")
	}
	return p.fill(form)
}

// The row, what kv remembers of the shop, and the filled rows are as before.
func TestUndoCategory(t *testing.T) {
	for shop, by := range map[string]string{"NOTHING": "", "SOURCE": "source", "SOURCE TOO": "source", "RULE": "rule", "HISTORY": "history",
		"HISTORY TOO": "history", "USER": "user", "USER NONE": "user"} {
		t.Run(shop, func(t *testing.T) {
			w := shops(t)
			id := w.on("12-10", shop)
			if got := w.by(id); got != by {
				t.Fatalf("the test is wrong: the category comes from %q", got)
			}
			b := w.owner()
			before := w.state()
			for _, category := range []string{"その他", "食費", "未分類"} {
				if shop == "USER NONE" && category == "未分類" {
					continue // this changes nothing, so there is nothing to take back
				}
				p := b.categorize(id, category)
				if w.by(id) != "user" {
					t.Errorf("%s: nothing was changed", category)
				}
				p = b.done(b.undoOf(p))
				w.same("after "+category+" and undo", w.state(), before)
				if p.undo() != nil {
					t.Error("an undo can be taken back again")
				}
			}

			// A later import gets what it would have got without the change.
			later := tx{Day: "2026-12-20", Text: shop, Amount: -420}
			other := shops(t)
			for _, x := range []*world{w, other} {
				x.load(later)
			}
			if got, want := w.category(w.on("12-20", shop)), other.category(other.on("12-20", shop)); got != want {
				t.Errorf("a later row gets %q, want %q", got, want)
			}
		})
	}
}

func (w *world) category(id string) string {
	w.t.Helper()
	for _, x := range w.all() {
		if itoa(x.ID) == id {
			return x.Category
		}
	}
	w.t.Fatalf("there is no row %s", id)
	return ""
}

// An undo is refused, and changes nothing, when the user or an import changed something
// in between that it would lose.
func TestUndoIsRefused(t *testing.T) {
	const shop = "NOTHING"
	for name, between := range map[string]func(b *browser, id string, undo request){
		"another change on the page, of another shop": func(b *browser, _ string, _ request) {
			b.categorize(b.on("12-10", "OTHER"), "食費")
		},
		"another change on the page, of the same row": func(b *browser, id string, _ request) { b.categorize(id, "食費") },
		"kv categorize for the same row":              func(b *browser, id string, _ request) { b.mustKv("categorize", id, "食費") },
		"kv categorize for the same row, with the same category": func(b *browser, id string, _ request) {
			b.mustKv("categorize", id, "その他")
		},
		"kv categorize for another row of the shop": func(b *browser, _ string, _ request) {
			b.mustKv("categorize", b.on("12-12", shop), "食費")
		},
		"kv categorize to another category and back": func(b *browser, id string, _ request) {
			b.mustKv("categorize", id, "食費")
			b.mustKv("categorize", id, "その他")
		},
		"kv categorize for another shop":       func(b *browser, _ string, _ request) { b.mustKv("categorize", b.on("12-10", "OTHER"), "食費") },
		"an import with a new row of the shop": func(b *browser, _ string, _ request) { b.load(tx{Day: "2026-12-20", Text: shop, Amount: -420}) },
		"the same undo":                        func(b *browser, _ string, undo request) { b.done(undo) },
		"a new start of kv serve":              func(b *browser, _ string, _ request) { b.site = b.visitor().site },
	} {
		t.Run(name, func(t *testing.T) {
			w := shops(t)
			b := w.owner()
			id := w.on("12-10", shop)
			undo := b.undoOf(b.categorize(id, "その他"))
			between(b, id, undo)
			b.refused(name, undo)
			b.refused(name+", again", undo)
		})
	}

	// A number that kv never gave.
	w := shops(t)
	b := w.owner()
	undo := b.undoOf(b.categorize(w.on("12-10", shop), "その他"))
	for field := range undo.fields {
		for _, wrong := range []string{"", "0", undo.fields.Get(field) + "0"} {
			r := request{undo.target, map[string][]string{}}
			for k, v := range undo.fields {
				r.fields[k] = v
			}
			if r.fields.Set(field, wrong); wrong != undo.fields.Get(field) && len(undo.fields.Get(field)) >= 16 {
				b.refused("the number "+wrong, r)
			}
		}
	}
	b.done(undo) // and the right one still works
}

// What has nothing to do with the categories of the shop does not end the undo, and stays.
func TestUndoStillWorks(t *testing.T) {
	const shop = "NOTHING"
	file := []tx{{Day: "2026-12-15", Text: "MARKET", Amount: -401}, {Day: "2026-12-10", Text: "MARKET", Amount: -402}}
	for name, between := range map[string]func(b *browser, id string){
		"nothing":                   func(*browser, string) {},
		"an import for other shops": func(b *browser, _ string) { b.load(file...) },
		"the same file again": func(b *browser, _ string) {
			b.write("test-same.csv", b.read("test-first.csv"))
			b.mustKv("import", "--again", filepath.Join(b.dir, "test-same.csv"))
		},
		"a check and a row left out of totals": func(b *browser, id string) {
			for _, what := range []string{"checked", "totals"} {
				p := b.open(december)
				b.done(p.fill(p.form(p.root.with("data-row", id)[0], what)))
			}
		},
		"a look at other pages": func(b *browser, _ string) { b.toCheck(); b.choose("text", "a") },
	} {
		t.Run(name, func(t *testing.T) {
			w := shops(t)
			w.write("test-first.csv", `[{"Day": "2026-12-16", "Text": "NOTHING", "Amount": -416}]`)
			w.loadFile(filepath.Join(w.dir, "test-first.csv"))
			b := w.owner()
			id := w.on("12-10", shop)
			columns := []string{"transactions.category", "transactions.category_by", "learned_categories"}
			categories := w.categories()
			undo := b.undoOf(b.categorize(id, "その他"))
			between(b, id)
			rest := w.state(columns...)
			b.done(undo)
			for id, want := range categories {
				if got := w.categories()[id]; got != want {
					t.Errorf("row %s: %q, want %q", id, got, want)
				}
			}
			w.same("what happened in between", w.state(columns...), rest)
		})
	}
}

func (w *world) categories() map[string]string {
	w.t.Helper()
	all := map[string]string{}
	for _, x := range w.all() {
		id := itoa(x.ID)
		all[id] = x.Category + " " + w.by(id)
	}
	return all
}
