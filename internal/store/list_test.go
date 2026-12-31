package store

import (
	"math"
	"testing"

	"github.com/ojiman/kame-vault/pluginkit"
)

// A total that does not fit is an error, never a wrong number.
func TestTotalsThatDoNotFit(t *testing.T) {
	for name, c := range map[string]struct {
		amounts []int64
		fits    bool
	}{
		"money out":       {[]int64{-5e18, -5e18}, false},
		"money in":        {[]int64{5e18, 5e18}, false},
		"the lowest one":  {[]int64{math.MinInt64}, false},
		"just money out":  {[]int64{-math.MaxInt64 + 1, -1}, true},
		"just money in":   {[]int64{math.MaxInt64 - 1, 1}, true},
		"both directions": {[]int64{math.MaxInt64, -math.MaxInt64}, true},
	} {
		s := open(t, t.TempDir(), testConfig(t, refA))
		var rows []pluginkit.Transaction
		for i, yen := range c.amounts {
			row := buy(i+1, "EXAMPLE STORE "+string(rune('A'+i)))
			row.Amount.Minor = yen
			rows = append(rows, row)
		}
		if _, err := load(s, "a", rows...); err != nil {
			t.Fatal(name, err)
		}
		periods, err := s.Periods()
		if err != nil || len(periods) != 1 {
			t.Fatal(name, periods, err)
		}
		l, err := s.List(Filter{Period: periods[0]})
		if (err == nil) != c.fits || err == nil && (l.Out < 0 || l.In < 0) {
			t.Errorf("%s: out %d, in %d, %v", name, l.Out, l.In, err)
		}
	}
}
