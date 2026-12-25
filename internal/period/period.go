// Package period maps dates to closing periods (design §7).
package period

import (
	"errors"
	"fmt"

	"github.com/ojiman/kame-vault/pluginkit"
)

// Shift says where a period start moves when it is not a business day.
type Shift int

const (
	ShiftNone Shift = iota
	ShiftPreviousBusinessDay
	ShiftNextBusinessDay
)

// ErrOutsideCalendar means the answer depends on holidays the calendar does not know.
var ErrOutsideCalendar = errors.New("date outside holiday calendar")

// Rule is a closing-period rule: periods start on startDay, shifted off
// weekends and holidays. A period's label is the month in which the
// unshifted period ends.
type Rule struct {
	startDay int
	shift    Shift
	cal      *Calendar
}

// NewRule builds a rule. startDay must be 1 to 28.
func NewRule(startDay int, shift Shift, cal *Calendar) (Rule, error) {
	if startDay < 1 || startDay > 28 {
		return Rule{}, fmt.Errorf("period start day %d: must be 1 to 28", startDay)
	}
	if shift < ShiftNone || shift > ShiftNextBusinessDay {
		return Rule{}, fmt.Errorf("unknown period shift %d", shift)
	}
	if cal == nil {
		return Rule{}, errors.New("period rule needs a calendar")
	}
	return Rule{startDay, shift, cal}, nil
}

// Start returns the first day of period p.
func (r Rule) Start(p pluginkit.Period) (pluginkit.Date, error) {
	d, err := r.start(p)
	if err == nil && !r.cal.covers(d) {
		return pluginkit.Date{}, fmt.Errorf("%v: %w", d, ErrOutsideCalendar)
	}
	return d, err
}

// start is Start without the range check on the result. Of uses it, so that
// without a shift the last days of the calendar still have a period.
func (r Rule) start(p pluginkit.Period) (pluginkit.Date, error) {
	if r.startDay != 1 {
		p = p.Prev()
	}
	d := pluginkit.Date{Year: p.Year, Month: p.Month, Day: r.startDay}
	if r.shift == ShiftNone {
		return d, nil
	}
	step := 1
	if r.shift == ShiftPreviousBusinessDay {
		step = -1
	}
	for {
		ok, err := r.cal.isBusinessDay(d)
		if err != nil {
			return pluginkit.Date{}, err
		}
		if ok {
			return d, nil
		}
		d = d.AddDays(step)
	}
}

// Of returns the period that contains d.
func (r Rule) Of(d pluginkit.Date) (pluginkit.Period, error) {
	if !r.cal.covers(d) {
		return pluginkit.Period{}, fmt.Errorf("%v: %w", d, ErrOutsideCalendar)
	}
	// The unshifted label is at most one period off.
	p := pluginkit.Period{Year: d.Year, Month: d.Month}
	if r.startDay != 1 && d.Day >= r.startDay {
		p = p.Next()
	}
	start, err := r.start(p)
	if err != nil {
		return pluginkit.Period{}, err
	}
	if d.Before(start) {
		return p.Prev(), nil
	}
	next, err := r.start(p.Next())
	if err != nil {
		return pluginkit.Period{}, err
	}
	if !d.Before(next) {
		return p.Next(), nil
	}
	return p, nil
}
