package period

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ojiman/kame-vault/pluginkit"
)

func TestLoadCalendar(t *testing.T) {
	c, err := LoadCalendar(strings.NewReader("date,name\r\n2098/1/1,A\r\n2099/12/23,B\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	first, last := c.Range()
	if first != (pluginkit.Date{Year: 2098, Month: time.January, Day: 1}) || last != (pluginkit.Date{Year: 2099, Month: time.December, Day: 31}) {
		t.Errorf("Range = %v to %v", first, last)
	}
	if !c.IsHoliday(pluginkit.Date{Year: 2099, Month: time.December, Day: 23}) {
		t.Error("2099-12-23 should be a holiday")
	}
}

// A broken or empty holiday file must not turn into "no holidays".
func TestLoadCalendarRejects(t *testing.T) {
	for _, in := range []string{"", "date,name\n", "2099/1/1,A\nnot a date,B\n", "2099/2/30,A\n", "2099/1/1\n", "2097/1/1,A\n2099/1/1,B\n"} {
		if _, err := LoadCalendar(strings.NewReader(in)); err == nil {
			t.Errorf("LoadCalendar(%q) succeeded, want an error", in)
		}
	}
}

// Without a shift the start does not depend on holidays, so the last period
// of the calendar is still known. With a shift it is not.
func TestEndOfCalendar(t *testing.T) {
	c, err := LoadCalendar(strings.NewReader("2099/1/1,A\n"))
	if err != nil {
		t.Fatal(err)
	}
	dec := pluginkit.Date{Year: 2099, Month: time.December, Day: 31}
	plain, err := NewRule(1, ShiftNone, c)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := plain.Of(dec); err != nil || p != (pluginkit.Period{Year: 2099, Month: time.December}) {
		t.Errorf("no shift: Of(%v) = %v, %v", dec, p, err)
	}
	next := pluginkit.Period{Year: 2100, Month: time.January}
	if d, err := plain.Start(next); !errors.Is(err, ErrOutsideCalendar) {
		t.Errorf("no shift: Start(%v) = %v, %v; want ErrOutsideCalendar", next, d, err)
	}
	shifted, err := NewRule(1, ShiftPreviousBusinessDay, c)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := shifted.Of(dec); !errors.Is(err, ErrOutsideCalendar) {
		t.Errorf("shift: Of(%v) = %v, %v; want ErrOutsideCalendar", dec, p, err)
	}
}
