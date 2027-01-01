package store

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ojiman/kame-vault/internal/config"
)

// Review is what still needs a decision about categories.
type Review struct {
	Groups   []ReviewGroup // the newest first
	Unmapped []string      // categories from files that the mapping does not have, sorted
}

// ReviewGroup is all rows of one shop that have no category and count in totals.
type ReviewGroup struct {
	Newest Transaction
	Rows   int
}

// shop is the rows of one account with the same normalized description.
type shop struct{ account, name string }

// Review returns the rows without a category that count in totals, by shop.
func (s *Store) Review() (Review, error) {
	txs, err := transactions(s.db, "WHERE category IS NULL AND is_transfer = 0 AND include_in_totals = 1")
	if err != nil {
		return Review{}, err
	}
	slices.SortFunc(txs, func(a, b Transaction) int {
		return cmp.Or(cmp.Compare(b.Date.String(), a.Date.String()), cmp.Compare(b.ID, a.ID))
	})
	var r Review
	index := map[shop]int{}
	for _, t := range txs {
		k := shop{t.Account, normalize(t.Description)}
		i, ok := index[k]
		if !ok {
			i = len(r.Groups)
			index[k] = i
			r.Groups = append(r.Groups, ReviewGroup{Newest: t})
		}
		r.Groups[i].Rows++
		if _, mapped := s.categories.Sources[t.PluginID][t.SourceCategory]; !mapped && t.SourceCategory != "" {
			r.Unmapped = append(r.Unmapped, t.SourceCategory)
		}
	}
	slices.Sort(r.Unmapped)
	r.Unmapped = slices.Compact(r.Unmapped)
	return r, nil
}

// Categorize sets the category of a row, or no category if it is empty. kv remembers
// it for the same shop, and fills the rows of that shop that have none. It returns
// how many it filled.
func (s *Store) Categorize(row int64, category string) (filled int, err error) {
	c, err := s.ChangeCategory(row, category)
	return c.Filled, err
}

// ChangeCategory is Categorize, and returns what is needed to take it back.
func (s *Store) ChangeCategory(row int64, category string) (CategoryChange, error) {
	c := CategoryChange{row: row}
	if category != "" && !slices.Contains(s.categories.Tree, category) {
		return c, fmt.Errorf("there is no category %q. There are:\n%s", category, strings.Join(s.categories.Tree, "\n"))
	}
	err := s.inTxWithSettings(func(tx *sql.Tx) error {
		err := tx.QueryRow("SELECT account_id, shop FROM transactions WHERE id = ?", row).Scan(&c.shop.account, &c.shop.name)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoRow
		}
		if err != nil {
			return fmt.Errorf("database: %w", err)
		}
		if c.before, err = readShop(tx, c.shop, row); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE transactions SET category = nullif(?, ''), category_by = 'user' WHERE id = ?", category, row); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		if c.shop.name != "" { // rows without a description have nothing in common
			if err := learn(tx, c.shop, category); err != nil {
				return err
			}
			if c.Filled, err = updateCategories(tx, s.categories, "account_id = ? AND shop = ?", c.shop.account, c.shop.name); err != nil {
				return err
			}
		}
		if err := tx.QueryRow("UPDATE settings SET category_changes = category_changes + 1 RETURNING category_changes").Scan(&c.number); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		c.after, err = readShop(tx, c.shop, row)
		return err
	})
	return c, err
}

// takeOverCategories moves renamed categories, works out all others again, and
// refuses a tree without a category that is still in use.
func takeOverCategories(tx *sql.Tx, c config.Categories) error {
	type old struct { // a row from before schema 3
		id          int64
		description string
	}
	rows, err := tx.Query("SELECT id, description FROM transactions WHERE shop IS NULL")
	olds, err := collect(rows, err, func(rows *sql.Rows) (o old, err error) { return o, rows.Scan(&o.id, &o.description) })
	if err != nil {
		return err
	}
	for _, o := range olds {
		if _, err := tx.Exec("UPDATE transactions SET shop = ? WHERE id = ?", normalize(o.description), o.id); err != nil {
			return fmt.Errorf("database: %w", err)
		}
	}

	for from, to := range c.Changes {
		for _, table := range []string{"transactions", "learned_categories"} {
			if _, err := tx.Exec("UPDATE "+table+" SET category = ? WHERE category = ?", to, from); err != nil {
				return fmt.Errorf("database: %w", err)
			}
		}
	}
	if _, err := updateCategories(tx, c, "true"); err != nil {
		return err
	}

	type use struct {
		category    string
		rows, shops int
	}
	rows, err = tx.Query(`SELECT category, sum(n), sum(shops) FROM (
			SELECT category, 1 AS n, 0 AS shops FROM transactions WHERE category IS NOT NULL
			UNION ALL SELECT category, 0, 1 FROM learned_categories) GROUP BY category ORDER BY category`)
	used, err := collect(rows, err, func(rows *sql.Rows) (u use, err error) { return u, rows.Scan(&u.category, &u.rows, &u.shops) })
	if err != nil {
		return err
	}
	used = slices.DeleteFunc(used, func(u use) bool { return slices.Contains(c.Tree, u.category) })
	if len(used) == 0 {
		return nil
	}
	var lines []string
	var all use
	for _, u := range used {
		lines = append(lines, fmt.Sprintf("%s: the category %q is not in the tree any more, but %d rows and %d shops use it; "+
			"put it back, or say in category_changes where it goes", config.FileName, u.category, u.rows, u.shops))
		all.rows += u.rows
		all.shops += u.shops
	}
	return Refusal{Reason: strings.Join(lines, "\n"),
		Public: fmt.Sprintf("%s: %d categories are not in the tree any more, but %d rows and %d shops use them",
			config.FileName, len(used), all.rows, all.shops)}
}

// updateCategories works out the category of all rows where kv may do it (design
// §6.8), in every shop that has a row for which where is true. It returns how many
// rows changed.
func updateCategories(tx *sql.Tx, c config.Categories, where string, args ...any) (changed int, err error) {
	type row struct {
		id                   int64
		shop                 shop
		plugin, source       string
		transfer, meTransfer bool
		category, by         string
	}
	dbRows, err := tx.Query(`SELECT id, account_id, shop, plugin_id, source_category, is_transfer,
			coalesce(source_is_transfer, 0), coalesce(category, ''), coalesce(category_by, '')
		FROM transactions WHERE (account_id, shop) IN (SELECT account_id, shop FROM transactions WHERE `+where+`)
		ORDER BY date DESC, external_id DESC`, args...)
	rows, err := collect(dbRows, err, func(rows *sql.Rows) (r row, err error) {
		return r, rows.Scan(&r.id, &r.shop.account, &r.shop.name, &r.plugin, &r.source, &r.transfer, &r.meTransfer, &r.category, &r.by)
	})
	if err != nil {
		return 0, err
	}
	learned := map[shop]string{}
	dbRows, err = tx.Query("SELECT account_id, shop, category FROM learned_categories")
	if _, err := collect(dbRows, err, func(rows *sql.Rows) (k shop, err error) {
		var category string
		err = rows.Scan(&k.account, &k.name, &category)
		learned[k] = category
		return k, err
	}); err != nil {
		return 0, err
	}

	// The last three ME rows of each shop, if they agree. The newest row comes first.
	history, seen := map[shop]string{}, map[shop]int{}
	for _, r := range rows {
		if r.plugin != migrationPlugin || r.meTransfer || r.shop.name == "" || seen[r.shop] == 3 {
			continue
		}
		category := c.Sources[r.plugin][r.source]
		if seen[r.shop]++; seen[r.shop] == 1 {
			history[r.shop] = category
		} else if history[r.shop] != category {
			history[r.shop] = ""
		}
	}

	for _, r := range rows {
		if r.by == "user" || r.by == "rule" && !r.transfer { // a transfer keeps no learned category
			continue
		}
		source, chosen, past := c.Sources[r.plugin][r.source], learned[r.shop], history[r.shop]
		if r.transfer {
			chosen, past = "", ""
		}
		if r.plugin == migrationPlugin {
			past = ""
		}
		var category, by string
		switch {
		case source != "":
			category, by = source, "source"
		case past != "" && (r.by == "history" || chosen == ""):
			category, by = past, "history"
		case chosen != "":
			category, by = chosen, "rule"
		}
		if category == r.category && by == r.by {
			continue
		}
		if _, err := tx.Exec("UPDATE transactions SET category = nullif(?, ''), category_by = nullif(?, '') WHERE id = ?",
			category, by, r.id); err != nil {
			return 0, fmt.Errorf("database: %w", err)
		}
		changed++
	}
	return changed, nil
}
