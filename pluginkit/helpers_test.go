package pluginkit

import (
	"strings"
	"testing"
	"time"
)

func TestParseYenAccepts(t *testing.T) {
	cases := map[string]int64{
		"0": 0, "1234": 1234, "1,234": 1234, "-1,234,567": -1234567,
		"-500": -500, "−500": -500, "▲500": -500, "１２３": 123,
	}
	for in, want := range cases {
		got, err := ParseYen(in)
		if err != nil || got != want {
			t.Errorf("ParseYen(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

// A misread amount is worse than a refused one.
func TestParseYenRejects(t *testing.T) {
	for _, in := range []string{"", "-", "--5", "1.5", "abc", "1,23", ",123", "99999999999999999999"} {
		if got, err := ParseYen(in); err == nil {
			t.Errorf("ParseYen(%q) = %d, want an error", in, got)
		}
	}
}

func TestPeriodLabels(t *testing.T) {
	p, err := ParsePeriod("2099-01")
	if err != nil || p != (Period{2099, time.January}) {
		t.Fatalf("ParsePeriod(2099-01) = %v, %v", p, err)
	}
	if p.String() != "2099-01" || p.Prev().String() != "2098-12" || p.Prev().Next() != p {
		t.Errorf("String/Prev/Next: %v %v %v", p, p.Prev(), p.Prev().Next())
	}
	for _, in := range []string{"2099-1", "2099-13", "2099/01", ""} {
		if _, err := ParsePeriod(in); err == nil {
			t.Errorf("ParsePeriod(%q) succeeded, want an error", in)
		}
	}
}

func TestDates(t *testing.T) {
	d := Date{2024, time.February, 28}
	if got := d.AddDays(1); got != (Date{2024, time.February, 29}) {
		t.Errorf("2024-02-28 + 1 = %v", got)
	}
	if got := (Date{2024, time.January, 1}).AddDays(-1); got != (Date{2023, time.December, 31}) {
		t.Errorf("2024-01-01 - 1 = %v", got)
	}
	if d.String() != "2024-02-28" || d.Weekday() != time.Wednesday {
		t.Errorf("String/Weekday = %v %v", d, d.Weekday())
	}
	for _, later := range []Date{{2024, time.February, 29}, {2024, time.March, 1}, {2025, time.January, 1}} {
		if !d.Before(later) || later.Before(d) {
			t.Errorf("order of %v and %v is wrong", d, later)
		}
	}
	if d.Before(d) {
		t.Error("a date is before itself")
	}
}

func TestParseDate(t *testing.T) {
	if d, err := ParseDate("2099/01/20", "2006/01/02"); err != nil || d != (Date{2099, time.January, 20}) {
		t.Errorf("ParseDate = %v, %v", d, err)
	}
	if _, err := ParseDate("2099/02/30", "2006/01/02"); err == nil {
		t.Error("30 February was accepted")
	}
}

// A zone in the text must not move the date.
func TestParseDateKeepsWrittenDate(t *testing.T) {
	for _, in := range []string{"2099-01-20T00:00:00+09:00", "2099-01-20T23:59:59-11:00", "2099-01-20T00:00:00Z"} {
		if d, err := ParseDate(in, time.RFC3339); err != nil || d != (Date{2099, time.January, 20}) {
			t.Errorf("ParseDate(%s) = %v, %v; want 2099-01-20", in, d, err)
		}
	}
}

func TestDecodeCP932(t *testing.T) {
	if s, err := DecodeCP932([]byte{0x82, 0xa0}); err != nil || s != "あ" {
		t.Errorf("DecodeCP932 = %q, %v; want あ", s, err)
	}
	if s, err := DecodeCP932([]byte("a\r\nb\n")); err != nil || s != "a\r\nb\n" {
		t.Errorf("line ends changed: %q, %v", s, err)
	}
	// 0xff is never valid; a lone lead byte (0x82) at a line end is cut short.
	for _, in := range []string{"a\nb\n\xff", "a\nb\n\x82\nc"} {
		if _, err := DecodeCP932([]byte(in)); err == nil || !strings.Contains(err.Error(), "line 3") {
			t.Errorf("DecodeCP932(%q) error = %v, want line 3", in, err)
		}
	}
}
