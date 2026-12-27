package store

import "errors"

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

var errNotImplemented = errors.New("not implemented yet")

// Review returns the rows without a category that count in totals, by shop.
func (s *Store) Review() (Review, error) { return Review{}, errNotImplemented }

// Categorize sets the category of a row, or no category if it is empty. kv remembers
// it for the same shop, and fills the rows of that shop that have none. It returns
// how many it filled.
func (s *Store) Categorize(row int64, category string) (filled int, err error) {
	return 0, errNotImplemented
}
