package importer

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/japanese"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
)

// lines is a plugin for made-up files: every line is the name of a shop. The
// line "BAD" cannot be read, "ODD" gives a warning.
type lines struct{ whileRead func() }

func (lines) Info() pluginkit.Info { return pluginkit.Info{ID: "lines"} }

func (lines) Detect(name string, head []byte) bool { return strings.HasSuffix(name, ".txt") }

func (p lines) Parse(r io.Reader, name string) (*pluginkit.Result, error) {
	if p.whileRead != nil {
		p.whileRead()
	}
	data, err := io.ReadAll(r)
	res := &pluginkit.Result{}
	for i, shop := range strings.Fields(string(data)) {
		if shop == "BAD" { // a careless plugin: its text has contents of the file
			return nil, fmt.Errorf("line %d: SECRET SHOP, 98765", i+1)
		}
		if shop == "ODD" {
			res.Warnings = append(res.Warnings, pluginkit.Warning{Line: i + 1, Message: "SECRET SHOP"})
			continue
		}
		res.Transactions = append(res.Transactions, pluginkit.Transaction{Line: i + 1, AccountRef: "A",
			Date:   pluginkit.Date{Year: 2026, Month: 11, Day: 1},
			Amount: pluginkit.Money{Minor: -100, Currency: "JPY"}, Description: shop})
	}
	return res, err
}

func newStore(t *testing.T) (*store.Store, Options) {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, config.FileName), `{
		"accounts": [{"id": "a", "name": "Example Card", "kind": "card", "currency": "JPY"}],
		"account_refs": [{"plugin": "lines", "ref": "A", "account": "a"}]}`)
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, Options{Plugins: []pluginkit.Plugin{lines{}}}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func inbox(t *testing.T, s *store.Store, o Options) []FileReport {
	t.Helper()
	reports, err := Inbox(s, o)
	if err != nil {
		t.Fatal(err)
	}
	return reports
}

func shops(t *testing.T, s *store.Store) string {
	t.Helper()
	txs, err := s.Transactions()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tx := range txs {
		out = append(out, tx.Description)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

const meHeader = `"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"` + "\n"

func sjis(t *testing.T, text string) string {
	t.Helper()
	out, err := japanese.ShiftJIS.NewEncoder().String(text)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// kv looks for ME files between everything else that is in the inbox. A broken one
// must not be passed over, because it can be the file of the cutover period.
func TestMEFilesInTheInbox(t *testing.T) {
	s, _ := newStore(t)
	find := InboxMEFile(s)
	november := pluginkit.Period{Year: 2026, Month: 11}
	inbox := filepath.Join(s.Dir(), inboxDir)
	if err := os.RemoveAll(inbox); err != nil {
		t.Fatal(err)
	}
	if f, err := find(november); f != nil || err != nil {
		t.Errorf("no inbox: %+v, %v", f, err)
	}
	if err := os.MkdirAll(filepath.Join(inbox, "mf_cf_2026-11.csv.folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(inbox, "card.csv"), "x")
	write(t, filepath.Join(inbox, ".mf_cf_2026-11.csv"), "x")
	write(t, filepath.Join(inbox, "mf_cf_2026-10.csv"), sjis(t, meHeader))
	if f, err := find(november); f != nil || err != nil {
		t.Errorf("other files: %+v, %v", f, err)
	}
	write(t, filepath.Join(inbox, "mf_cf_2026-11.csv"), sjis(t, meHeader))
	if f, err := find(november); err != nil || f == nil || f.Name != "mf_cf_2026-11.csv" || f.Result == nil {
		t.Errorf("%+v, %v", f, err)
	}
	write(t, filepath.Join(inbox, "mf_cf_2026-10.csv"), sjis(t, meHeader+`"1","SECRET","","","","","","","",""`+"\n"))
	if f, err := find(november); f != nil || err == nil || !strings.Contains(err.Error(), "mf_cf_2026-10.csv") || !strings.Contains(err.Error(), "line 2") ||
		strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), s.Dir()) {
		t.Errorf("broken file: %+v, %v", f, err)
	}
}

func mustReport(t *testing.T, s *store.Store, path string, o Options) FileReport {
	t.Helper()
	reports, err := Files(s, []string{path}, o)
	if err != nil || len(reports) != 1 {
		t.Fatalf("%+v, %v", reports, err)
	}
	return reports[0]
}

// While kv reads the first file, a second one with its name arrives, and a third
// one while kv puts the second one back. No file is lost or renamed.
func TestThreeFilesWithOneName(t *testing.T) {
	s, o := newStore(t)
	path := filepath.Join(s.Dir(), inboxDir, "card.txt")
	write(t, path, "ONE")
	f, err := read(path)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := importFile(s, f, o); err != nil || r.Status != Imported {
		t.Fatalf("%+v, %v", r, err)
	}
	// The second file is aside, and the third one has the name in the inbox.
	aside := filepath.Join(s.Dir(), asideDir, "1", "card.txt")
	write(t, aside, "TWO")
	write(t, path, "THREE")
	waiting, err := remove(s.Dir(), aside, f)
	if err != nil || waiting != filepath.Join(asideDir, "1", "card.txt") {
		t.Fatalf("waiting: %q, %v", waiting, err)
	}
	if r := inbox(t, s, o); len(r) != 2 {
		t.Errorf("%d reports, want 2", len(r))
	}
	if got := shops(t, s); got != "ONE THREE TWO" {
		t.Errorf("stored: %s", got)
	}
	left, _ := filepath.Glob(filepath.Join(s.Dir(), "*", "*", "card.txt"))
	if len(left) != 3 { // the archive
		t.Errorf("files: %v", left)
	}
}

// A refused file that was left aside goes back to where the user looks for it.
func TestRefusedFileGoesBackToTheInbox(t *testing.T) {
	s, o := newStore(t)
	aside := filepath.Join(s.Dir(), asideDir, "1", "card.txt")
	write(t, aside, "BAD")
	o.DryRun = true
	inbox(t, s, o)
	if _, err := os.Stat(aside); err != nil {
		t.Errorf("a dry run moved the file: %v", err)
	}
	o.DryRun = false
	if r := inbox(t, s, o); len(r) != 1 || r[0].Status != Refused {
		t.Errorf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(s.Dir(), inboxDir, "card.txt")); err != nil {
		t.Error(err)
	}
}

// Another kv takes the file while this one reads it.
func TestFileIsGoneAfterReading(t *testing.T) {
	s, o := newStore(t)
	path := filepath.Join(s.Dir(), inboxDir, "card.txt")
	write(t, path, "ONE")
	o.Plugins = []pluginkit.Plugin{lines{whileRead: func() { os.Remove(path) }}}
	if r := inbox(t, s, o); len(r) != 1 || r[0].Status != Imported {
		t.Errorf("%+v", r)
	}
}

// Hidden files and folders are left alone. A link is not followed, but reported:
// the user thinks that the file is there.
func TestInboxTakesFilesOnly(t *testing.T) {
	s, o := newStore(t)
	dir := filepath.Join(s.Dir(), inboxDir)
	write(t, filepath.Join(dir, ".card.txt"), "HIDDEN")
	write(t, filepath.Join(dir, "folder", "card.txt"), "INSIDE")
	outside := filepath.Join(t.TempDir(), "card.txt")
	write(t, outside, "OUTSIDE")
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if r := inbox(t, s, o); len(r) != 1 || r[0].File != "link.txt" || r[0].Status != Refused {
		t.Errorf("%+v", r)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error(err)
	}
}

// Half an archive file from an earlier crash is replaced.
func TestBrokenArchiveIsRepaired(t *testing.T) {
	s, o := newStore(t)
	path := filepath.Join(s.Dir(), inboxDir, "card.txt")
	write(t, path, "ONE TWO")
	f, err := read(path)
	if err != nil {
		t.Fatal(err)
	}
	archived := filepath.Join(s.Dir(), archiveDir, f.sha256(), "card.txt")
	write(t, archived, "ONE")
	inbox(t, s, o)
	if got, err := os.ReadFile(archived); err != nil || string(got) != "ONE TWO" {
		t.Errorf("archive: %q, %v", got, err)
	}
}

func TestMissingFile(t *testing.T) {
	s, o := newStore(t)
	r := mustReport(t, s, filepath.Join(t.TempDir(), "private", "gone.txt"), o)
	if r.Status != Refused || r.File != "gone.txt" || strings.Contains(r.Reason, "private") {
		t.Errorf("%+v", r)
	}
}

// What a plugin writes can have contents of the file. It is kept apart, so that
// it is shown to a person only.
func TestTextFromPlugins(t *testing.T) {
	s, o := newStore(t)
	dir := t.TempDir()
	for name, want := range map[string]Status{"BAD": Refused, "ODD": Imported} {
		path := filepath.Join(dir, name+".txt")
		write(t, path, "ONE\n"+name)
		r := mustReport(t, s, path, o)
		open := r.Reason + strings.Join(r.Warnings, " ")
		if r.Status != want || !strings.Contains(open, "line 2") || strings.Contains(open, "SECRET") {
			t.Errorf("%s: %+v", name, r)
		}
		if !strings.Contains(strings.Join(r.FromPlugin, " "), "SECRET SHOP") {
			t.Errorf("%s: the text of the plugin is lost: %+v", name, r)
		}
	}
}

// Only one kv works in the inbox at a time. Otherwise one could remove a file
// that the other one has just moved to the same place.
func TestOneInboxRunAtATime(t *testing.T) {
	s, o := newStore(t)
	write(t, filepath.Join(s.Dir(), inboxDir, "card.txt"), "ONE")
	done := make(chan int, 1)
	o.Plugins = []pluginkit.Plugin{lines{whileRead: func() {
		go func() {
			reports, err := Inbox(s, Options{Plugins: []pluginkit.Plugin{lines{}}})
			if err != nil {
				t.Error(err)
			}
			done <- len(reports)
		}()
		select {
		case <-done:
			t.Error("the second run did not wait")
			done <- 0
		case <-time.After(200 * time.Millisecond):
		}
	}}}
	inbox(t, s, o)
	if n := <-done; n != 0 {
		t.Errorf("the second run has %d reports, want none", n)
	}
}

// The time belongs to the file that was read, also if another one has its name now.
func TestTimeOfTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "card.txt")
	write(t, path, "ONE")
	old := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	write(t, path+".new", "TWO")
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	got, err := readFrom(f)
	if err != nil || string(got.data) != "ONE" || !got.time.Equal(old) || got.name != "card.txt" {
		t.Errorf("%s %v %s, %v", got.name, got.time, got.data, err)
	}
}
