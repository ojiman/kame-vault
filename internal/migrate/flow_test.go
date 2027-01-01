package migrate_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/japanese"

	"github.com/ojiman/kame-vault/internal/cli"
	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/migrate"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins/mfme"
)

const (
	header   = `"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"` + "\n"
	november = "mf_cf_2026-11.csv"
)

func row(date, account, id string) string {
	return `"1","` + date + `","EXAMPLE STORE","-500","` + account + `","食費","食料品","","0","` + id + `"` + "\n"
}

// put writes an ME file from 1 December into a folder.
func put(t *testing.T, folder, name, text string) string {
	t.Helper()
	data, err := japanese.ShiftJIS.NewEncoder().String(text)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, name)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, err := range []error{os.MkdirAll(folder, 0o700), os.WriteFile(path, []byte(data), 0o600), os.Chtimes(path, at, at)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// open writes kv.json and opens the store. The cutover date is 2026-11-25.
func open(t *testing.T, dir, shift, cutover string) *store.Store {
	t.Helper()
	text := `{"accounts": [{"id": "a", "name": "A", "kind": "card", "currency": "JPY"}],
		"account_refs": [{"plugin": "mf_me", "ref": "Example Card", "account": "a"}],
		"migration": {"me_period": {"start_day": 25, "shift": "` + shift + `"}, "cutover": "` + cutover + `"}}`
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

var options = importer.Options{Plugins: []pluginkit.Plugin{mfme.New()}}

func load(t *testing.T, s *store.Store, path string) importer.FileReport {
	t.Helper()
	reports, err := importer.Files(s, []string{path}, options)
	if err != nil || len(reports) != 1 {
		t.Fatalf("%+v, %v", reports, err)
	}
	return reports[0]
}

// Two equal purchases without an ID would look like one in a comparison.
func TestRowsWithoutID(t *testing.T) {
	s, folder := open(t, t.TempDir(), "none", ""), t.TempDir()
	path := put(t, folder, november, header+row("2026/11/10", "Example Card", ""))
	if r := load(t, s, path); r.Status != importer.Refused {
		t.Errorf("imported: %+v", r)
	}
	if _, err := migrate.Verify(s, folder); err == nil {
		t.Error("compared")
	}
}

// A file that is meant to be an ME file is never passed over. The older version
// that is imported already must not be confirmed instead, and a comparison must
// not pass without the file.
func TestBrokenMEFile(t *testing.T) {
	good := header + row("2026/11/10", "Example Card", "n1")
	for name, c := range map[string]struct{ file, text string }{
		"broken header":     {november, strings.Replace(good, "振替", "振", 1)},
		"empty":             {november, ""},
		"second download":   {"mf_cf_2026-11 (1).csv", good},
		"other upper case":  {"MF_CF_2026-11.CSV", good},
		"other name":        {"november.csv", good},
		"asset history too": {"mf_asset_history_x.csv", "broken"},
		"other columns":     {november, strings.NewReplacer(`"メモ","振替","ID"`, `"振替","メモ","ID"`, `"","0","n1"`, `"0","","n1"`).Replace(good)},
	} {
		dir := t.TempDir()
		s := open(t, dir, "none", "")
		if r := load(t, s, put(t, t.TempDir(), november, good)); r.Status != importer.Imported {
			t.Fatalf("%+v", r)
		}
		s.Close()
		s = open(t, dir, "none", "2026-11")
		path := put(t, filepath.Join(dir, "inbox"), c.file, c.text)
		if got, err := migrate.Confirm(s); err == nil || !strings.Contains(err.Error(), c.file) {
			t.Errorf("%s: confirmed %+v, %v", name, got, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if _, err := migrate.Confirm(s); err != nil {
			t.Errorf("%s: without the broken file: %v", name, err)
		}

		folder := t.TempDir()
		put(t, folder, "mf_cf_2026-10.csv", header)
		put(t, folder, c.file, c.text)
		if r, err := migrate.Verify(s, folder); err == nil {
			t.Errorf("%s: compared: %+v", name, r)
		}
	}
}

// The file imported last has another date than the stored row, and only this date
// does not fit the ME period rule.
func TestConfirmReadsTheArchivedFile(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, "previous_business_day", "") // 2026-11 starts on 23 October
	for _, date := range []string{"2026/10/25", "2026/10/23"} {
		if r := load(t, s, put(t, t.TempDir(), november, header+row(date, "Example Card", "n1"))); r.Status != importer.Imported {
			t.Fatalf("%+v", r)
		}
	}
	s.Close()
	s = open(t, dir, "none", "2026-11") // 2026-11 starts on 25 October
	if _, err := migrate.Confirm(s); err == nil || !strings.Contains(err.Error(), "1 rows") {
		t.Errorf("%v", err)
	}
	s.Close()

	s = open(t, dir, "previous_business_day", "2026-11")
	if _, err := migrate.Confirm(s); err != nil {
		t.Error(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "raw")); err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Confirm(s); err == nil || !strings.Contains(err.Error(), "archived copy") {
		t.Errorf("without the archive: %v", err)
	}
}

// After the confirmation, a copy from before the cutover takes the place of the file.
func TestEarlyCopyAfterTheConfirmation(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, "none", "2026-11")
	path := put(t, filepath.Join(dir, "inbox"), november, header+row("2026/11/10", "Example Card", "n1"))
	if _, err := migrate.Confirm(s); err != nil {
		t.Fatal(err)
	}
	october := put(t, t.TempDir(), "mf_cf_2026-10.csv", header)
	early := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, early, early); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{october, path} {
		if r := load(t, s, p); r.Status != importer.Refused || !strings.Contains(r.Reason, "is from before 20") ||
			!strings.Contains(r.PublicReason, "is from before the cutover date") || strings.Contains(r.PublicReason, "20") {
			t.Errorf("%s: %+v", filepath.Base(p), r)
		}
	}
}

// Without a terminal, nobody knows who reads the output.
func TestNamesAreForAPersonOnly(t *testing.T) {
	dir := t.TempDir()
	open(t, dir, "none", "").Close()
	kv := func(terminal bool) string {
		var out bytes.Buffer
		if cli.Run([]string{"import", "--inbox"}, cli.Env{DataDir: dir, Terminal: terminal, Plugins: options.Plugins, Stdout: &out, Stderr: &out}) == 0 {
			t.Error("exit code 0")
		}
		return out.String()
	}
	put(t, filepath.Join(dir, "inbox"), november, header+row("2026/11/10", "SECRET BANK", "n1"))
	if out := kv(true); !strings.Contains(out, "SECRET BANK") {
		t.Errorf("a person does not see which account is missing: %s", out)
	}
	if out := kv(false); strings.Contains(out, "SECRET") || !strings.Contains(out, "1 accounts are not in kv.json") {
		t.Errorf("without a terminal: %s", out)
	}
	if err := os.Remove(filepath.Join(dir, config.FileName)); err != nil {
		t.Fatal(err)
	}
	if out := kv(true); !strings.Contains(out, dir) {
		t.Errorf("a person does not see which file is missing: %s", out)
	}
	if out := kv(false); strings.Contains(out, dir) || !strings.Contains(out, "at a terminal") {
		t.Errorf("without a terminal: %s", out)
	}
}

// What can be confirmed is what the inbox import takes. A link is not, and it is
// reported, so the month does not go missing without a word.
func TestLinkInTheInbox(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, "none", "2026-11")
	inbox := filepath.Join(dir, "inbox")
	put(t, inbox, "mf_cf_2026-10.csv", header)
	real := put(t, t.TempDir(), november, header+row("2026/11/10", "Example Card", "n1"))
	if err := os.Symlink(real, filepath.Join(inbox, november)); err != nil {
		t.Fatal(err)
	}
	if c, err := migrate.Confirm(s); err == nil {
		t.Errorf("confirmed: %+v", c)
	}
	reports, err := importer.Inbox(s, options)
	if err != nil || len(reports) != 2 {
		t.Fatalf("%+v, %v", reports, err)
	}
	for _, r := range reports {
		if r.Status != importer.Refused {
			t.Errorf("%+v", r)
		}
	}
	if _, err := os.Stat(real); err != nil {
		t.Errorf("the file behind the link: %v", err)
	}
}

// A link is refused without reading all of the file behind it, whatever its name is.
func TestLinkToALargeFile(t *testing.T) {
	const size = 256 << 20
	large := put(t, t.TempDir(), "large", header)
	if err := os.Truncate(large, size); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{november, "other.csv"} {
		folder := t.TempDir()
		if err := os.Symlink(large, filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := importer.MEFiles(folder)
		runtime.ReadMemStats(&after)
		if err == nil || !strings.Contains(err.Error(), "link") {
			t.Errorf("%s: %v", name, err)
		}
		if used := after.TotalAlloc - before.TotalAlloc; used > size/8 {
			t.Errorf("%s: %d bytes of memory", name, used)
		}
	}
}

// The reason why one file is refused can be another file. Its name is for a person.
func TestReasonsWithTheNameOfAnotherFile(t *testing.T) {
	early := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	for name, change := range map[string]func(inbox string) (other string){
		"broken": func(inbox string) string {
			put(t, inbox, "mf_cf_2026-11_SECRET BANK.csv", "broken")
			return "SECRET BANK"
		},
		"too early": func(inbox string) string {
			if err := os.Chtimes(filepath.Join(inbox, november), early, early); err != nil {
				t.Fatal(err)
			}
			return november
		},
	} {
		dir := t.TempDir()
		s := open(t, dir, "none", "2026-11")
		inbox := filepath.Join(dir, "inbox")
		put(t, inbox, november, header)
		if _, err := migrate.Confirm(s); err != nil {
			t.Fatal(err)
		}
		other := change(inbox)
		r := load(t, s, put(t, t.TempDir(), "mf_cf_2026-10.csv", header))
		if r.Status != importer.Refused || !strings.Contains(r.Reason, other) || r.PublicReason == "" || strings.Contains(r.PublicReason, other) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}
