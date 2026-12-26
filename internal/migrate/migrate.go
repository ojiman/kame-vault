// Package migrate moves from Money Forward ME to other sources: it fixes the day
// of the change, and compares the result with the export (design §6.7).
package migrate

import (
	"errors"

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
	return Confirmation{}, errors.New("not implemented")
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
// It is an error if there is nothing to compare.
func Verify(s *store.Store, folder string) ([]PeriodResult, error) {
	return nil, errors.New("not implemented")
}
