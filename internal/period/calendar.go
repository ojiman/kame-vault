package period

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/ojiman/kame-vault/pluginkit"
)

// Calendar knows the Japanese national holidays for a range of whole years.
type Calendar struct {
	holidays    map[pluginkit.Date]bool
	first, last pluginkit.Date
}

// LoadCalendar reads UTF-8 lines "YYYY/M/D,name". A header line is allowed.
func LoadCalendar(r io.Reader) (*Calendar, error) {
	c := &Calendar{holidays: map[pluginkit.Date]bool{}}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		date, _, hasName := strings.Cut(sc.Text(), ",")
		d, err := pluginkit.ParseDate(date, "2006/1/2")
		if err != nil || !hasName {
			if n == 1 && hasName {
				continue // header
			}
			return nil, fmt.Errorf("holiday file line %d: want \"YYYY/M/D,name\"", n)
		}
		if len(c.holidays) == 0 || d.Year < c.first.Year {
			c.first = pluginkit.Date{Year: d.Year, Month: time.January, Day: 1}
		}
		if len(c.holidays) == 0 || d.Year > c.last.Year {
			c.last = pluginkit.Date{Year: d.Year, Month: time.December, Day: 31}
		}
		c.holidays[d] = true
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("holiday file: %w", err)
	}
	if len(c.holidays) == 0 {
		return nil, fmt.Errorf("holiday file has no holidays")
	}
	// Every year has holidays, so a year without any is missing data.
	years := map[int]bool{}
	for d := range c.holidays {
		years[d.Year] = true
	}
	for y := c.first.Year; y <= c.last.Year; y++ {
		if !years[y] {
			return nil, fmt.Errorf("holiday file has no holidays for %d", y)
		}
	}
	return c, nil
}

// DefaultCalendar returns the calendar built into kame-vault.
func DefaultCalendar() *Calendar { return builtin() }

var builtin = sync.OnceValue(func() *Calendar {
	c, err := LoadCalendar(strings.NewReader(holidaysJP))
	if err != nil {
		panic("built-in calendar: " + err.Error())
	}
	return c
})

// Range returns 1 January of the first year and 31 December of the last year.
func (c *Calendar) Range() (first, last pluginkit.Date) { return c.first, c.last }

// IsHoliday reports whether d is a national holiday.
func (c *Calendar) IsHoliday(d pluginkit.Date) bool { return c.holidays[d] }

func (c *Calendar) covers(d pluginkit.Date) bool { return !d.Before(c.first) && !c.last.Before(d) }

// isBusinessDay fails when the calendar has no holiday data for d.
func (c *Calendar) isBusinessDay(d pluginkit.Date) (bool, error) {
	if !c.covers(d) {
		return false, fmt.Errorf("%v: %w", d, ErrOutsideCalendar)
	}
	w := d.Weekday()
	return w != time.Saturday && w != time.Sunday && !c.IsHoliday(d), nil
}
