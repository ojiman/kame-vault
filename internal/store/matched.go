package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ojiman/kame-vault/pluginkit"
)

// MatchedRow is a row that was not added, because an equal row is stored.
type MatchedRow struct {
	Batch       int64
	Line        int
	File        string
	Account     string
	Date        pluginkit.Date
	Amount      pluginkit.Money
	Description string
	Stored      int  // how many equal rows are stored now
	Added       bool // the user added it anyway
}

// Matched returns the rows that were not added.
func (s *Store) Matched() ([]MatchedRow, error) {
	rows, err := s.db.Query(`SELECT m.batch_id, m.line, b.file_name, m.account_id, m.date, m.amount, m.currency,
			m.description, m.added_at IS NOT NULL,
			(SELECT count(*) FROM transactions t WHERE t.identity_key = m.identity_key AND t.external_id IS NULL
				AND t.statement_month IS b.statement_month)
		FROM matched_rows m JOIN import_batches b ON b.id = m.batch_id ORDER BY m.batch_id, m.line`)
	return collect(rows, err, func(rows *sql.Rows) (m MatchedRow, err error) {
		var date string
		err = rows.Scan(&m.Batch, &m.Line, &m.File, &m.Account, &date, &m.Amount.Minor, &m.Amount.Currency,
			&m.Description, &m.Added, &m.Stored)
		if err != nil {
			return m, err
		}
		m.Date, err = parseDate(date)
		return m, err
	})
}

// AddMatched stores a matched row as a separate purchase. It works once per row.
func (s *Store) AddMatched(batch int64, line int) error {
	return s.inTxWithSettings(func(tx *sql.Tx) error {
		r := row{}
		r.Line = line
		var date, plugin string
		var sourcePeriod sql.NullString
		var added bool
		err := tx.QueryRow(`SELECT m.account_id, m.date, m.amount, m.currency, m.description, m.memo,
				m.source_category, m.source_is_transfer, m.source_in_totals, m.source_period, m.identity_key,
				m.added_at IS NOT NULL, b.plugin_id
			FROM matched_rows m JOIN import_batches b ON b.id = m.batch_id
			WHERE m.batch_id = ? AND m.line = ?`, batch, line).
			Scan(&r.account, &date, &r.Amount.Minor, &r.Amount.Currency, &r.Description, &r.Memo,
				&r.Hints.Category, &r.Hints.IsTransfer, &r.Hints.IncludeInTotals, &sourcePeriod, &r.identity,
				&added, &plugin)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("there is no matched row %d:%d", batch, line)
		case err != nil:
			return fmt.Errorf("database: %w", err)
		case added:
			return fmt.Errorf("the row %d:%d was already added", batch, line)
		}
		if r.Date, err = parseDate(date); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		if _, err := s.insertTransaction(tx, plugin, batch, sourcePeriod, r); err != nil {
			return err
		}
		if _, err := updateCategories(tx, s.categories, "import_batch_id = ? AND source_line = ?", batch, line); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE matched_rows SET added_at = ? WHERE batch_id = ? AND line = ?",
			timeText(time.Now()), batch, line); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		return checkMigration(tx, s.migration)
	})
}
