package m1

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/japanese"

	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins/mfme"
)

// All values below are made up. Money Forward ME writes CP932, LF line
// ends, every field quoted, newest row first.
const mfHeader = `"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"`

var transferID = strings.Repeat("aB3_-", 8) + "xyz" // 43 characters

var mfRows = []string{
	`"1","2099/01/20","EXAMPLE STORE","-1234","Example Card","食費","食料品","","0","AbCdEfGhIjKlMnOpQrStUv"`,
	`"0","2099/01/15","カード引き落とし","-50000","Example Bank","現金・カード","カード引き落とし","","1","` + transferID + `"`,
	`"1","2099/01/10","店, ""引用"" と` + "\n" + `改行","0","Example Card","未分類","未分類","メモ","0","ZyXwVuTsRqPoNmLkJiHgFe"`,
	`"1","2099/01/05","","3000","Example Bank","収入","給与","","0","QqQqQqQqQqQqQqQqQqQqQq"`,
}

const assetHeader = `"日付","合計（円）","預金・現金（円）","株式(現物)（円）","投資信託（円）","暗号資産（円）","不動産（円）","年金（円）","ポイント（円）"`

func cp932(t *testing.T, lines ...string) []byte {
	t.Helper()
	b, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(strings.Join(lines, "\n") + "\n"))
	if err != nil {
		t.Fatalf("encoding fixture: %v", err)
	}
	return b
}

func parse(t *testing.T, name string, data []byte) (*pluginkit.Result, error) {
	t.Helper()
	return mfme.New().Parse(bytes.NewReader(data), name)
}

func boolp(p *bool) string {
	switch {
	case p == nil:
		return "nil"
	case *p:
		return "true"
	}
	return "false"
}

func TestMFMEDetect(t *testing.T) {
	p := mfme.New()
	if p.Info().ID != "mf_me" {
		t.Errorf("ID = %q, want mf_me", p.Info().ID)
	}
	if !p.Detect("mf_cf_2099-01.csv", cp932(t, mfHeader)) {
		t.Error("ME transaction file not detected")
	}
	if !p.Detect("mf_asset_history_2099-01_2099-03-31.csv", cp932(t, assetHeader)) {
		t.Error("ME asset history file not detected")
	}
	if p.Detect("other.csv", cp932(t, mfHeader)) {
		t.Error("other.csv detected as ME")
	}
}

func TestMFMETransactions(t *testing.T) {
	r := val(parse(t, "mf_cf_2099-01.csv", cp932(t, append([]string{mfHeader}, mfRows...)...))).ok(t)
	if r.SourcePeriod == nil || *r.SourcePeriod != label(2099, time.January) {
		t.Errorf("SourcePeriod = %v, want 2099-01", r.SourcePeriod)
	}
	if len(r.Transactions) != 4 {
		t.Fatalf("got %d transactions, want 4", len(r.Transactions))
	}
	tx := r.Transactions

	a := tx[0]
	if a.Line != 2 || a.AccountRef != "Example Card" || a.Date != day(2099, time.January, 20) ||
		a.Amount != (pluginkit.Money{Minor: -1234, Currency: "JPY"}) || a.Description != "EXAMPLE STORE" ||
		a.ExternalID != "AbCdEfGhIjKlMnOpQrStUv" || a.Hints.Category != "食費/食料品" ||
		boolp(a.Hints.IncludeInTotals) != "true" || boolp(a.Hints.IsTransfer) != "false" {
		t.Errorf("row 1 = %+v (IncludeInTotals %s, IsTransfer %s)", a, boolp(a.Hints.IncludeInTotals), boolp(a.Hints.IsTransfer))
	}

	b := tx[1]
	if b.Line != 3 || b.ExternalID != transferID || boolp(b.Hints.IsTransfer) != "true" || boolp(b.Hints.IncludeInTotals) != "false" {
		t.Errorf("row 2 = %+v (IncludeInTotals %s, IsTransfer %s)", b, boolp(b.Hints.IncludeInTotals), boolp(b.Hints.IsTransfer))
	}

	c := tx[2]
	if c.Line != 4 || c.Description != "店, \"引用\" と\n改行" || c.Amount != (pluginkit.Money{Minor: 0, Currency: "JPY"}) || c.Memo != "メモ" {
		t.Errorf("row 3 = %+v", c)
	}

	d := tx[3]
	if d.Line != 6 || d.Description != "" || d.Amount != (pluginkit.Money{Minor: 3000, Currency: "JPY"}) {
		t.Errorf("row 4 = %+v", d)
	}
}

func TestMFMEHeaderOnly(t *testing.T) {
	r := val(parse(t, "mf_cf_2099-02.csv", cp932(t, mfHeader))).ok(t)
	if len(r.Transactions) != 0 {
		t.Errorf("got %d transactions, want 0", len(r.Transactions))
	}
}

// A byte that is not CP932 stops the import; it is never replaced.
func TestMFMEBadBytes(t *testing.T) {
	data := cp932(t, append([]string{mfHeader}, mfRows...)...)
	data = bytes.Replace(data, []byte("EXAMPLE STORE"), []byte("EXAMPLE \xffSTORE"), 1)
	_, err := parse(t, "mf_cf_2099-01.csv", data)
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("error = %v, want one that mentions line 2", err)
	}
}

func TestMFMEAssetHistory(t *testing.T) {
	data := cp932(t, assetHeader, `"2099/03/31","2800","1000","500","400","300","0","500","100"`)
	r := val(parse(t, "mf_asset_history_2099-01_2099-03-31.csv", data)).ok(t)
	if len(r.Transactions) != 0 {
		t.Errorf("got %d transactions, want 0", len(r.Transactions))
	}
	want := []pluginkit.AssetClassTotal{
		{Line: 2, Date: day(2099, time.March, 31), Class: "deposit_cash", AmountJPY: 1000},
		{Line: 2, Date: day(2099, time.March, 31), Class: "stock", AmountJPY: 500},
		{Line: 2, Date: day(2099, time.March, 31), Class: "fund", AmountJPY: 400},
		{Line: 2, Date: day(2099, time.March, 31), Class: "crypto", AmountJPY: 300},
		{Line: 2, Date: day(2099, time.March, 31), Class: "real_estate", AmountJPY: 0},
		{Line: 2, Date: day(2099, time.March, 31), Class: "pension", AmountJPY: 500},
		{Line: 2, Date: day(2099, time.March, 31), Class: "points", AmountJPY: 100},
	}
	if len(r.Assets) != len(want) {
		t.Fatalf("got %d asset totals, want %d: %+v", len(r.Assets), len(want), r.Assets)
	}
	for i := range want {
		if r.Assets[i] != want[i] {
			t.Errorf("asset %d = %+v, want %+v", i, r.Assets[i], want[i])
		}
	}
}

// If the total disagrees with its parts, the plugin does not pick one.
func TestMFMEAssetTotalMismatch(t *testing.T) {
	data := cp932(t, assetHeader, `"2099/03/31","2801","1000","500","400","300","0","500","100"`)
	_, err := parse(t, "mf_asset_history_2099-01_2099-03-31.csv", data)
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("error = %v, want one that mentions line 2", err)
	}
}
