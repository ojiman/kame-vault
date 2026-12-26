package m2import

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/cli"
	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/importer"
)

// An account ref that was used stays where it is. Otherwise the same rows would
// come in again under another account.
func TestUsedAccountRefIsFixed(t *testing.T) {
	const refA = `{"plugin": "test_card", "ref": "CARD-A", "account": "card_a"},`
	const refB = `{"plugin": "test_card", "ref": "CARD-B", "account": "card_b"}`

	w := newWorld(t)
	w.load("card.csv", buy(1, 500, "EXAMPLE STORE")) // uses CARD-A only

	if err := w.reopen(strings.Replace(defaultConfig, refB, strings.Replace(refB, "card_b", "card_a", 1), 1)); err != nil {
		t.Errorf("an unused ref cannot be moved: %v", err)
	}
	for name, changed := range map[string]string{
		"moved":   strings.Replace(defaultConfig, refA, strings.Replace(refA, "card_a", "card_b", 1), 1),
		"removed": strings.Replace(defaultConfig, refA, "", 1),
	} {
		if err := w.reopen(changed); err == nil {
			t.Errorf("%s: kv started with a used ref changed", name)
		}
		if err := w.reopen(defaultConfig); err != nil {
			t.Fatalf("%s: kv does not start with the old settings: %v", name, err)
		}
		w.wantRows("card_a 2026-11-01 -500 JPY EXAMPLE STORE")
	}
}

// Periods are calculated again when their settings change.
func TestPeriodSettingsChange(t *testing.T) {
	w := newWorld(t)
	w.load("card.csv", buy(24, 500, "EXAMPLE STORE"), buy(25, 800, "EXAMPLE CAFE"))
	periods := func() (out []string) {
		txs, err := w.store.Transactions()
		if err != nil {
			t.Fatal(err)
		}
		for _, tx := range txs {
			out = append(out, tx.Period.String())
		}
		return out
	}
	if got := strings.Join(periods(), " "); got != "2026-11 2026-11" {
		t.Errorf("periods from the 1st: %s", got)
	}
	payday := strings.Replace(defaultConfig, `{"start_day": 1, "shift": "none"}`,
		`{"start_day": 25, "shift": "previous_business_day"}`, 1)
	if err := w.reopen(payday); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(periods(), " "); got != "2026-11 2026-12" {
		t.Errorf("periods from the 25th: %s", got)
	}
}

// Without an exchange rate there is no yen amount, and the report says so.
func TestForeignMoney(t *testing.T) {
	w := newWorld(t)
	r := w.load("card.csv", "CARD-A,2026-11-01,-1250,USD,EXAMPLE STORE,,", buy(2, 800, "EXAMPLE CAFE"))
	want(t, r, importer.Imported, 2, 0, 0)
	if r.NotConverted != 1 {
		t.Errorf("not converted: %d, want 1", r.NotConverted)
	}
	txs, err := w.store.Transactions()
	if err != nil || len(txs) != 2 {
		t.Fatalf("transactions: %d, %v", len(txs), err)
	}
	if txs[0].AmountJPY != nil {
		t.Errorf("12.50 USD became %d yen without a rate", *txs[0].AmountJPY)
	}
	if txs[1].AmountJPY == nil || *txs[1].AmountJPY != -800 {
		t.Error("a yen amount is not its own yen amount")
	}
}

// An account with Money Forward ME history takes no other source while no
// cutover is set, because the same purchases could come in twice. One such row refuses the whole file.
func TestMEAccountWithoutCutover(t *testing.T) {
	w := newWorld(t)
	me := strings.Replace(defaultConfig, `"account_refs": [`, `"account_refs": [
    {"plugin": "mf_me", "ref": "Example Card B", "account": "card_b"},`, 1)
	if err := w.reopen(me); err != nil {
		t.Fatal(err)
	}
	r := w.load("card_1.csv", buy(1, 500, "EXAMPLE STORE"), "CARD-B,2026-11-02,-600,JPY,EXAMPLE STORE,,")
	want(t, r, importer.Refused, 0, 0, 0)
	if !strings.Contains(r.Reason, "cutover") {
		t.Errorf("reason %q does not say that the cutover is missing", r.Reason)
	}
	w.wantRows()
	want(t, w.load("card_2.csv", buy(1, 500, "EXAMPLE STORE")), importer.Imported, 1, 0, 0)
}

// kv does not start with a kv.json that it does not fully understand.
func TestBadConfig(t *testing.T) {
	newWorld(t) // the default one is good
	for name, text := range map[string]string{
		"not JSON":             `{`,
		"unknown key":          strings.Replace(defaultConfig, `"period"`, `"perlod"`, 1),
		"ref without account":  strings.Replace(defaultConfig, `"account": "card_b"`, `"account": "card_c"`, 1),
		"one ref, two entries": strings.Replace(defaultConfig, `"ref": "CARD-B"`, `"ref": "CARD-A"`, 1),
		"one ID, two accounts": strings.ReplaceAll(defaultConfig, `"card_b"`, `"card_a"`),
		"unknown kind":         strings.Replace(defaultConfig, `"kind": "card"`, `"kind": "cards"`, 1),
		"start day 31":         strings.Replace(defaultConfig, `"start_day": 1`, `"start_day": 31`, 1),
		"unknown shift":        strings.Replace(defaultConfig, `"shift": "none"`, `"shift": "previous"`, 1),
	} {
		if text == defaultConfig {
			t.Fatalf("%s: the test changes nothing", name)
		}
		w := &world{t: t, dir: t.TempDir()}
		w.write(w.dir+"/kv.json", text)
		if _, err := config.Load(w.dir); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Only a person at a terminal gives files or decides about rows. The inbox works
// without one. The report shows counts, never amounts or shops.
func TestCommandLine(t *testing.T) {
	w := newWorld(t)
	kv := func(terminal bool, args ...string) (int, string) {
		var out bytes.Buffer
		code := cli.Run(args, cli.Env{DataDir: w.dir, Terminal: terminal, Plugins: w.options.Plugins, Stdout: &out, Stderr: &out})
		// Folder names of a test have random digits.
		return code, strings.NewReplacer(w.downloads, "", w.dir, "").Replace(out.String())
	}
	noContents := func(command, out string) {
		t.Helper()
		for _, secret := range []string{"98765", "98,765", "SECRET"} {
			if strings.Contains(out, secret) {
				t.Errorf("%s shows contents: %s", command, out)
			}
		}
	}
	refused := func(args ...string) {
		t.Helper()
		command := "kv " + args[0] + " without a terminal"
		code, out := kv(false, args...)
		if code == 0 {
			t.Errorf("%s worked", command)
		}
		noContents(command, out)
	}
	path := w.download("card_1.csv", buy(3, 98765, "SECRET SHOP"))
	refused("import", path)
	w.wantRows()

	w.putInInbox("card_0.csv", buy(3, 98765, "SECRET SHOP"))
	code, out := kv(false, "import", "--inbox")
	if code != 0 {
		t.Errorf("kv import --inbox: exit code %d: %s", code, out)
	}
	w.wantRows("card_a 2026-11-03 -98765 JPY SECRET SHOP")
	noContents("kv import --inbox", out)

	next := w.download("card_2.csv", buy(3, 98765, "SECRET SHOP"), buy(4, 700, "EXAMPLE STORE"))
	code, out = kv(true, "import", next)
	if code != 0 {
		t.Errorf("kv import: exit code %d: %s", code, out)
	}
	noContents("kv import", out)
	m := w.matched()
	if len(m) != 1 {
		t.Fatalf("%d matched rows, want 1", len(m))
	}
	row := fmt.Sprintf("%d:%d", m[0].Batch, m[0].Line)

	// The row exists, so only the missing terminal can be the reason to refuse.
	before := w.rows()
	refused("matched", "list")
	refused("matched", "add", row)
	w.wantRows(before...)

	// The user decides, so here the contents are shown.
	if code, out := kv(true, "matched", "list"); code != 0 || !strings.Contains(out, "SECRET SHOP") || !strings.Contains(out, row) {
		t.Errorf("kv matched list: exit code %d: %s", code, out)
	}
	if code, out := kv(true, "matched", "add", row); code != 0 {
		t.Errorf("kv matched add: exit code %d: %s", code, out)
	}
	w.wantRows(
		"card_a 2026-11-03 -98765 JPY SECRET SHOP",
		"card_a 2026-11-03 -98765 JPY SECRET SHOP",
		"card_a 2026-11-04 -700 JPY EXAMPLE STORE",
	)

	bad := w.download("card_3.csv", "SECRET SHOP,98765")
	code, out = kv(true, "import", bad)
	if code == 0 {
		t.Error("exit code 0 although a file was refused")
	}
	noContents("a refused import", out)
	if code, _ := kv(true, "no-such-command"); code == 0 {
		t.Error("exit code 0 for an unknown command")
	}
}
