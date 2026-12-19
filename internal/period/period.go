// Package period maps dates to closing periods (design §7).
package period

import (
	"errors"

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

var errNotImplemented = errors.New("not implemented")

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
	return Rule{}, errNotImplemented
}

// Start returns the first day of period p.
func (r Rule) Start(p pluginkit.Period) (pluginkit.Date, error) {
	return pluginkit.Date{}, errNotImplemented
}

// Of returns the period that contains d.
func (r Rule) Of(d pluginkit.Date) (pluginkit.Period, error) {
	return pluginkit.Period{}, errNotImplemented
}
