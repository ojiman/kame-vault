package store

import (
	"errors"

	"github.com/ojiman/kame-vault/pluginkit"
)

// Balance is the stored balance of an account at the end of a day (design §6.6).
type Balance struct {
	Account string
	Date    pluginkit.Date
	Amount  pluginkit.Money
}

// BalanceCheck says for one account if the stored rows fit the balances (design §6.6).
type BalanceCheck struct {
	Account string
	// Checked are the rows after the day After, up to and with the day To. Without two
	// balances that can be used, nothing is checked and both are the zero value.
	After, To pluginkit.Date
	Gaps      []BalanceGap // where the rows do not fit, in the order of the days
}

// BalanceGap is two balances that the rows between them do not fit.
type BalanceGap struct {
	After, To  pluginkit.Date
	Difference pluginkit.Money // the change of the balance, minus the sum of the rows
}

var errNotBuilt = errors.New("not built yet")

// Balances returns the stored balances by account and day.
func (s *Store) Balances() ([]Balance, error) { return nil, errNotBuilt }

// CheckBalances checks every account that has a balance, in the order of their IDs.
func (s *Store) CheckBalances() ([]BalanceCheck, error) { return nil, errNotBuilt }
