package store

import (
	"cmp"
	"database/sql"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/ojiman/kame-vault/pluginkit"
)

// Filter says which transactions the page shows (design §10.1).
type Filter struct {
	Period   pluginkit.Period
	Category string // "食費" with its minor ones, "食費/" = 中項目なし, "none" = 未分類, "" = all
	Account  string
	Text     string
	NoYen    bool // only rows without a yen amount
}

// List is the transactions of a filter, the newest first.
type List struct {
	Rows    []Transaction
	Out, In int64 // yen
	NoYen   int
}

var errTooLarge = errors.New("the rows add up to more than fits")

// Periods returns the periods that have transactions, the newest first.
func (s *Store) Periods() ([]pluginkit.Period, error) {
	rows, err := s.db.Query("SELECT DISTINCT period FROM transactions ORDER BY period DESC")
	return collect(rows, err, func(rows *sql.Rows) (p pluginkit.Period, err error) {
		var text string
		if err := rows.Scan(&text); err != nil {
			return p, err
		}
		return pluginkit.ParsePeriod(text)
	})
}

// List returns the transactions of a filter and their totals (design §6.5).
func (s *Store) List(f Filter) (List, error) {
	txs, err := transactions(s.db, "WHERE period = ?", f.Period.String())
	if err != nil {
		return List{}, err
	}
	text := strings.ToLower(normalize(f.Text))
	var l List
	for _, t := range txs {
		if f.Account != "" && t.Account != f.Account || !inCategory(t, f.Category) || f.NoYen && t.AmountJPY != nil ||
			!strings.Contains(strings.ToLower(normalize(t.Description)), text) {
			continue
		}
		l.Rows = append(l.Rows, t)
		switch {
		case t.AmountJPY == nil:
			l.NoYen++
		case t.IsTransfer || !t.IncludeInTotals:
		case *t.AmountJPY < 0:
			if l.Out > math.MaxInt64+*t.AmountJPY {
				return List{}, errTooLarge
			}
			l.Out -= *t.AmountJPY
		default:
			if l.In > math.MaxInt64-*t.AmountJPY {
				return List{}, errTooLarge
			}
			l.In += *t.AmountJPY
		}
	}
	slices.SortFunc(l.Rows, func(a, b Transaction) int {
		return cmp.Or(cmp.Compare(b.Date.String(), a.Date.String()), cmp.Compare(b.ID, a.ID))
	})
	return l, nil
}

func inCategory(t Transaction, want string) bool {
	switch major, only := strings.CutSuffix(want, "/"); {
	case want == "":
		return true
	case want == "none":
		return t.Category == "" && !t.IsTransfer
	case only:
		return t.Category == major
	default:
		return t.Category == want || strings.HasPrefix(t.Category, want+"/")
	}
}
