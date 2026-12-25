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
