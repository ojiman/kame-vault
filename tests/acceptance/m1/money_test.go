package m1

import (
	"testing"

	"github.com/ojiman/kame-vault/internal/money"
	"github.com/ojiman/kame-vault/pluginkit"
)

// Rates are yen per one unit of the currency, times 1,000,000
// (150.25 yen per dollar is 150_250_000).
func TestToJPYConvertsMinorUnits(t *testing.T) {
	cases := []struct {
		in   pluginkit.Money
		rate int64
		want int64
	}{
		{pluginkit.Money{Minor: 100, Currency: "USD"}, 150_250_000, 150},   // $1.00 -> 150.25 -> 150
		{pluginkit.Money{Minor: -150, Currency: "USD"}, 150_250_000, -225}, // -$1.50 -> -225.375 -> -225
		{pluginkit.Money{Minor: 1234, Currency: "JPY"}, 0, 1234},           // yen is not converted
	}
	for _, c := range cases {
		if got := val(money.ToJPY(c.in, c.rate)).ok(t); got != c.want {
			t.Errorf("ToJPY(%+v, %d) = %d, want %d", c.in, c.rate, got, c.want)
		}
	}
}

// Exactly half a yen rounds away from zero, for refunds too.
func TestToJPYRoundsHalfAwayFromZero(t *testing.T) {
	if got := val(money.ToJPY(pluginkit.Money{Minor: 50, Currency: "USD"}, 1_000_000)).ok(t); got != 1 {
		t.Errorf("$0.50 at 1 yen = %d, want 1", got)
	}
	if got := val(money.ToJPY(pluginkit.Money{Minor: -50, Currency: "USD"}, 1_000_000)).ok(t); got != -1 {
		t.Errorf("-$0.50 at 1 yen = %d, want -1", got)
	}
}

// The product of amount and rate is far beyond int64; the result is not.
func TestToJPYDoesNotOverflow(t *testing.T) {
	got := val(money.ToJPY(pluginkit.Money{Minor: 9_000_000_000_000_000, Currency: "USD"}, 200_000_000)).ok(t)
	if got != 18_000_000_000_000_000 {
		t.Errorf("got %d, want 18000000000000000", got)
	}
}

func TestToJPYUnknownCurrency(t *testing.T) {
	if _, err := money.ToJPY(pluginkit.Money{Minor: 100, Currency: "XXX"}, 1_000_000); err == nil {
		t.Error("unknown currency XXX was accepted")
	}
}
