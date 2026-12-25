package m1

import (
	"errors"
	"testing"
	"time"

	"github.com/ojiman/kame-vault/internal/period"
	"github.com/ojiman/kame-vault/pluginkit"
)

// Payday rule: periods start on the 25th; on a weekend or holiday the start
// moves to the previous business day. The label is the month in which the
// unshifted period ends (25 Sep – 24 Oct is "2026-10").
func TestPeriodPaydayRule(t *testing.T) {
	rule := val(period.NewRule(25, period.ShiftPreviousBusinessDay, period.DefaultCalendar())).ok(t)
	cases := []struct {
		label      pluginkit.Period
		start, end pluginkit.Date
	}{
		{label(2026, time.October), day(2026, time.September, 25), day(2026, time.October, 22)}, // 25 Oct is Sunday
		{label(2026, time.November), day(2026, time.October, 23), day(2026, time.November, 24)},
		{label(2026, time.December), day(2026, time.November, 25), day(2026, time.December, 24)},
		{label(2024, time.March), day(2024, time.February, 22), day(2024, time.March, 24)},       // 25 Feb Sunday, 23 Feb holiday
		{label(2018, time.December), day(2018, time.November, 22), day(2018, time.December, 24)}, // 25 Nov Sunday, 23 Nov holiday
	}
	for _, c := range cases {
		if got := val(rule.Start(c.label)).ok(t); got != c.start {
			t.Errorf("Start(%v) = %v, want %v", c.label, got, c.start)
		}
		if got := val(rule.Start(c.label.Next())).ok(t).AddDays(-1); got != c.end {
			t.Errorf("end of %v = %v, want %v", c.label, got, c.end)
		}
		for _, d := range []pluginkit.Date{c.start, c.end} {
			if got := val(rule.Of(d)).ok(t); got != c.label {
				t.Errorf("Of(%v) = %v, want %v", d, got, c.label)
			}
		}
	}
}

// Moving a start forward does not change the label: 1 March 2026 is Sunday,
// so period 2026-03 starts on 2 March and 1 March still belongs to 2026-02.
func TestPeriodShiftNextKeepsLabel(t *testing.T) {
	rule := val(period.NewRule(1, period.ShiftNextBusinessDay, period.DefaultCalendar())).ok(t)
	if got := val(rule.Start(label(2026, time.February))).ok(t); got != day(2026, time.February, 2) {
		t.Errorf("Start(2026-02) = %v, want 2026-02-02", got)
	}
	if got := val(rule.Start(label(2026, time.March))).ok(t); got != day(2026, time.March, 2) {
		t.Errorf("Start(2026-03) = %v, want 2026-03-02", got)
	}
	if got := val(rule.Of(day(2026, time.March, 1))).ok(t); got != label(2026, time.February) {
		t.Errorf("Of(2026-03-01) = %v, want 2026-02", got)
	}
}

// Every day belongs to exactly one period: no gaps, no overlaps.
func TestPeriodsAreContinuous(t *testing.T) {
	cal := period.DefaultCalendar()
	_, last := cal.Range()
	stop := last.AddDays(-62)
	for _, startDay := range []int{1, 15, 25, 28} {
		for _, shift := range []period.Shift{period.ShiftNone, period.ShiftPreviousBusinessDay, period.ShiftNextBusinessDay} {
			rule := val(period.NewRule(startDay, shift, cal)).ok(t)
			for d := day(2014, time.January, 1); d.Before(stop); d = d.AddDays(1) {
				l, err := rule.Of(d)
				if err != nil {
					t.Fatalf("day %d shift %d: Of(%v): %v", startDay, shift, d, err)
				}
				from := val(rule.Start(l)).ok(t)
				to := val(rule.Start(l.Next())).ok(t)
				if d.Before(from) || !d.Before(to) {
					t.Fatalf("day %d shift %d: %v is labelled %v, but that period is [%v, %v)", startDay, shift, d, l, from, to)
				}
			}
		}
	}
}

// Outside the holiday data the answer would be a guess, so it is an error.
func TestPeriodOutsideCalendar(t *testing.T) {
	cal := period.DefaultCalendar()
	rule := val(period.NewRule(25, period.ShiftPreviousBusinessDay, cal)).ok(t)
	first, last := cal.Range()
	for _, d := range []pluginkit.Date{first.AddDays(-1), last.AddDays(1)} {
		if _, err := rule.Of(d); !errors.Is(err, period.ErrOutsideCalendar) {
			t.Errorf("Of(%v) error = %v, want ErrOutsideCalendar", d, err)
		}
	}
}

// Start days that do not exist in every month are refused, not clamped.
func TestRuleRejectsBadStartDay(t *testing.T) {
	for _, d := range []int{0, 29, 31} {
		if _, err := period.NewRule(d, period.ShiftNone, period.DefaultCalendar()); err == nil {
			t.Errorf("NewRule(%d) succeeded, want an error", d)
		}
	}
}

func TestCalendarKnowsHolidays(t *testing.T) {
	cal := period.DefaultCalendar()
	for _, d := range []pluginkit.Date{day(2024, time.February, 23), day(2018, time.November, 23)} {
		if !cal.IsHoliday(d) {
			t.Errorf("%v should be a holiday", d)
		}
	}
	if cal.IsHoliday(day(2024, time.February, 22)) {
		t.Errorf("2024-02-22 should not be a holiday")
	}
}
