package migrate

import "testing"

// The export can have a key twice, for example a day in two asset histories.
func TestExportWithTwoValues(t *testing.T) {
	for name, c := range map[string]struct {
		second, stored int
		changed        int
	}{
		"same value":                {1, 1, 0},
		"other value, not stored":   {2, 1, 1},
		"other value, it is stored": {2, 2, 2}, // the first import would have won
	} {
		both := comparison{export: map[any]any{}, stored: map[any]any{"day": c.stored}}
		both.add("day", 1)
		both.add("day", c.second)
		if r := both.result(""); r.Changed != c.changed || r.Missing+r.Extra != 0 {
			t.Errorf("%s: %+v, want %d changed", name, r, c.changed)
		}
	}
}
