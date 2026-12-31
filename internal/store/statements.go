package store

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// statementMonth is the payment month of a card file, or NULL.
func statementMonth(f ImportFile) sql.NullString {
	if s := f.Result.Statement; s != nil {
		return sql.NullString{String: s.Month.String(), Valid: true}
	}
	return sql.NullString{}
}

// takeFinalList stores what is in a final card file, so that NotInFinal can compare. A
// payment month has one final list. A file with another one is refused, unless it is the
// file that the list was made from, read again.
func takeFinalList(tx *sql.Tx, f ImportFile, rows []row) error {
	if f.Result.Statement == nil || !f.Result.Statement.Final {
		return nil
	}
	month := f.Result.Statement.Month.String()
	list := map[string]int{}
	for _, r := range rows {
		list[r.identity]++
	}
	var madeFrom string
	err := tx.QueryRow("SELECT file_sha256 FROM final_statements WHERE plugin_id = ? AND statement_month = ?",
		f.PluginID, month).Scan(&madeFrom)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.Exec("INSERT INTO final_statements (plugin_id, statement_month, file_sha256) VALUES (?, ?, ?)",
			f.PluginID, month, f.SHA256); err != nil {
			return fmt.Errorf("database: %w", err)
		}
	case err != nil:
		return fmt.Errorf("database: %w", err)
	default:
		stored := map[string]int{}
		dbRows, err := tx.Query("SELECT identity_key, n FROM final_rows WHERE plugin_id = ? AND statement_month = ?", f.PluginID, month)
		if _, err := collect(dbRows, err, func(rows *sql.Rows) (key string, err error) {
			var n int
			err = rows.Scan(&key, &n)
			stored[key] = n
			return key, err
		}); err != nil {
			return err
		}
		if maps.Equal(stored, list) {
			return nil
		}
		if madeFrom != f.SHA256 { // the same file comes here only with --again
			return refuse("kv already has a final file for %s, and its rows are not the same", month)
		}
		if _, err := tx.Exec("DELETE FROM final_rows WHERE plugin_id = ? AND statement_month = ?", f.PluginID, month); err != nil {
			return fmt.Errorf("database: %w", err)
		}
	}
	for key, n := range list {
		if _, err := tx.Exec("INSERT INTO final_rows (plugin_id, statement_month, identity_key, n) VALUES (?, ?, ?, ?)",
			f.PluginID, month, key, n); err != nil {
			return fmt.Errorf("database: %w", err)
		}
	}
	return nil
}

// NotInFinal returns the stored card rows that the final file of their payment month
// does not have (design §6.4), by month and date. Such a row was cancelled, it moved
// to another month, or it changed. Of equal rows, it returns the ones stored last. What
// the user decided is not in it: rows left out of totals, and rows added by hand.
func (s *Store) NotInFinal() ([]Transaction, error) { return notInFinal(s.db) }

func notInFinal(db querier) ([]Transaction, error) {
	txs, err := transactions(db, `WHERE id IN (SELECT id FROM (
			SELECT t.id, coalesce(f.n, 0) AS n, row_number() OVER (
				PARTITION BY t.plugin_id, t.statement_month, t.identity_key ORDER BY t.id) AS nth
			FROM transactions t
			JOIN final_statements s ON s.plugin_id = t.plugin_id AND s.statement_month = t.statement_month
			LEFT JOIN final_rows f ON f.plugin_id = t.plugin_id AND f.statement_month = t.statement_month
				AND f.identity_key = t.identity_key
			WHERE t.include_in_totals = 1 AND t.is_transfer = 0 AND NOT EXISTS (
				SELECT 1 FROM matched_rows m -- the user added it
				WHERE m.batch_id = t.import_batch_id AND m.line = t.source_line))
		WHERE nth > n)`)
	slices.SortStableFunc(txs, func(a, b Transaction) int {
		return cmp.Or(cmp.Compare(a.StatementMonth, b.StatementMonth), cmp.Compare(a.Date.String(), b.Date.String()))
	})
	return txs, err
}
