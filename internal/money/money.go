// Package money converts amounts to yen (design §6.5).
package money

import (
	"fmt"
	"math/big"

	"github.com/ojiman/kame-vault/pluginkit"
)

// MinorDigits returns the number of minor-unit digits: JPY 0, USD 2, EUR 2.
func MinorDigits(currency string) (int, error) {
	switch currency {
	case "JPY":
		return 0, nil
	case "USD", "EUR":
		return 2, nil
	}
	return 0, fmt.Errorf("unknown currency %q", currency)
}

// ToJPY converts m to yen at rateMicro (yen per one major unit, times 1,000,000),
// rounding half away from zero. For JPY it returns m.Minor and ignores the rate.
func ToJPY(m pluginkit.Money, rateMicro int64) (int64, error) {
	digits, err := MinorDigits(m.Currency)
	if err != nil {
		return 0, err
	}
	if m.Currency == "JPY" {
		return m.Minor, nil
	}
	if rateMicro <= 0 {
		return 0, fmt.Errorf("%s needs a rate above 0", m.Currency)
	}
	num := new(big.Int).Mul(big.NewInt(m.Minor), big.NewInt(rateMicro))
	den := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits+6)), nil)
	// Half away from zero: work on the absolute value, then restore the sign.
	negative := num.Sign() < 0
	num.Abs(num).Add(num, new(big.Int).Rsh(den, 1)).Quo(num, den)
	if negative {
		num.Neg(num)
	}
	if !num.IsInt64() {
		return 0, fmt.Errorf("%s amount is too large in yen", m.Currency)
	}
	return num.Int64(), nil
}
