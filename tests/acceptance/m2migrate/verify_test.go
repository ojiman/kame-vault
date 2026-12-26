package m2migrate

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/cli"
	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/migrate"
)

var history = assetFile(assets{"2026-10-31", 1000, 500}, assets{"2026-11-30", 1100, 600})

// folder is a folder with export files.
func (w *world) folder(files ...file) string {
	w.t.Helper()
	dir := w.t.TempDir()
	for _, f := range files {
		w.writeAt(dir, f, exported)
	}
	return dir
}

// verify returns the results by period. The asset history has the name "".
func (w *world) verify(files ...file) map[string]migrate.PeriodResult {
	w.t.Helper()
	results, err := migrate.Verify(w.store, w.folder(files...))
	if err != nil {
		w.t.Fatalf("verify: %v", err)
	}
	out := map[string]migrate.PeriodResult{}
	for _, r := range results {
		out[r.Period] = r
	}
	return out
}

// afterMigration has everything stored, with the cutover 2026-11.
func afterMigration(t *testing.T) *world {
	t.Helper()
	w := newWorld(t, with("2026-11"))
	w.putInInbox(november)
	w.confirm()
	w.mustLoad(october, november, december, history, newCard)
	return w
}

// The database has exactly what the export has, up to the cutover. December and
// the card file are not compared.
func TestVerify(t *testing.T) {
	w := afterMigration(t)
	same := func(when string) {
		t.Helper()
		got := w.verify(october, november, december, history)
		if len(got) != 3 {
			t.Errorf("%s: %d results, want October, November, and the asset history: %+v", when, len(got), got)
		}
		for _, period := range []string{"2026-10", "2026-11", ""} {
			if r, ok := got[period]; !ok || !r.Same() {
				t.Errorf("%s: period %q: %+v", when, period, r)
			}
		}
	}
	same("after the migration")

	// What the user or a rule decides later does not make a correct migration wrong.
	txs, err := w.store.Transactions()
	if err != nil || len(txs) == 0 {
		t.Fatalf("%d transactions, %v", len(txs), err)
	}
	for _, tx := range txs {
		if err := w.store.SetIncludeInTotals(tx.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	same("after rows were left out of totals")

	// There are no rules yet (M3), so the test does what a rule will do.
	db, err := sql.Open("sqlite", filepath.Join(w.dir, "kv.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE transactions SET is_transfer = 1"); err != nil {
		t.Fatal(err)
	}
	same("after rows were marked as transfers")
}

// The user can compare before there is a cutover. Then every period counts.
func TestVerifyBeforeTheCutover(t *testing.T) {
	w := newWorld(t, with(""))
	w.mustLoad(october, november, december)
	got := w.verify(october, november, december)
	for _, period := range []string{"2026-10", "2026-11", "2026-12"} {
		if r, ok := got[period]; !ok || !r.Same() {
			t.Errorf("period %q: %+v", period, r)
		}
	}
}

// Every kind of difference is found, also when the sums are equal.
func TestVerifyFindsDifferences(t *testing.T) {
	w := afterMigration(t)
	changed := func(change func(rows []meRow) []meRow) file { return meFile("2026-11", change(novemberRows())...) }
	for name, c := range map[string]struct {
		november                file
		missing, extra, changed int
	}{
		"a row is missing": {changed(func(r []meRow) []meRow {
			return append(r, meRow{date: "2026-11-01", yen: 0, text: "NOTHING", id: "n4"})
		}), 1, 0, 0},
		"a row is extra": {changed(func(r []meRow) []meRow { return r[1:] }), 0, 1, 0},
		"an amount":      {changed(func(r []meRow) []meRow { r[0].yen--; return r }), 0, 0, 1},
		"two amounts, same sum": {changed(func(r []meRow) []meRow {
			r[0].yen--
			r[1].yen++
			return r
		}), 0, 0, 2},
		"a date":                    {changed(func(r []meRow) []meRow { r[0].date = "2026-10-24"; return r }), 0, 0, 1},
		"an account":                {changed(func(r []meRow) []meRow { r[0].account = "Example Bank"; return r }), 0, 0, 1},
		"in totals":                 {changed(func(r []meRow) []meRow { r[0].out = true; return r }), 0, 0, 1},
		"transfer":                  {changed(func(r []meRow) []meRow { r[0].transfer = true; return r }), 0, 0, 1},
		"another ID, same contents": {changed(func(r []meRow) []meRow { r[0].id = "n9"; return r }), 1, 1, 0},
	} {
		got := w.verify(october, c.november, history)
		if want := (migrate.PeriodResult{Period: "2026-11", Missing: c.missing, Extra: c.extra, Changed: c.changed}); got["2026-11"] != want {
			t.Errorf("%s: %+v, want %+v", name, got["2026-11"], want)
		}
		if !got["2026-10"].Same() || !got[""].Same() {
			t.Errorf("%s: other parts differ too: %+v", name, got)
		}
	}

	// A whole file is not there.
	if r := w.verify(october, history)["2026-11"]; r.Extra != 3 {
		t.Errorf("no file for November: %+v, want 3 extra rows", r)
	}
	if r := w.verify(october, november)[""]; r.Same() {
		t.Error("no asset history in the folder, but no difference")
	}

	// One class on a day after the cutover. The asset history has no other source.
	otherFund := assetFile(assets{"2026-10-31", 1000, 500}, assets{"2026-11-30", 1100, 601})
	if r := w.verify(october, november, otherFund)[""]; r.Changed != 1 || r.Missing != 0 || r.Extra != 0 {
		t.Errorf("one other fund total: %+v, want 1 changed", r)
	}
}

// Two empty sides are equal, but that proves nothing.
func TestVerifyNothing(t *testing.T) {
	w := newWorld(t, with(""))
	if _, err := migrate.Verify(w.store, w.folder()); err == nil {
		t.Error("an empty folder passed")
	}
	if _, err := migrate.Verify(w.store, filepath.Join(w.dir, "no such folder")); err == nil {
		t.Error("a folder that does not exist passed")
	}
	// One side is enough for a comparison.
	if r := w.verify(october)["2026-10"]; r.Missing != 1 || r.Extra != 0 || r.Changed != 0 {
		t.Errorf("nothing is stored: %+v, want 1 missing", r)
	}
}

// Asset totals: one value for each day and class. The first import wins.
func TestAssetHistory(t *testing.T) {
	w := newWorld(t, with(""))
	want(t, w.load(history), 14, 0, 0, 0) // 2 days with 7 classes
	longer := assetFile(assets{"2026-10-31", 1000, 500}, assets{"2026-11-30", 1111, 600}, assets{"2026-12-01", 1200, 700})
	r := w.load(longer)
	want(t, r, 7, 13, 1, 0)
	if len(r.DifferentLines) != 1 || r.DifferentLines[0] != 3 {
		t.Errorf("different lines %v, want [3]", r.DifferentLines)
	}

	totals, err := w.store.AssetTotals()
	if err != nil || len(totals) != 21 {
		t.Fatalf("%d totals, want 21: %v", len(totals), err)
	}
	sums := map[string]int64{}
	for _, a := range totals {
		if a.Class == "deposit_cash" {
			sums[a.Date.String()] = a.AmountJPY
		}
	}
	if sums["2026-10-31"] != 1000 || sums["2026-11-30"] != 1100 || sums["2026-12-01"] != 1200 {
		t.Errorf("deposits: %v", sums)
	}
	if r := w.verify(longer)[""]; r.Changed != 1 || r.Missing != 0 || r.Extra != 0 {
		t.Errorf("verify with the other value: %+v, want 1 changed", r)
	}
}

// Asset totals belong to no account, so they need no confirmed cutover.
func TestAssetHistoryWithoutConfirmation(t *testing.T) {
	w := newWorld(t, with("2026-11"))
	if r := w.load(history); r.Status != importer.Imported {
		t.Errorf("refused: %s", r.Reason)
	}
}

// Both commands are for a person. Verify says only how many rows differ, so the
// user can show the output to others.
func TestMigrationCommands(t *testing.T) {
	row := func(id string, yen int) meRow {
		return meRow{date: "2026-11-01", yen: yen, text: "SECRET SHOP", id: id}
	}
	secret := meFile("2026-11", row("s1", -98765), row("s2", -98765), row("s3", -98765), row("s4", -98765))
	edited := meFile("2026-11", row("s1", -87654), row("s5", -87654), row("s6", -87654))
	w := newWorld(t, with("2026-11"))
	kv := func(terminal bool, args ...string) (int, string) {
		var out bytes.Buffer
		code := cli.Run(args, cli.Env{DataDir: w.dir, Terminal: terminal, Plugins: w.options.Plugins, Stdout: &out, Stderr: &out})
		return code, out.String()
	}
	good, bad := w.folder(secret), w.folder(edited)

	w.putInInbox(secret)
	if code, _ := kv(false, "migrate", "confirm"); code == 0 {
		t.Error("kv migrate confirm worked without a terminal")
	}
	wantRefused(t, w.load(newCard), "kv migrate confirm") // still not confirmed
	code, out := kv(true, "migrate", "confirm")
	if code != 0 || !strings.Contains(out, "2026-11-25") || !strings.Contains(out, secret.name) {
		t.Errorf("kv migrate confirm: exit code %d: %s", code, out)
	}
	if code, out := kv(false, "import", "--inbox"); code != 0 {
		t.Errorf("kv import --inbox: exit code %d: %s", code, out)
	}

	if code, _ := kv(false, "verify", "mf_me", good); code == 0 {
		t.Error("kv verify worked without a terminal")
	}
	if code, out := kv(true, "verify", "mf_me", good); code != 0 || !strings.Contains(out, "2026-11") {
		t.Errorf("kv verify: exit code %d: %s", code, out)
	}
	code, out = kv(true, "verify", "mf_me", bad)
	if code == 0 || !strings.Contains(out, "2026-11") {
		t.Errorf("kv verify with a difference: exit code %d: %s", code, out)
	}
	for _, difference := range []string{"2 missing", "3 extra", "1 changed"} {
		if !hasWords(out, difference) {
			t.Errorf("kv verify does not say %q: %s", difference, out)
		}
	}
	for _, private := range []string{"98765", "98,765", "87654", "87,654", "SECRET", "Example Card", "card_a", "2026-11-01", bad} {
		if strings.Contains(out, private) {
			t.Errorf("kv verify shows %q: %s", private, out)
		}
	}
}
