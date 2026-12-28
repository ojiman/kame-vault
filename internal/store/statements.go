package store

import "errors"

// NotInFinal returns the stored card rows that the final file of their payment month
// does not have (design §6.4), by month and date. Such a row was cancelled, it moved
// to another month, or it changed.
func (s *Store) NotInFinal() ([]Transaction, error) { return nil, errors.New("not implemented") }
