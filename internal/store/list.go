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

// Show says which rows a list is about.
type Show int

const (
	All        Show = iota // the rows of a period
	ToCheck                // spending to check, of all periods (design §6.9)
	NotInFinal             // card rows that the final file does not have, of all periods (design §6.4)
)

// Filter says which transactions the page shows (design §10.1).
type Filter struct {
	Show     Show
	Period   pluginkit.Period // only for All
	Category string           // "食費" with its minor ones, "食費/" = 中項目なし, "none" = 未分類, "" = all
	Account  string
	Text     string
	NoYen    bool // only rows without a yen amount
}

// List is the transactions of a filter, the newest first.
type List struct {
	Rows    []ListRow
	Out, In int64 // yen, of Rows
	NoYen   int   // of Rows

	ToCheck, NotInFinal int // of everything, without the filter
}

// ListRow is a transaction with what the user should know about it.
type ListRow struct {
	Transaction
	Reasons    Reasons // also of a checked row
	Checked    bool
	NotInFinal bool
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

// List returns the transactions of a filter and their totals (design §6.5), at one point
// in time.
func (s *Store) List(f Filter) (List, error) {
	var l List
	var txs []Transaction
	reasons, checked, missing := map[int64]Reasons{}, map[int64]bool{}, map[int64]bool{}
	err := s.read(func(tx *sql.Tx) error {
		var suspects []Transaction
		var err error
		if reasons, suspects, err = s.reasons(tx); err != nil {
			return err
		}
		if checked, err = checkedRows(tx); err != nil {
			return err
		}
		suspects = slices.DeleteFunc(suspects, func(t Transaction) bool { return checked[t.ID] })
		notFinal, err := notInFinal(tx)
		if err != nil {
			return err
		}
		for _, t := range notFinal {
			missing[t.ID] = true
		}
		l.ToCheck, l.NotInFinal = len(suspects), len(notFinal)
		switch f.Show {
		case ToCheck:
			txs = suspects
		case NotInFinal:
			txs = notFinal
		default:
			txs, err = transactions(tx, "WHERE period = ?", f.Period.String())
		}
		return err
	})
	if err != nil {
		return List{}, err
	}

	text := strings.ToLower(normalize(f.Text))
	for _, t := range txs {
		if f.Account != "" && t.Account != f.Account || !inCategory(t, f.Category) || f.NoYen && t.AmountJPY != nil ||
			!strings.Contains(strings.ToLower(normalize(t.Description)), text) {
			continue
		}
		l.Rows = append(l.Rows, ListRow{t, reasons[t.ID], checked[t.ID], missing[t.ID]})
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
	slices.SortFunc(l.Rows, func(a, b ListRow) int {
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
