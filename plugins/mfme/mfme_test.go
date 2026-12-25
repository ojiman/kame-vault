package mfme

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

var update = flag.Bool("update", false, "rewrite the .golden files")

func TestGolden(t *testing.T) {
	files, err := filepath.Glob("testdata/*.csv")
	if err != nil || len(files) == 0 {
		t.Fatalf("no testdata: %v", err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !New().Detect(filepath.Base(file), data) {
			t.Errorf("%s: not detected", file)
		}
		r, err := New().Parse(bytes.NewReader(data), filepath.Base(file))
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		got, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, '\n')
		golden := strings.TrimSuffix(file, ".csv") + ".golden"
		if *update {
			if err := os.WriteFile(golden, got, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Error(err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: result differs from %s:\n%s", file, golden, got)
		}
	}
}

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

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) {
	return 0, &os.PathError{Op: "read", Path: "/private/EXAMPLE-PRIVATE.csv", Err: os.ErrPermission}
}

// A failed read must not carry the path of the user's file.
func TestReadErrorHidesPath(t *testing.T) {
	_, err := New().Parse(brokenReader{}, "mf_cf_2099-01.csv")
	if err == nil || strings.Contains(err.Error(), "PRIVATE") {
		t.Errorf("error = %v, want one without the path", err)
	}
}

func quote(header []string) string { return `"` + strings.Join(header, `","`) + "\"\n" }
