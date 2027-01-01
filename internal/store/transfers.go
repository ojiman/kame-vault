package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
)

// Why a transfer cannot be marked or was not.
var (
	ErrNoBankRow = errors.New("only a row of a bank file can be marked, and only if the file does not say if it is a transfer")
	ErrOtherRows = errors.New("there are other rows now than those that were shown; nothing was changed")
)

// ofBank is true for rows that can be marked as a transfer (design §6.8).
const ofBank = `source_is_transfer IS NULL AND import_batch_id IN (SELECT batch_id FROM bank_batches)`

// byRule is true for rows that have the mark from what kv remembers.
const byRule = `id IN (SELECT transaction_id FROM transfer_marks WHERE set_by = 'rule')`

// TransferRows returns the rows that MarkTransfer would change.
func (s *Store) TransferRows(row int64, transfer, only bool) (change []Transaction, err error) {
	err = s.read(func(tx *sql.Tx) error {
		_, change, err = transferRows(tx, row, transfer, only)
		return err
	})
	return change, err
}

func transferRows(tx *sql.Tx, id int64, transfer, only bool) (named Transaction, change []Transaction, err error) {
	if named, err = oneRow(tx, id); err != nil {
		return named, nil, err
	}
	txs, err := transactions(tx, "WHERE id = ? AND "+ofBank, id)
	if err != nil {
		return named, nil, err
	}
	if len(txs) == 0 {
		return named, nil, ErrNoBankRow
	}
	name := normalize(named.Description)
	if !only && name != "" { // rows without a description have nothing in common
		if txs, err = transactions(tx, `WHERE account_id = ? AND shop = ? AND (id = ? OR id NOT IN
				(SELECT transaction_id FROM transfer_marks WHERE set_by = 'user')) AND `+ofBank, named.Account, name, id); err != nil {
			return named, nil, err
		}
	}
	return named, slices.DeleteFunc(txs, func(t Transaction) bool { return t.IsTransfer == transfer }), nil
}

// MarkTransfer is the user's decision that a row and all others like it are transfers, or
// are not (design §6.8). With only, it is about this row alone. The user has seen the rows
// that change; if there are others now, nothing changes.
func (s *Store) MarkTransfer(row int64, transfer, only bool, shown []Transaction) error {
	return s.inTxWithSettings(func(tx *sql.Tx) error {
		named, change, err := transferRows(tx, row, transfer, only)
		if err != nil {
			return err
		}
		if !slices.EqualFunc(change, shown, func(a, b Transaction) bool { return a.ID == b.ID }) {
			return ErrOtherRows
		}
		name := normalize(named.Description)
		by := "rule"
		switch {
		case only || name == "":
			by = "user"
		case transfer:
			_, err = tx.Exec("INSERT INTO learned_transfers (account_id, shop) VALUES (?, ?) ON CONFLICT DO NOTHING", named.Account, name)
		default:
			by = ""
			_, err = tx.Exec("DELETE FROM learned_transfers WHERE account_id = ? AND shop = ?", named.Account, name)
		}
		if err != nil {
			return fmt.Errorf("database: %w", err)
		}
		for _, t := range append(change, named) {
			if err := setTransfer(tx, t.ID, transfer, by); err != nil {
				return err
			}
		}
		// The page cannot take back an older change of a category any more (design §10.2).
		if _, err := tx.Exec("UPDATE settings SET category_changes = category_changes + 1"); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		_, err = updateCategories(tx, s.categories, "id = ?", row)
		return err
	})
}

// setTransfer sets the mark of a row, and who decided it: "rule", "user", or nobody.
func setTransfer(tx *sql.Tx, id int64, transfer bool, by string) error {
	_, err := tx.Exec("UPDATE transactions SET is_transfer = ? WHERE id = ?", transfer, id)
	if err == nil && by == "" {
		_, err = tx.Exec("DELETE FROM transfer_marks WHERE transaction_id = ?", id)
	} else if err == nil {
		_, err = tx.Exec("INSERT OR REPLACE INTO transfer_marks (transaction_id, set_by) VALUES (?, ?)", id, by)
	}
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}

// markLearned gives a new row the mark if kv remembers rows like it as transfers.
func markLearned(tx *sql.Tx, batch int64, line int) error {
	txs, err := transactions(tx, "WHERE import_batch_id = ? AND source_line = ? AND "+ofBank+
		" AND (account_id, shop) IN (SELECT account_id, shop FROM learned_transfers)", batch, line)
	for _, t := range txs {
		err = setTransfer(tx, t.ID, true, "rule")
	}
	return err
}

// LearnedTransfer is what kv remembers about transfers: rows like this one.
type LearnedTransfer struct {
	Newest Transaction // with or without the mark
	Rows   int         // how many of them have the mark
}

// Transfers returns what kv remembers, by account and description. It is there as long as
// later rows get the mark, also if no row has it now.
func (s *Store) Transfers() ([]LearnedTransfer, error) {
	txs, err := transactions(s.db, "WHERE (account_id, shop) IN (SELECT account_id, shop FROM learned_transfers) AND "+ofBank)
	if err != nil {
		return nil, err
	}
	var out []LearnedTransfer
	index := map[shop]int{}
	for _, t := range txs {
		k := shop{t.Account, normalize(t.Description)}
		i, ok := index[k]
		if !ok {
			i = len(out)
			index[k] = i
			out = append(out, LearnedTransfer{Newest: t})
		}
		if out[i].Newest.Date.Before(t.Date) {
			out[i].Newest = t
		}
		if t.IsTransfer {
			out[i].Rows++
		}
	}
	return out, nil
}

// markedRows returns the rows that got the mark from what kv remembers when they came in:
// all of a batch, or the one of a line.
func markedRows(tx querier, batch int64, line int) ([]Transaction, error) {
	return transactions(tx, "WHERE "+byRule+" AND import_batch_id = ? AND (? = 0 OR source_line = ?)", batch, line, line)
}

// MarkedRow returns the row that kv matched add stored, if it got the mark.
func (s *Store) MarkedRow(batch int64, line int) ([]Transaction, error) {
	return markedRows(s.db, batch, line)
}
