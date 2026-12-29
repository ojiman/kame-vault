package smbccard

import (
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

const (
	earlyLine = "2099/1/5,EXAMPLE STORE,ご本人,1回払い,,'99/02,1234,1234,,,,,\r\n"
	finalFile = "EXAMPLE TARO,1234-56**-****-****,EXAMPLE CARD\r\n2099/01/05,EXAMPLE STORE,1234,１,１,1234,\r\n,,,,,1234\r\n,,,,,1234,\r\n"
)

// Most of what the plugin has to refuse is in tests/acceptance/m4card. These are the
// cases that came up later.
func TestParse(t *testing.T) {
	for _, c := range []struct {
		name, file, old, new string
		problem              string // empty: the plugin takes it
	}{
		{"early", earlyLine, "", "", ""},
		{"early: another user", earlyLine, "ご本人", "SECRET", "line 1"},
		{"early: no user", earlyLine, "ご本人", "", "line 1"},
		{"early: one amount with a zero in front", earlyLine, "1234,1234", "01234,1234", ""},
		{"early: no second amount", earlyLine, "1234,1234", "1234,", "line 1"},
		{"final", finalFile, "", "", ""},
		{"final: no holder", finalFile, "EXAMPLE TARO", "", "line 1"},
		{"final: no name of the card", finalFile, "EXAMPLE CARD", "", "line 1"},
		{"final: only a space as the holder", finalFile, "EXAMPLE TARO", " ", "line 1"},
		{"final: only a wide space as the card", finalFile, "EXAMPLE CARD", "　", "line 1"},
		{"final: one amount with a zero in front", finalFile, "E,1234", "E,01234", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			data, err := japanese.ShiftJIS.NewEncoder().String(strings.Replace(c.file, c.old, c.new, 1))
			if err != nil {
				t.Fatal(err)
			}
			res, err := New().Parse(strings.NewReader(data), "209902.csv")
			switch {
			case c.problem == "" && (err != nil || len(res.Transactions) != 1 || res.Transactions[0].Amount.Minor != -1234):
				t.Errorf("%+v, %v, want one row of 1234 yen", res, err)
			case c.problem != "" && (err == nil || !strings.HasPrefix(err.Error(), c.problem) || strings.Contains(err.Error(), "SECRET")):
				t.Errorf("error = %v, want one with %q and no value", err, c.problem)
			}
		})
	}
}
