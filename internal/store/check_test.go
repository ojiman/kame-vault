package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// The page is shown also while another kv is in the middle of an import, and does not see
// a half of it.
func TestListWhileAnotherWrites(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, testConfig(t, refA))
	if _, err := load(s, "a", buy(1, "EXAMPLE STORE")); err != nil {
		t.Fatal(err)
	}
	other, err := sql.Open("sqlite", "file:"+filepath.Join(dir, FileName)+"?_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	tx, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE transactions SET description = 'HALF', include_in_totals = 0"); err != nil {
		t.Fatal(err)
	}
	periods, err := s.Periods()
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.List(Filter{Period: periods[0]})
	if err != nil || len(l.Rows) != 1 || l.Rows[0].Description != "EXAMPLE STORE" || l.Out == 0 {
		t.Errorf("%+v, %v", l, err)
	}
}

// The three changes of a row that does not exist, or that is a transfer.
func TestChangesThatAreRefused(t *testing.T) {
	s := open(t, t.TempDir(), testConfig(t, refA))
	moved := buy(1, "EXAMPLE STORE")
	yes := true
	moved.Hints.IsTransfer = &yes
	if _, err := load(s, "a", moved); err != nil {
		t.Fatal(err)
	}
	all, err := s.Transactions()
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	if err := s.SetIncludeInTotals(all[0].ID, false); err != ErrTransfer {
		t.Errorf("a transfer: %v", err)
	}
	_, category := s.ChangeCategory(99, "")
	for name, err := range map[string]error{"checked": s.SetChecked(99, true), "not checked": s.SetChecked(99, false),
		"totals": s.SetIncludeInTotals(99, false), "category": category} {
		if err != ErrNoRow {
			t.Errorf("%s: %v", name, err)
		}
	}
}
