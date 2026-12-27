package store

import (
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/config"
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
