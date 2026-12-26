package importer

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins/mfme"
)

// lines is a plugin for made-up files: every line is the name of a shop. The
// line "BAD" cannot be read.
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
		if shop == "BAD" {
			return nil, errors.New("line 1: cannot be read")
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

// Only until the migration rules exist (M2, PR C).
func TestMEFilesAreRefusedForNow(t *testing.T) {
	s, o := newStore(t)
	o.Plugins = []pluginkit.Plugin{mfme.New()}
	path := filepath.Join(t.TempDir(), "mf_cf_2026-11.csv")
	write(t, path, "x")
	for _, id := range []string{"", "mf_me"} {
		o.PluginID = id
		reports, err := Files(s, []string{path}, o)
		if err != nil || len(reports) != 1 || reports[0].Status != Refused {
			t.Errorf("plugin %q: %+v, %v", id, reports, err)
		}
	}
	if !strings.Contains(mustReport(t, s, path, o).Reason, "yet") {
		t.Error("the reason does not say that it is only for now")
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
	if r := inbox(t, s, o); len(r) != 0 {
		t.Errorf("%+v", r)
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
