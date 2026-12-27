package store

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/pluginkit"
)

func withTree(t *testing.T, names ...string) *config.Config {
	cfg := testConfig(t, refA)
	cfg.Categories.Tree = names
	return cfg
}

// The database takes no category without a source, and no source without a category
// except for the user's choice of none.
func TestCategoryConstraint(t *testing.T) {
	s := open(t, t.TempDir(), withTree(t, "Food"))
	if _, err := load(s, "1", buy(1, "SHOP")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		category, by any
		ok           bool
	}{
		{nil, nil, true}, {nil, "user", true}, {"Food", "user", true}, {"Food", "source", true}, {"Food", "rule", true}, {"Food", "history", true},
		{"Food", nil, false}, {nil, "source", false}, {nil, "rule", false}, {nil, "history", false}, {"Food", "someone", false}, {nil, "someone", false},
	} {
		if _, err := s.db.Exec("UPDATE transactions SET category = ?, category_by = ?", c.category, c.by); (err == nil) != c.ok {
			t.Errorf("%v by %v: %v", c.category, c.by, err)
		}
	}
}

// Another kv has taken over a new tree while this one was running. Its old tree must
// not bring back a category that is gone.
func TestCategorizeWithOldSettings(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, withTree(t, "Food", "Old"))
	if _, err := load(s, "1", buy(1, "SHOP")); err != nil {
		t.Fatal(err)
	}
	other := withTree(t, "Food")
	other.Fingerprint = "new"
	open(t, dir, other)
	if _, err := s.Categorize(1, "Old"); err == nil || !strings.Contains(err.Error(), "was changed") {
		t.Errorf("not refused: %v", err)
	}
	if n := count(t, s, "learned_categories"); n != 0 {
		t.Errorf("%d learned categories", n)
	}
}

// A wrong name is answered with the names that there are.
func TestUnknownCategoryListsTheTree(t *testing.T) {
	s := open(t, t.TempDir(), withTree(t, "Food", "Food/Out"))
	if _, err := s.Categorize(1, "Out"); err == nil || !strings.Contains(err.Error(), "\nFood\nFood/Out") {
		t.Errorf("%v", err)
	}
}

// The third limit of design §6.8: a row that lost its ME history keeps the choice of
// the user, also when the history is back. In the other order it never loses it.
// Without a choice the order does not matter.
func TestHistoryThatComesBack(t *testing.T) {
	me := func(day int, category, id string) pluginkit.Transaction {
		r := buy(1, "SHOP")
		r.Date.Month, r.Date.Day, r.ExternalID, r.Hints.Category = 10, day, id, category
		return r
	}
	for _, c := range []struct {
		choose, lost bool // the user chose Party; the ME file that ends the history is first
		want         string
	}{{true, true, "Party rule"}, {true, false, "Food history"}, {false, true, "Food history"}, {false, false, "Food history"}} {
		cfg := withTree(t, "Food", "Party")
		cfg.AccountRefs = append(cfg.AccountRefs, config.AccountRef{Plugin: migrationPlugin, Ref: "A", Account: "a"})
		cfg.Categories.Sources = map[string]map[string]string{migrationPlugin: {"f": "Food", "p": "Party"}}
		s := open(t, t.TempDir(), cfg)
		// The rules of the cutover are not part of this test, so the rows go in directly.
		add := func(n int, plugin string, r pluginkit.Transaction) {
			t.Helper()
			if err := s.inTx(func(tx *sql.Tx) error {
				f := ImportFile{PluginID: plugin, Name: "x", SHA256: fmt.Sprint(n), Result: &pluginkit.Result{}}
				batch, err := insertBatch(tx, f, sql.NullString{}, ImportResult{})
				if err != nil {
					return err
				}
				if _, err := s.insertTransaction(tx, plugin, batch, sql.NullString{}, row{Transaction: r, account: "a"}); err != nil {
					return err
				}
				_, err = updateCategories(tx, s.categories, "import_batch_id = ?", batch)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		add(1, migrationPlugin, me(1, "f", "1"))
		add(2, "test", buy(1, "SHOP")) // the row this is about: Food by history
		add(3, "test", buy(1, "SHOP"))
		if c.choose {
			if _, err := s.Categorize(3, "Party"); err != nil {
				t.Fatal(err)
			}
		}
		other := func() { add(4, migrationPlugin, me(2, "p", "2")) } // alone with the first row, they differ
		if c.lost {
			other()
		}
		for i := range 3 {
			add(5+i, migrationPlugin, me(3+i, "f", fmt.Sprint(3+i))) // the last three agree
		}
		if !c.lost {
			other()
		}
		txs, err := s.Transactions()
		if err != nil {
			t.Fatal(err)
		}
		if got := txs[1].Category + " " + txs[1].CategoryBy; got != c.want {
			t.Errorf("choice %t, history lost %t: %q, want %q", c.choose, c.lost, got, c.want)
		}
	}
}
