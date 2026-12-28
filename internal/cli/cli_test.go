package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
)

func TestFormatMoney(t *testing.T) {
	for want, m := range map[string]pluginkit.Money{
		"0 JPY":                          {Minor: 0, Currency: "JPY"},
		"-500 JPY":                       {Minor: -500, Currency: "JPY"},
		"1,234,567 JPY":                  {Minor: 1234567, Currency: "JPY"},
		"-123,456 JPY":                   {Minor: -123456, Currency: "JPY"},
		"-0.05 USD":                      {Minor: -5, Currency: "USD"},
		"12,345.60 USD":                  {Minor: 1234560, Currency: "USD"},
		"-9,223,372,036,854,775,808 JPY": {Minor: -1 << 63, Currency: "JPY"},
	} {
		if got, err := formatMoney(m); err != nil || got != want {
			t.Errorf("got %q, %v, want %q", got, err, want)
		}
	}
}

// A file could try to control the terminal, or to hide what a line says.
func TestClean(t *testing.T) {
	if got := clean("A\x1b[2J\r\nB\u202eC"); got != "A [2J  B C" {
		t.Errorf("%q", got)
	}
}

func TestReport(t *testing.T) {
	var out bytes.Buffer
	printReport(&out, importer.FileReport{File: "card.csv", Status: importer.Imported, Batch: 7, Inserted: 1,
		AlreadyStored: 2, Different: 2, DifferentLines: []int{4, 9}, NotConverted: 1, Warnings: []string{"line 3: skipped"}, FromPlugin: []string{"SECRET"}}, false, true)
	for _, want := range []string{"batch 7", "1 new", "2 already stored", "Lines: 4 9", "1 in foreign money", "note: line 3", "SECRET"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q is missing in:\n%s", want, out.String())
		}
	}
}

// Text from a plugin can have contents of the file.
func TestReportWithoutAPerson(t *testing.T) {
	for _, status := range []importer.Status{importer.Refused, importer.Imported} {
		var out bytes.Buffer
		printReport(&out, importer.FileReport{File: "card.csv", Status: status, FromPlugin: []string{"SECRET"}}, false, false)
		if strings.Contains(out.String(), "SECRET") {
			t.Errorf("status %d: %s", status, out.String())
		}
	}
}

// The ID of an account is for the user only. The missing days are for everybody.
func TestReportOfGaps(t *testing.T) {
	day := pluginkit.Date{Year: 2026, Month: 11, Day: 25}
	r := importer.FileReport{File: "card.csv", Status: importer.Imported, Unchecked: []string{"my_card"},
		Gaps: []store.Gap{{Account: "my_card", Days: pluginkit.DateRange{From: day, To: day.AddDays(2)}}}}
	for _, person := range []bool{true, false} {
		var out bytes.Buffer
		printReport(&out, r, false, person)
		if !strings.Contains(out.String(), "2026-11-25 to 2026-11-27") || !strings.Contains(out.String(), "do not say which days") ||
			strings.Contains(out.String(), "my_card") != person {
			t.Errorf("person %t: %s", person, out.String())
		}
	}
}

func TestArguments(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kv.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args string
		code int
		out  string
	}{
		{"", 0, "kv import"},
		{"help", 0, "kv import"},
		{"config check", 0, "fine"},
		{"import --inbox", 0, "empty"},
		{"import --inbox --dry-run", 0, "empty"},
		{"import missing.csv --dry-run", 1, "missing.csv: REFUSED"},
		{"import", 2, "Give files"},
		{"import --inbox x.csv", 2, "--inbox takes no files"},
		{"import --inbox --again", 2, "--inbox takes no files"},
		{"import x.csv --no-such-flag", 2, "no-such-flag"},
		{"matched", 2, "unknown command"},
		{"matched list x", 2, "number"},
		{"matched add 1", 2, "<batch>:<line>"},
		{"matched add 1:2", 1, "no matched row 1:2"},
		{"review", 0, "Every row"},
		{"review --al", 2, "unknown command"},
		{"categorize x 食費", 2, "first number"},
		{"categorize 1 食費", 1, "no such transaction"},
		{"categorize 1 外食", 1, "食費/外食"},
	} {
		var out bytes.Buffer
		code := Run(strings.Fields(c.args), Env{DataDir: dir, Terminal: true, Stdout: &out, Stderr: &out})
		if code != c.code || !strings.Contains(out.String(), c.out) {
			t.Errorf("kv %s: exit code %d, want %d with %q:\n%s", c.args, code, c.code, c.out, out.String())
		}
	}

	var out bytes.Buffer
	if code := Run([]string{"config", "check"}, Env{Terminal: false, DataDir: dir, Stdout: &out, Stderr: &out}); code != 1 {
		t.Errorf("config check without a terminal: exit code %d", code)
	}
	out.Reset()
	if code := Run([]string{"config", "check"}, Env{Terminal: true, Stdout: &out, Stderr: &out}); code != 1 || !strings.Contains(out.String(), "KV_DATA_DIR") {
		t.Errorf("no data folder: exit code %d, %s", code, out.String())
	}
}

// kv categorize 1 "$c" with an empty variable must not remove anything.
func TestCategorizeWithAnEmptyName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kv.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := Run([]string{"categorize", "1", ""}, Env{DataDir: dir, Terminal: true, Stdout: &out, Stderr: &out})
	if code != 2 || !strings.Contains(out.String(), "write none") {
		t.Errorf("exit code %d\n%s", code, out.String())
	}
}
