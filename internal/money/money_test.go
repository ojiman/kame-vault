package money

import (
	"math"
	"testing"

	"github.com/ojiman/kame-vault/pluginkit"
)

func TestMinorDigits(t *testing.T) {
	for cur, want := range map[string]int{"JPY": 0, "USD": 2, "EUR": 2} {
		if got, err := MinorDigits(cur); err != nil || got != want {
			t.Errorf("MinorDigits(%s) = %d, %v; want %d", cur, got, err, want)
		}
	}
}

// A yen amount that does not fit is an error, never a wrapped number.
func TestToJPYOutOfRange(t *testing.T) {
	if got, err := ToJPY(pluginkit.Money{Minor: math.MaxInt64, Currency: "USD"}, 150_000_000); err == nil {
		t.Errorf("got %d, want an error", got)
	}
}

// A missing rate must not turn foreign money into 0 yen.
func TestToJPYNeedsARate(t *testing.T) {
	for _, rate := range []int64{0, -150_000_000} {
		if got, err := ToJPY(pluginkit.Money{Minor: 100, Currency: "USD"}, rate); err == nil {
			t.Errorf("rate %d: got %d, want an error", rate, got)
		}
	}
}

func TestFormat(t *testing.T) {
	for want, m := range map[string]pluginkit.Money{
		"0 JPY":                          {Minor: 0, Currency: "JPY"},
		"-500 JPY":                       {Minor: -500, Currency: "JPY"},
		"1,234,567 JPY":                  {Minor: 1234567, Currency: "JPY"},
		"-123,456 JPY":                   {Minor: -123456, Currency: "JPY"},
		"-0.05 USD":                      {Minor: -5, Currency: "USD"},
		"12,345.60 USD":                  {Minor: 1234560, Currency: "USD"},
		"-9,223,372,036,854,775,808 JPY": {Minor: -1 << 63, Currency: "JPY"},
	} {
		if got, err := Format(m); err != nil || got != want {
			t.Errorf("got %q, %v, want %q", got, err, want)
		}
	}
}
