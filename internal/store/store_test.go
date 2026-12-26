package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/period"
	"github.com/ojiman/kame-vault/pluginkit"
)

func testConfig(t *testing.T, refs ...config.AccountRef) *config.Config {
	t.Helper()
	rule, err := period.NewRule(1, period.ShiftNone, period.DefaultCalendar())
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Period: rule, AccountRefs: refs}
	for _, id := range []string{"a", "b"} {
		cfg.Accounts = append(cfg.Accounts, config.Account{ID: id, Name: id, Kind: "card", Currency: "JPY"})
	}
	return cfg
}

var refA = config.AccountRef{Plugin: "test", Ref: "A", Account: "a"}

func open(t *testing.T, dir string, cfg *config.Config) *Store {
	t.Helper()
	s, err := Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func buy(line int, text string) pluginkit.Transaction {
	return pluginkit.Transaction{Line: line, AccountRef: "A", Date: pluginkit.Date{Year: 2026, Month: 11, Day: 1},
		Amount: pluginkit.Money{Minor: -500, Currency: "JPY"}, Description: text}
}

func load(s *Store, sha string, rows ...pluginkit.Transaction) (ImportResult, error) {
	return s.Import(ImportFile{PluginID: "test", Name: sha + ".csv", SHA256: sha, Time: time.Now(),
		Result: &pluginkit.Result{Transactions: rows}}, func() error { return nil })
}

func count(t *testing.T, s *Store, table string) (n int) {
	t.Helper()
	if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestNormalize(t *testing.T) {
	for _, c := range [][2]string{
		{" EXAMPLE　STORE\u00a0", "EXAMPLESTORE"},
		{"ＥＸＡＭＰＬＥ－１", "EXAMPLE-1"},
		{"ｶﾞｿﾘﾝ ﾊﾟｰｸ", "ガソリンパーク"},
		{"①", "①"},
		{"㈱", "㈱"},
		{"Ⅷ", "Ⅷ"},
		{"\ufa19戸", "\ufa19戸"}, // an old form of 神 is another character
		{"ﾞ", "\u3099"},
	} {
		if got := normalize(c[0]); got != c[1] {
			t.Errorf("%q: got %q, want %q", c[0], got, c[1])
		}
	}
}

// The critical moment of two imports at once: the first one has counted the
// stored rows and not committed yet. The second one must not count before that.
func TestSecondImportWaitsForTheFirst(t *testing.T) {
	dir := t.TempDir()
	first, second := open(t, dir, testConfig(t, refA)), open(t, dir, testConfig(t, refA))
	done := make(chan error, 1)
	var res ImportResult
	_, err := first.Import(ImportFile{PluginID: "test", Name: "1", SHA256: "1",
		Result: &pluginkit.Result{Transactions: []pluginkit.Transaction{buy(2, "X")}}}, func() error {
		go func() {
			var err error
			res, err = load(second, "2", buy(2, "X"), buy(3, "Y"))
			done <- err
		}()
		select {
		case <-done:
			t.Error("the second import did not wait")
			done <- nil
		case <-time.After(200 * time.Millisecond):
		}
		return nil
	})
	if err := errors.Join(err, <-done); err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 1 || res.AlreadyStored != 1 {
		t.Errorf("second import: %+v, want 1 new and 1 stored", res)
	}
}

func TestNothingIsStoredWhenTheArchiveFails(t *testing.T) {
	s := open(t, t.TempDir(), testConfig(t, refA))
	broken := errors.New("disk full")
	f := ImportFile{PluginID: "test", Name: "1", SHA256: "1", Result: &pluginkit.Result{Transactions: []pluginkit.Transaction{buy(2, "X")}}}
	if _, err := s.Import(f, func() error { return broken }); !errors.Is(err, broken) {
		t.Errorf("error: %v", err)
	}
	if n := count(t, s, "transactions") + count(t, s, "import_batches"); n != 0 {
		t.Errorf("%d rows stored", n)
	}
	if res, err := load(s, "1", buy(2, "X")); err != nil || res.Inserted != 1 {
		t.Errorf("next try: %+v, %v", res, err)
	}
}

func TestRefusedRows(t *testing.T) {
	s := open(t, t.TempDir(), testConfig(t, refA))
	wrong := func(change func(*pluginkit.Transaction)) pluginkit.Transaction {
		r := buy(3, "SECRET")
		change(&r)
		return r
	}
	for name, r := range map[string]pluginkit.Transaction{
		"same line":        wrong(func(r *pluginkit.Transaction) { r.Line = 2 }),
		"line 0":           wrong(func(r *pluginkit.Transaction) { r.Line = 0 }),
		"no such date":     wrong(func(r *pluginkit.Transaction) { r.Date.Day = 31 }),
		"after calendar":   wrong(func(r *pluginkit.Transaction) { r.Date.Year = 2099 }),
		"unknown currency": wrong(func(r *pluginkit.Transaction) { r.Amount.Currency = "SECRET" }),
	} {
		_, err := load(s, "1", buy(2, "X"), r)
		text := fmt.Sprint(err)
		if !errors.As(err, &Refusal{}) || !strings.Contains(text, "line") ||
			strings.Contains(text, "SECRET") || strings.Contains(text, "2099") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := count(t, s, "transactions") + count(t, s, "import_batches"); n != 0 {
		t.Errorf("%d rows stored", n)
	}
}

// A file that does not say if a row counts agrees with one that says it counts.
func TestSilentFileDoesNotDisagree(t *testing.T) {
	s := open(t, t.TempDir(), testConfig(t, refA))
	yes, no := true, false
	says := buy(2, "X")
	says.Hints = pluginkit.Hints{IncludeInTotals: &yes, IsTransfer: &no}
	if _, err := load(s, "1", buy(2, "X")); err != nil {
		t.Fatal(err)
	}
	if res, err := load(s, "2", says); err != nil || res.AlreadyStored != 1 {
		t.Errorf("%+v, %v", res, err)
	}
}

func TestSettingsThatDoNotFit(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, testConfig(t, refA))
	if _, err := load(s, "1", buy(2, "X")); err != nil {
		t.Fatal(err)
	}
	s.Close()

	gone := testConfig(t)
	gone.Accounts = gone.Accounts[1:]
	me := testConfig(t, refA, config.AccountRef{Plugin: "mf_me", Ref: "Example Card", Account: "a"})
	for name, cfg := range map[string]*config.Config{"account with rows is gone": gone, "account with rows gets ME history": me} {
		if s, err := Open(dir, cfg); err == nil {
			s.Close()
			t.Errorf("%s: accepted", name)
		}
	}

	// Refused settings leave nothing behind. An account without rows may go.
	fewer := testConfig(t, refA)
	fewer.Accounts = fewer.Accounts[:1]
	s = open(t, dir, fewer)
	if n, refs := count(t, s, "accounts"), count(t, s, "account_refs"); n != 1 || refs != 1 {
		t.Errorf("%d accounts and %d refs, want 1 and 1", n, refs)
	}
}

func TestNewerDatabase(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, testConfig(t))
	if _, err := s.db.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err := Open(dir, testConfig(t)); err == nil {
		s.Close()
		t.Error("a database from a newer kv was opened")
	}
}

// Letters that mean something in a URL, and a database that others could read.
func TestFolderNameAndMode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my data?#%20&家計")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s := open(t, dir, testConfig(t, refA))
	if _, err := load(s, "1", buy(2, "X")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil || info.Size() == 0 && !walExists(dir) || info.Mode().Perm() != 0o600 {
		t.Errorf("database: %v, %v", info, err)
	}
	var on int
	if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&on); err != nil || on != 1 {
		t.Errorf("foreign keys: %d, %v", on, err)
	}
}

func walExists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, FileName+"-wal"))
	return err == nil
}

// The first and last day also count rows that were stored before: the gap
// warning of the migration needs what the file covers.
func TestDaysOfEachFile(t *testing.T) {
	s := open(t, t.TempDir(), testConfig(t, refA))
	later := buy(3, "Y")
	later.Date.Day = 5
	if _, err := load(s, "1", buy(2, "X")); err != nil {
		t.Fatal(err)
	}
	res, err := load(s, "2", later, buy(2, "X"))
	if err != nil {
		t.Fatal(err)
	}
	var first, last string
	err = s.db.QueryRow("SELECT first_date, last_date FROM batch_accounts WHERE batch_id = ? AND account_id = 'a'", res.Batch).Scan(&first, &last)
	if err != nil || first != "2026-11-01" || last != "2026-11-05" {
		t.Errorf("%s to %s, %v", first, last, err)
	}
}

func TestAddMatchedKeepsTheRule(t *testing.T) {
	s := open(t, t.TempDir(), testConfig(t, refA))
	if _, err := load(s, "1", buy(2, "X")); err != nil {
		t.Fatal(err)
	}
	res, err := load(s, "2", buy(2, "X"))
	if err != nil {
		t.Fatal(err)
	}
	// Another kv took over a changed kv.json in the meantime.
	if err := s.inTx(func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO account_refs (plugin_id, ref, account_id) VALUES ('mf_me', 'Example Card', 'a')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMatched(res.Batch, 2); err == nil {
		t.Error("a row was added to an account with ME history")
	}
	if n := count(t, s, "transactions"); n != 1 {
		t.Errorf("%d transactions, want 1", n)
	}
}

// A plugin gives every row an ID, or no row. Otherwise kv could not see that a
// row with an ID is the one it stored without.
func TestRowsWithAndWithoutID(t *testing.T) {
	plain, withID := buy(2, "X"), buy(3, "X")
	withID.ExternalID = "id-1"
	for name, files := range map[string][2][]pluginkit.Transaction{
		"ID comes later": {{plain}, {withID}},
		"ID goes away":   {{withID}, {plain}},
		"one file":       {{}, {plain, withID}},
	} {
		s := open(t, t.TempDir(), testConfig(t, refA))
		if _, err := load(s, "1", files[0]...); err != nil {
			t.Fatal(err)
		}
		if _, err := load(s, "2", files[1]...); !errors.As(err, &Refusal{}) || !strings.Contains(err.Error(), "ID") {
			t.Errorf("%s: %v", name, err)
		}
		if n := count(t, s, "transactions"); n != len(files[0]) {
			t.Errorf("%s: %d transactions, want %d", name, n, len(files[0]))
		}
	}
}

// Another kv took over a changed kv.json. This one still has the old settings,
// for example other periods, so it must not store anything.
func TestSettingsChangedByAnotherKV(t *testing.T) {
	dir := t.TempDir()
	old, changed := testConfig(t, refA), testConfig(t, refA)
	old.Fingerprint, changed.Fingerprint = "old", "new"
	first := open(t, dir, old)
	if _, err := load(first, "1", buy(2, "X")); err != nil {
		t.Fatal(err)
	}
	res, err := load(first, "2", buy(2, "X"))
	if err != nil {
		t.Fatal(err)
	}
	open(t, dir, changed)
	if _, err := load(first, "3", buy(2, "Y")); err == nil || errors.As(err, &Refusal{}) || !strings.Contains(err.Error(), "kv.json") {
		t.Errorf("import: %v", err)
	}
	if err := first.AddMatched(res.Batch, 2); err == nil {
		t.Error("a row was added with old settings")
	}
	if n := count(t, first, "transactions"); n != 1 {
		t.Errorf("%d transactions, want 1", n)
	}
}

// A plugin was fixed and now says that a line does not count. The report says it
// is different, but the line is not offered again: the file has it only once.
func TestOneLineIsOfferedOnce(t *testing.T) {
	s := open(t, t.TempDir(), testConfig(t, refA))
	if _, err := load(s, "1", buy(2, "X")); err != nil {
		t.Fatal(err)
	}
	no := false
	out := buy(2, "X")
	out.Hints.IncludeInTotals = &no
	res, err := s.Import(ImportFile{PluginID: "test", Name: "1", SHA256: "1", Again: true,
		Result: &pluginkit.Result{Transactions: []pluginkit.Transaction{out}}}, func() error { return nil })
	if err != nil || res.Different != 1 {
		t.Errorf("%+v, %v", res, err)
	}
	if n := count(t, s, "matched_rows"); n != 0 {
		t.Errorf("%d matched rows, want none", n)
	}
}

// This kv read kv.json, then the user moved a ref and another kv took that over.
// The old settings must not come back when this kv opens the database.
func TestOldSettingsDoNotComeBack(t *testing.T) {
	dir := t.TempDir()
	settings := func(account string) *config.Config {
		text := `{"accounts": [
			{"id": "a", "name": "A", "kind": "card", "currency": "JPY"},
			{"id": "b", "name": "B", "kind": "card", "currency": "JPY"}],
			"account_refs": [{"plugin": "test", "ref": "A", "account": "` + account + `"}]}`
		if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	old := settings("a")
	current := open(t, dir, settings("b"))
	if s, err := Open(dir, old); err == nil {
		s.Close()
		t.Error("old settings were taken over")
	}
	if _, err := load(current, "1", buy(2, "X")); err != nil {
		t.Fatal(err)
	}
	txs, err := current.Transactions()
	if err != nil || len(txs) != 1 || txs[0].Account != "b" {
		t.Errorf("%+v, %v", txs, err)
	}
}
