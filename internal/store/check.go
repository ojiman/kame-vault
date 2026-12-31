package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/ojiman/kame-vault/pluginkit"
)

// Reasons says why spending is to check (design §6.9). The zero value is no reason.
type Reasons struct {
	Large, NewMerchant bool
	Repeated           int // how many equal rows there are, if it is more than one
}

// Any says if there is a reason at all.
func (r Reasons) Any() bool { return r.Large || r.NewMerchant || r.Repeated > 1 }

func isSpending(t Transaction) bool { return t.Amount.Minor < 0 && !t.IsTransfer }

// checkFrom is the first day of the check.
func (s *Store) checkFrom(tx *sql.Tx) (pluginkit.Date, error) {
	if s.check.From != nil {
		return *s.check.From, nil
	}
	c, err := confirmedCutover(tx, s.migration)
	if err != nil {
		return pluginkit.Date{}, err
	}
	if c != nil {
		return c.Date, nil
	}
	if s.migration.Cutover == nil {
		return pluginkit.Date{Year: 9999, Month: 12, Day: 31}, nil // kv serve does not start without a day
	}
	return s.migration.CutoverDate()
}

// reasons works out which rows have a reason to be checked, by their IDs. It returns these
// rows too.
func (s *Store) reasons(tx *sql.Tx) (map[int64]Reasons, []Transaction, error) {
	from, err := s.checkFrom(tx)
	if err != nil {
		return nil, nil, err
	}
	// All rows of the shops that have a row since then. That is enough for every rule.
	txs, err := transactions(tx, "WHERE shop IN (SELECT shop FROM transactions WHERE date >= ?)", from.String())
	if err != nil {
		return nil, nil, err
	}

	type month struct {
		shop   shop
		period pluginkit.Period
	}
	firstDay := map[string]pluginkit.Date{} // of the spending that counts, by shop name in any account
	payments := map[month][]Transaction{}   // the spending that counts
	equal := map[string]int{}               // rows by everything that identifies them
	key := func(t Transaction) string {     // the parts of identity_key (design §6.4)
		return fmt.Sprint(t.Account, "\x00", t.Date, t.Amount.Currency, t.Amount.Minor, "\x00", normalize(t.Description))
	}
	for _, t := range txs {
		equal[key(t)]++
		if !isSpending(t) || !t.IncludeInTotals {
			continue
		}
		name := normalize(t.Description)
		if first, ok := firstDay[name]; !ok || t.Date.Before(first) {
			firstDay[name] = t.Date
		}
		m := month{shop{t.Account, name}, t.Period}
		payments[m] = append(payments[m], t)
	}
	// monthly says if a large row is an expected payment, for example rent.
	monthly := func(t Transaction, name string) bool {
		last := t.Period.Prev()
		in := func(p pluginkit.Period) []Transaction { return payments[month{shop{t.Account, name}, p}] }
		if name == "" || t.AmountJPY == nil || len(in(last.Prev())) == 0 {
			return false
		}
		for _, p := range in(last) {
			if p.AmountJPY == nil {
				continue
			}
			difference, tenth := *t.AmountJPY-*p.AmountJPY, -*p.AmountJPY/10
			if -tenth <= difference && difference <= tenth {
				return true
			}
		}
		return false
	}

	found := map[int64]Reasons{}
	var rows []Transaction
	for _, t := range txs {
		if !isSpending(t) || t.Date.Before(from) {
			continue
		}
		name := normalize(t.Description)
		first, seen := firstDay[name]
		r := Reasons{
			Large:       (t.AmountJPY == nil || *t.AmountJPY <= -s.check.LargeAmount) && !monthly(t, name),
			NewMerchant: name == "" || !seen || !first.Before(t.Date),
		}
		if n := equal[key(t)]; n > 1 {
			r.Repeated = n
		}
		if r.Any() {
			found[t.ID] = r
			rows = append(rows, t)
		}
	}
	return found, rows, nil
}

func checkedRows(tx *sql.Tx) (map[int64]bool, error) {
	rows, err := tx.Query("SELECT transaction_id FROM checked_rows")
	ids, err := collect(rows, err, func(rows *sql.Rows) (id int64, err error) { return id, rows.Scan(&id) })
	all := map[int64]bool{}
	for _, id := range ids {
		all[id] = true
	}
	return all, err
}

// SetChecked is the user's decision that a row is fine, or not yet.
func (s *Store) SetChecked(id int64, checked bool) error {
	return s.inTxWithSettings(func(tx *sql.Tx) error {
		if _, err := oneRow(tx, id); err != nil {
			return err
		}
		var err error
		if checked {
			_, err = tx.Exec("INSERT INTO checked_rows (transaction_id, checked_at) VALUES (?, ?) ON CONFLICT DO NOTHING",
				id, time.Now().UTC().Format(sessionTime))
		} else {
			_, err = tx.Exec("DELETE FROM checked_rows WHERE transaction_id = ?", id)
		}
		if err != nil {
			return fmt.Errorf("database: %w", err)
		}
		return nil
	})
}

func oneRow(tx *sql.Tx, id int64) (Transaction, error) {
	txs, err := transactions(tx, "WHERE id = ?", id)
	if err != nil {
		return Transaction{}, err
	}
	if len(txs) == 0 {
		return Transaction{}, ErrNoRow
	}
	return txs[0], nil
}
