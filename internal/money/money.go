// Package money converts amounts to yen (design §6.5) and writes them for people.
package money

import (
	"fmt"
	"math/big"
	"strconv"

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

// Format writes an amount for people: "-1,234 JPY", "-12.50 USD".
func Format(m pluginkit.Money) (string, error) {
	digits, err := MinorDigits(m.Currency)
	if err != nil {
		return "", err
	}
	text := strconv.FormatInt(m.Minor, 10)
	sign := ""
	if text[0] == '-' {
		sign, text = "-", text[1:]
	}
	for len(text) <= digits {
		text = "0" + text
	}
	whole, fraction := text[:len(text)-digits], text[len(text)-digits:]
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if fraction != "" {
		fraction = "." + fraction
	}
	return sign + whole + fraction + " " + m.Currency, nil
}
