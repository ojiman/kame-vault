// Package store keeps everything in one SQLite database in the data folder
// (design §6). It is the only package that contains SQL.
package store

import (
	"errors"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/pluginkit"
)

var errTODO = errors.New("not implemented")

// Transaction is one stored transaction.
type Transaction struct {
	ID          int64
	Account     string // account ID from kv.json
	Date        pluginkit.Date
	Amount      pluginkit.Money
	AmountJPY   *int64 // nil when there is no exchange rate
	Description string
	Memo        string
	Period      pluginkit.Period

	// The current values, used by all totals.
	IsTransfer, IncludeInTotals bool
	// The same two as the file gave them; nil when the file does not say.
	SourceIsTransfer, SourceInTotals *bool

	SourceCategory string
	PluginID       string
	ExternalID     string
	Batch          int64
	Line           int
}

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

// Store is an open database.
type Store struct{}

// Open opens the database in dataDir, or creates it, and takes over changed
// settings from cfg. It refuses settings that do not fit the stored rows.
func Open(dataDir string, cfg *config.Config) (*Store, error) { return nil, errTODO }

// Close closes the database.
func (s *Store) Close() error { return errTODO }

// Transactions returns every stored transaction in the order it was stored.
func (s *Store) Transactions() ([]Transaction, error) { return nil, errTODO }

// SetIncludeInTotals is the user's decision to count a transaction or not.
func (s *Store) SetIncludeInTotals(id int64, include bool) error { return errTODO }

// Matched returns the rows that were not added.
func (s *Store) Matched() ([]MatchedRow, error) { return nil, errTODO }

// AddMatched stores a matched row as a separate purchase. It works once per row.
func (s *Store) AddMatched(batch int64, line int) error { return errTODO }
