package store

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
)

// CategoryChange is one change of a category by the user: what is needed to take it back
// (design §10.2).
type CategoryChange struct {
	Filled int // how many other rows of the shop got the category

	number        int64 // of this change; the database counts them
	row           int64
	shop          shop
	before, after shopCategories
}

// shopCategories is everything that kv knows about the categories of a shop.
type shopCategories struct {
	learned string
	rows    map[int64]origin
}

type origin struct{ category, by string }

func readShop(tx *sql.Tx, k shop, row int64) (shopCategories, error) {
	c := shopCategories{rows: map[int64]origin{}}
	err := tx.QueryRow("SELECT category FROM learned_categories WHERE account_id = ? AND shop = ?", k.account, k.name).Scan(&c.learned)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return c, fmt.Errorf("database: %w", err)
	}
	// Rows without a description have nothing in common.
	rows, err := tx.Query(`SELECT id, coalesce(category, ''), coalesce(category_by, '') FROM transactions
		WHERE id = ?1 OR ?3 <> '' AND account_id = ?2 AND shop = ?3`, row, k.account, k.name)
	_, err = collect(rows, err, func(rows *sql.Rows) (id int64, err error) {
		var o origin
		err = rows.Scan(&id, &o.category, &o.by)
		c.rows[id] = o
		return id, err
	})
	return c, err
}

// UndoCategory takes a change back. It is refused if the user set another category since,
// or if the shop is not as the change left it.
func (s *Store) UndoCategory(c CategoryChange) error {
	return s.inTxWithSettings(func(tx *sql.Tx) error {
		var number int64
		if err := tx.QueryRow("SELECT category_changes FROM settings").Scan(&number); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		now, err := readShop(tx, c.shop, c.row)
		if err != nil {
			return err
		}
		if number != c.number || now.learned != c.after.learned || !maps.Equal(now.rows, c.after.rows) {
			return ErrTooLate
		}
		for id, old := range c.before.rows {
			if old == now.rows[id] {
				continue
			}
			if _, err := tx.Exec("UPDATE transactions SET category = nullif(?, ''), category_by = nullif(?, '') WHERE id = ?",
				old.category, old.by, id); err != nil {
				return fmt.Errorf("database: %w", err)
			}
		}
		return learn(tx, c.shop, c.before.learned)
	})
}

// learn makes kv remember a category for a shop, or forget it if it is empty.
func learn(tx *sql.Tx, k shop, category string) error {
	var err error
	switch {
	case k.name == "":
	case category == "":
		_, err = tx.Exec("DELETE FROM learned_categories WHERE account_id = ? AND shop = ?", k.account, k.name)
	default:
		_, err = tx.Exec(`INSERT INTO learned_categories (account_id, shop, category) VALUES (?, ?, ?)
			ON CONFLICT DO UPDATE SET category = excluded.category`, k.account, k.name, category)
	}
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}
