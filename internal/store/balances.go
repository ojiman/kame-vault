package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/ojiman/kame-vault/pluginkit"
)

// Balance is the stored balance of an account at the end of a day (design §6.6).
type Balance struct {
	Account string
	Date    pluginkit.Date
	Amount  pluginkit.Money
}

// BalanceCheck says for one account if the stored rows fit the balances (design §6.6).
type BalanceCheck struct {
	Account string
	// Checked are the rows after the day After, up to and with the day To. Without two
	// balances that can be used, nothing is checked and both are the zero value.
	After, To pluginkit.Date
	Gaps      []BalanceGap // where the rows do not fit, in the order of the days
}

// BalanceGap is two balances that the rows between them do not fit.
type BalanceGap struct {
	After, To  pluginkit.Date
	Difference pluginkit.Money // the change of the balance, minus the sum of the rows
}

// storeBalances keeps one balance for each account and day: the one of the file with the
// most rows on that day. It returns the lines of those that say something else than another
// file with as many rows.
func storeBalances(tx *sql.Tx, batch int64, balances []balance) (different []int, err error) {
	for _, b := range balances {
		var stored pluginkit.Money
		var rows int
		err := tx.QueryRow("SELECT amount, currency, day_rows FROM balance_snapshots WHERE account_id = ? AND date = ?",
			b.account, b.Date.String()).Scan(&stored.Minor, &stored.Currency, &rows)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("database: %w", err)
		}
		switch {
		case b.Rows > rows: // also if there is none yet
			_, err = tx.Exec(`INSERT OR REPLACE INTO balance_snapshots
				(account_id, date, amount, currency, day_rows, import_batch_id, source_line) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				b.account, b.Date.String(), b.Amount.Minor, b.Amount.Currency, b.Rows, batch, b.Line)
		case b.Rows == rows && b.Amount != stored:
			different = append(different, b.Line)
			_, err = tx.Exec("UPDATE balance_snapshots SET disputed = 1 WHERE account_id = ? AND date = ?", b.account, b.Date.String())
		}
		if err != nil {
			return nil, fmt.Errorf("database: %w", err)
		}
	}
	return different, nil
}

// Balances returns the stored balances by account and day.
func (s *Store) Balances() ([]Balance, error) {
	rows, err := s.db.Query("SELECT account_id, date, amount, currency FROM balance_snapshots ORDER BY account_id, date")
	return collect(rows, err, func(rows *sql.Rows) (b Balance, err error) {
		var date string
		if err := rows.Scan(&b.Account, &date, &b.Amount.Minor, &b.Amount.Currency); err != nil {
			return b, err
		}
		b.Date, err = parseDate(date)
		return b, err
	})
}

// CheckBalances checks every account that has a balance, in the order of their IDs.
func (s *Store) CheckBalances() ([]BalanceCheck, error) {
	var checks []BalanceCheck
	err := s.read(func(tx *sql.Tx) error {
		c, err := confirmedCutover(tx, s.migration)
		if err != nil {
			return err
		}
		cutover := "9999-12-31" // without one, an ME account has only rows from ME
		if c != nil {
			cutover = c.Date.String()
		}
		type usable struct {
			Balance
			ok bool
		}
		// A balance is of use if its day has as many rows as the file had, and if no other
		// file says something else.
		dbRows, err := tx.Query(`SELECT account_id, date, amount, currency, NOT disputed
				AND day_rows = (SELECT count(*) FROM transactions t WHERE t.account_id = b.account_id AND t.date = b.date)
				AND (date >= ? OR NOT EXISTS (SELECT 1 FROM account_refs r WHERE r.plugin_id = ? AND r.account_id = b.account_id))
			FROM balance_snapshots b ORDER BY account_id, date`, cutover, migrationPlugin)
		balances, err := collect(dbRows, err, func(rows *sql.Rows) (u usable, err error) {
			var date string
			if err := rows.Scan(&u.Account, &date, &u.Amount.Minor, &u.Amount.Currency, &u.ok); err != nil {
				return u, err
			}
			u.Date, err = parseDate(date)
			return u, err
		})
		if err != nil {
			return err
		}
		var last *Balance // the one before, of the same account
		for _, b := range balances {
			if len(checks) == 0 || checks[len(checks)-1].Account != b.Account {
				checks = append(checks, BalanceCheck{Account: b.Account})
				last = nil
			}
			if !b.ok {
				continue
			}
			if last != nil {
				check := &checks[len(checks)-1]
				if check.After == (pluginkit.Date{}) {
					check.After = last.Date
				}
				check.To = b.Date
				difference, err := rowsMissing(tx, *last, b.Balance)
				if err != nil {
					return err
				}
				if difference != 0 {
					check.Gaps = append(check.Gaps, BalanceGap{last.Date, b.Date, pluginkit.Money{Minor: difference, Currency: b.Amount.Currency}})
				}
			}
			last = &b.Balance
		}
		return nil
	})
	return checks, err
}

// rowsMissing compares two balances with the rows between them. It is 0 if they fit, with
// or without the rows that the user left out of totals: such a row can be one that is there
// twice, or a real one.
func rowsMissing(tx *sql.Tx, a, b Balance) (int64, error) {
	var all, counted int64
	if err := tx.QueryRow(`SELECT coalesce(sum(amount), 0), coalesce(sum(amount) FILTER (WHERE include_in_totals = 1 OR source_in_totals = 0), 0)
		FROM transactions WHERE account_id = ? AND currency = ? AND date > ? AND date <= ?`,
		b.Account, b.Amount.Currency, a.Date.String(), b.Date.String()).Scan(&all, &counted); err != nil {
		return 0, fmt.Errorf("database: %w", err)
	}
	change := b.Amount.Minor - a.Amount.Minor
	if change == counted {
		return 0, nil
	}
	return change - all, nil
}
