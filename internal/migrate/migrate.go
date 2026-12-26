// Package migrate moves from Money Forward ME to other sources: it fixes the day
// of the change, and compares the result with the export (design §6.7).
package migrate

import (
	"cmp"
	"errors"
	"slices"

	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
)

// Confirmation is what the user has confirmed.
type Confirmation struct {
	Cutover pluginkit.Period // the last ME period that is used
	Date    pluginkit.Date   // the first day of the new sources
	File    string           // the ME file of the cutover period, without folder
}

// Confirm records that the ME file of the cutover period was exported after that
// period had ended. Only the user can know this. The file is the one in the
// inbox, or else the one that was imported last for that period.
func Confirm(s *store.Store) (Confirmation, error) {
	c, file, err := s.ConfirmCutover(importer.InboxMEFile(s))
	if err != nil {
		return Confirmation{}, err
	}
	return Confirmation{Cutover: c.Label, Date: c.Date, File: file}, nil
}

// PeriodResult compares one ME period, or the asset history, with the export.
type PeriodResult struct {
	Period string // "2026-11"; empty for the asset history

	Missing int // in the export, not in the database
	Extra   int // in the database, not in the export
	Changed int // in both, with other values
}

// Same reports whether both sides are equal.
func (r PeriodResult) Same() bool { return r.Missing+r.Extra+r.Changed == 0 }

// Verify compares the stored ME data with the export files in a folder: every
// period up to the cutover (all periods if none is set), and the asset history.
// It is an error if there is nothing to compare. It uses only values that cannot
// change after the import, so the user's own changes make no difference.
func Verify(s *store.Store, folder string) ([]PeriodResult, error) {
	files, err := importer.MEFiles(folder)
	if err != nil {
		return nil, err
	}
	accounts, err := s.MERefs()
	if err != nil {
		return nil, err
	}
	txs, err := s.Transactions()
	if err != nil {
		return nil, err
	}
	totals, err := s.AssetTotals()
	if err != nil {
		return nil, err
	}

	sides := map[string]*comparison{}
	side := func(period string) *comparison {
		if sides[period] == nil {
			sides[period] = &comparison{export: map[any]any{}, stored: map[any]any{}}
		}
		return sides[period]
	}
	last := s.CutoverLabel()
	for _, f := range files {
		if p := f.Result.SourcePeriod; p != nil && (last == nil || !last.Before(*p)) {
			c := side(p.String()) // also for a period without rows
			for _, t := range f.Result.Transactions {
				c.add(t.ExternalID, values{t.Date, accounts[t.AccountRef], t.Amount,
					*t.Hints.IncludeInTotals, *t.Hints.IsTransfer})
			}
		}
		for _, a := range f.Result.Assets {
			side("").add(day{a.Date, a.Class}, a.AmountJPY)
		}
	}
	for _, t := range txs {
		if t.PluginID != pluginID {
			continue
		}
		if t.SourceInTotals == nil || t.SourceIsTransfer == nil {
			return nil, errors.New("database: an ME row without its flags")
		}
		side(t.SourcePeriod).stored[t.ExternalID] = values{t.Date, t.Account, t.Amount, *t.SourceInTotals, *t.SourceIsTransfer}
	}
	for _, a := range totals {
		side("").stored[day{a.Date, a.Class}] = a.AmountJPY
	}
	if len(sides) == 0 {
		return nil, errors.New("there is nothing to compare: no ME file in the folder, and no ME data in the database")
	}

	var results []PeriodResult
	for period, c := range sides {
		results = append(results, c.result(period))
	}
	// By period, and the asset history at the end.
	slices.SortFunc(results, func(a, b PeriodResult) int {
		if a.Period == "" || b.Period == "" {
			return -cmp.Compare(a.Period, b.Period)
		}
		return cmp.Compare(a.Period, b.Period)
	})
	return results, nil
}

const pluginID = "mf_me"

// values is what has to be equal in both transactions with an ID.
type values struct {
	date               pluginkit.Date
	account            string
	amount             pluginkit.Money
	inTotals, transfer bool
}

// day is the key of an asset total.
type day struct {
	date  pluginkit.Date
	class string
}

// comparison has the values of both sides by key: values by ID, or yen by day.
type comparison struct {
	export, stored map[any]any
	conflicts      int // the export itself has two values for a key
}

func (c *comparison) add(key, value any) {
	if old, ok := c.export[key]; ok && old != value {
		c.conflicts++
		return
	}
	c.export[key] = value
}

func (c *comparison) result(period string) PeriodResult {
	r := PeriodResult{Period: period, Changed: c.conflicts}
	for key, value := range c.export {
		if stored, ok := c.stored[key]; !ok {
			r.Missing++
		} else if stored != value {
			r.Changed++
		}
	}
	for key := range c.stored {
		if _, ok := c.export[key]; !ok {
			r.Extra++
		}
	}
	return r
}
