// Package m1 holds the acceptance tests for milestone M1. The owner reviewed
// them as the definition of "correct"; agents may not edit them.
package m1

import (
	"testing"
	"time"

	"github.com/ojiman/kame-vault/pluginkit"
)

func day(y int, m time.Month, d int) pluginkit.Date { return pluginkit.Date{Year: y, Month: m, Day: d} }

func label(y int, m time.Month) pluginkit.Period { return pluginkit.Period{Year: y, Month: m} }

// val(f()).ok(t) returns f's value, or stops the test if f returned an error.
func val[T any](v T, err error) result[T] { return result[T]{v, err} }

type result[T any] struct {
	v   T
	err error
}

func (r result[T]) ok(t *testing.T) T {
	t.Helper()
	if r.err != nil {
		t.Fatalf("unexpected error: %v", r.err)
	}
	return r.v
}
