package sonybank

import (
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

// Most of what the plugin has to refuse is in tests/acceptance/m6bank. These are the
// cases that came up later.
func TestParse(t *testing.T) {
	const row = `"2099年1月5日","EXAMPLE","","JPY","1234.000000","","1234.000000"`
	for _, c := range []struct {
		name, old, new string
		problem        string // empty: the plugin takes it
	}{
		{"as it is", "", "", ""},
		{"more than an account can have", "1234", "9999999999999999999", "line 2"},
		{"sums of such amounts would be too large", "1234", "1000000000001", "line 2"},
		{"a wide comma", "1234", "1，234", "line 2"},
		{"wide digits", "1234", "１２３４", "line 2"},
		{"only a wide space as the description", "EXAMPLE", "　", "line 2"},
		{"the account is overdrawn", `"1234.000000","","1234.000000"`, `"","1234.000000","-1234.000000"`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			text := `"` + strings.Join(headings, `","`) + "\"\r\n" + strings.ReplaceAll(row, c.old, c.new) + "\r\n"
			if c.old == "" {
				text = `"` + strings.Join(headings, `","`) + "\"\r\n" + row + "\r\n"
			}
			data, err := japanese.ShiftJIS.NewEncoder().String(text)
			if err != nil {
				t.Fatal(err)
			}
			res, err := New().Parse(strings.NewReader(data), "FutsuRireki.csv")
			switch {
			case c.problem == "" && (err != nil || len(res.Transactions) != 1):
				t.Errorf("%+v, %v, want one row", res, err)
			case c.problem != "" && (err == nil || !strings.HasPrefix(err.Error(), c.problem+":") || strings.Contains(err.Error(), "999")):
				t.Errorf("error = %v, want one with %q and no value", err, c.problem)
			}
		})
	}
}
