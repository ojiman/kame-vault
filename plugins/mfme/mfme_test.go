package mfme

import (
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

// Anything the plugin does not understand stops the import. The error names
// the line but never repeats a value: errors may be shown to an AI.
func TestRefuses(t *testing.T) {
	const cf = "mf_cf_2099-01.csv"
	header := quote(cfHeader)
	cases := []struct {
		name, file, data, want string
	}{
		{"unknown flag", cf, header + `"2","2099/01/20","SECRET","-1234","B","a","b","","0","id"` + "\n", "line 2"},
		{"bad amount", cf, header + `"1","2099/01/20","SECRET","12.34","B","a","b","","0","id"` + "\n", "line 2"},
		{"bad date", cf, header + `"1","2099/02/30","SECRET","-1234","B","a","b","","0","id"` + "\n", "line 2"},
		{"missing field", cf, header + `"1","2099/01/20","SECRET","-1234"` + "\n", "line 2"},
		{"missing column", cf, strings.Replace(header, `,"振替"`, "", 1), "振替"},
		{"column twice", cf, strings.Replace(header, "\n", `,"金額（円）"`+"\n", 1) +
			`"1","2099/01/20","SECRET","-1234","B","a","b","","0","id","0"` + "\n", "金額（円）"},
		{"asset total overflows", "mf_asset_history_2099-01_2099-03-31.csv", quote(assetHeader) +
			`"2099/03/31","0","9223372036854775807","9223372036854775807","2","0","0","0","0"` + "\n", "line 2"},
		{"empty file", cf, "", "empty"},
		{"unknown file name", "other.csv", header, "file name"},
		{"no such month", "mf_cf_2099-13.csv", header, "file name"},
		{"asset total", "mf_asset_history_2099-01_2099-03-31.csv",
			quote(assetHeader) + `"2099/03/31","1234","1","0","0","0","0","0","0"` + "\n", "line 2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data, err := japanese.ShiftJIS.NewEncoder().String(c.data)
			if err != nil {
				t.Fatal(err)
			}
			_, err = New().Parse(strings.NewReader(data), c.file)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v, want one with %q", err, c.want)
			}
			for _, secret := range []string{"SECRET", "1234", "12.34", "2099/0"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error repeats a value from the file: %v", err)
				}
			}
		})
	}
}

func quote(header []string) string { return `"` + strings.Join(header, `","`) + "\"\n" }
