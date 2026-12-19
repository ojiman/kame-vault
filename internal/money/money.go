// Package money converts amounts to yen (design §6.5).
package money

import (
	"errors"

	"github.com/ojiman/kame-vault/pluginkit"
)

var errNotImplemented = errors.New("not implemented")

// MinorDigits returns the number of minor-unit digits: JPY 0, USD 2, EUR 2.
func MinorDigits(currency string) (int, error) { return 0, errNotImplemented }

// ToJPY converts m to yen at rateMicro (yen per one major unit, times 1,000,000),
// rounding half away from zero. For JPY it returns m.Minor and ignores the rate.
func ToJPY(m pluginkit.Money, rateMicro int64) (int64, error) { return 0, errNotImplemented }
