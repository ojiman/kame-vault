package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"

	"github.com/ojiman/kame-vault/plugins"
)

// kv transfer says what it remembers and what it changes, also in the cases that
// tests/acceptance/m6bank does not have.
func TestTransferSaysWhatIsTrue(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if code := Run(args, Env{DataDir: dir, Terminal: true, Plugins: plugins.All(), Stdin: strings.NewReader("y\n"), Stdout: &out, Stderr: &out}); code != 0 {
			t.Fatalf("kv %q: exit code %d\n%s", args, code, out.String())
		}
		return out.String()
	}
	bank := func(rows string) {
		t.Helper()
		text, err := japanese.ShiftJIS.NewEncoder().String(`"取引日","摘要","参考情報","通貨","預入額","引出額","差引残高"` + "\r\n" + rows)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "bank.csv"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		run("import", filepath.Join(dir, "bank.csv"))
	}
	if err := os.WriteFile(filepath.Join(dir, "kv.json"), []byte(`{"accounts": [{"id": "bank", "name": "Example", "kind": "bank", "currency": "JPY"}],
		"account_refs": [{"plugin": "sony_bank", "ref": "ordinary", "account": "bank"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bank(`"2027年1月5日","SEND","","JPY","","30.000000","970.000000"` + "\r\n")

	// kv still marks later rows, so it has to say so, although no row has the mark.
	run("transfer", "1")
	if out := run("transfer", "1", "--off", "--only"); strings.Contains(out, "count in totals") {
		t.Errorf("the row can be left out of totals by the user:\n%s", out)
	}
	if out := run("transfer"); !strings.Contains(out, "SEND") || !strings.Contains(out, "(0 rows marked)") {
		t.Errorf("kv does not say what it remembers:\n%s", out)
	}
	bank(`"2027年1月6日","SEND","","JPY","","50.000000","920.000000"` + "\r\n")
	if out := run("transfer"); !strings.Contains(out, "2027-01-06") || !strings.Contains(out, "(1 rows marked)") {
		t.Errorf("the next row has the mark:\n%s", out)
	}
	run("transfer", "1", "--off")
	if out := run("transfer"); strings.Contains(out, "SEND") {
		t.Errorf("kv remembers nothing now:\n%s", out)
	}
}
