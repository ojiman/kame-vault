package period

import (
	"io"

	"github.com/ojiman/kame-vault/pluginkit"
)

// Calendar knows the Japanese national holidays for a range of whole years.
type Calendar struct {
	holidays    map[pluginkit.Date]bool
	first, last pluginkit.Date
}

// LoadCalendar reads UTF-8 lines "YYYY/M/D,name". A header line is allowed.
func LoadCalendar(r io.Reader) (*Calendar, error) { return nil, errNotImplemented }

// DefaultCalendar returns the calendar built into kame-vault.
func DefaultCalendar() *Calendar { return &Calendar{} }

// Range returns 1 January of the first year and 31 December of the last year.
func (c *Calendar) Range() (first, last pluginkit.Date) { return c.first, c.last }

// IsHoliday reports whether d is a national holiday.
func (c *Calendar) IsHoliday(d pluginkit.Date) bool { return false }
