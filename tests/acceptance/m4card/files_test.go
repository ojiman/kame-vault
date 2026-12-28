package m4card

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins"
	"github.com/ojiman/kame-vault/plugins/smbccard"
)

// The two examples in docs/plugins/smbc_card.md, for 2027-01.
var (
	earlyLines = []string{
		"2026/12/5,EXAMPLE STORE,ご本人,1回払い,,'27/01,1234,1234,,,,,",
		"2026/12/4,EXAMPLE SHOP,ご家族,1回払い,,'27/01,1500,,,10.00,USD,150.0000,12/05",
		"2026/11/28,カフェ　テスト,ご家族,1回払い,,'27/01,500,500,,,,,",
	}
	finalLines = []string{
		"EXAMPLE TARO,1234-56**-****-****,EXAMPLE CARD",
		"2026/12/05,EXAMPLE STORE,1234,１,１,1234,",
		"2026/12/04,EXAMPLE SHOP,1500,１,１,1500,EXAMPLE REMARK",
		"EXAMPLE TARO,6543-21**-****-****,EXAMPLE CARD 2",
		"2026/12/03,EXAMPLE TOLL,300,１,１,300,",
		",,,,,3034",
		"EXAMPLE HANAKO,1234-56**-****-****,EXAMPLE CARD",
		"2026/11/28,カフェ　テスト,500,１,１,500,",
		",,,,,500",
		",,,,,3534,",
	}
)

func parse(t *testing.T, f file) *pluginkit.Result {
	t.Helper()
	r, err := smbccard.New().Parse(strings.NewReader(f.text), f.name)
	if err != nil {
		t.Fatalf("%s: %v", f.name, err)
	}
	return r
}

// check compares every purchase: line, date, shop, yen, memo.
func check(t *testing.T, r *pluginkit.Result, final bool, want ...string) {
	t.Helper()
	if s := r.Statement; s == nil || s.Month.String() != "2027-01" || s.Final != final {
		t.Errorf("statement %+v, want 2027-01, final %t", s, final)
	}
	var got []string
	for _, x := range r.Transactions {
		if x.AccountRef != "vpass" || x.Amount.Currency != "JPY" || x.ExternalID != "" || x.Hints != (pluginkit.Hints{}) {
			t.Errorf("line %d: %+v", x.Line, x)
		}
		got = append(got, fmt.Sprintf("%d | %s | %s | %d | %s", x.Line, x.Date, x.Description, x.Amount.Minor, x.Memo))
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if len(r.Assets) > 0 || r.SourcePeriod != nil || r.Coverage != nil || len(r.Warnings) > 0 {
		t.Errorf("the plugin says more than the file does: %+v", r)
	}
}

// A purchase is money out, in the yen that the card company charges, also for a
// purchase in foreign money.
func TestBeforeTheChargesAreFinal(t *testing.T) {
	check(t, parse(t, raw("202701.csv", earlyLines...)), false,
		"1 | 2026-12-05 | EXAMPLE STORE | -1234 | ご本人",
		"2 | 2026-12-04 | EXAMPLE SHOP | -1500 | ご家族 10.00 USD 150.0000 12/05",
		"3 | 2026-11-28 | カフェ　テスト | -500 | ご家族")
}

// The memo starts with the holder of the block. A subtotal can be for two blocks.
func TestFinalFile(t *testing.T) {
	check(t, parse(t, raw("202701.csv", finalLines...)), true,
		"2 | 2026-12-05 | EXAMPLE STORE | -1234 | EXAMPLE TARO",
		"3 | 2026-12-04 | EXAMPLE SHOP | -1500 | EXAMPLE TARO EXAMPLE REMARK",
		"5 | 2026-12-03 | EXAMPLE TOLL | -300 | EXAMPLE TARO",
		"8 | 2026-11-28 | カフェ　テスト | -500 | EXAMPLE HANAKO")
}

// The payment month comes from the file name. A browser can add something to it.
func TestFileNames(t *testing.T) {
	for _, lines := range [][]string{earlyLines, finalLines} {
		for _, name := range []string{"202701.csv", "202701 (1).csv", "202701-before.csv"} {
			if s := parse(t, raw(name, lines...)).Statement; s == nil || s.Month.String() != "2027-01" {
				t.Errorf("%s: statement %+v", name, s)
			}
		}
		for _, name := range []string{"202713.csv", "202700.csv", "2027011.csv", "2027-01.csv", "27-01.csv", "card.csv", ".csv", "202701.txt"} {
			f := raw(name, lines...)
			newWorld(t).refuse(f)
			if _, err := smbccard.New().Parse(strings.NewReader(f.text), name); err == nil || !strings.Contains(err.Error(), "file name") {
				t.Errorf("%s: the plugin does not say that it is the file name: %v", name, err)
			}
		}
	}
	// The lines are for January.
	newWorld(t).refuse(raw("202702.csv", earlyLines...))
}

// kv finds the right plugin without help, for big files too, and says so for a card
// file that it cannot read. No card file is taken for an ME file, or the other way
// round.
func TestWhichPlugin(t *testing.T) {
	var many []buy
	for i := range 300 {
		many = append(many, buy{"12-05", fmt.Sprintf("カフェ　テスト%d", i), 500})
	}
	for want, files := range map[string][]file{
		"smbc_card": {raw("202701.csv", earlyLines...), raw("202701.csv", finalLines...), early("2027-01", many...), final("2027-01", many...)},
		"mf_me":     {meFile("2026-11"), meFile("2026-11", many...)},
	} {
		for _, f := range files {
			for _, p := range plugins.All() {
				id := p.Info().ID
				if got := p.Detect(f.name, []byte(f.text[:min(len(f.text), 4096)])); got != (id == want) {
					t.Errorf("%s with %d bytes: %s says %t", f.name, len(f.text), id, got)
				}
			}
		}
	}
	w := newWorld(t)
	w.load(early("2027-01", many...))
	if n := len(w.rows()); n != 300 {
		t.Errorf("%d rows, want 300", n)
	}
	if r := w.try(file{"other.csv", "a,b,c\r\n1,2,3\r\n"}); r.Status != importer.Refused {
		t.Errorf("a file of nobody was taken: %+v", r)
	}
}

// Everything that is not in the format document stops the whole file. kv names the
// line, and repeats nothing from the file.
func TestUnexpectedLines(t *testing.T) {
	// change replaces one line, or removes it if there is no new text.
	change := func(lines []string, line int, text ...string) []string {
		return slices.Replace(slices.Clone(lines), line-1, line, text...)
	}
	const refund = "2026/12/05,SECRET,-1234,１,１,-1234,"
	for name, c := range map[string]struct {
		lines []string
		line  int // 0 if the problem is not in one line
	}{
		"early: other way of payment":     {change(earlyLines, 1, "2026/12/5,SECRET,ご本人,分割払い,,'27/01,1234,1234,,,,,"), 1},
		"early: no way of payment":        {change(earlyLines, 1, "2026/12/5,SECRET,ご本人,,,'27/01,1234,1234,,,,,"), 1},
		"early: field 5 is filled":        {change(earlyLines, 1, "2026/12/5,SECRET,ご本人,1回払い,2,'27/01,1234,1234,,,,,"), 1},
		"early: other month in one line":  {change(earlyLines, 2, "2026/12/5,SECRET,ご本人,1回払い,,'27/02,1234,1234,,,,,"), 2},
		"early: no month":                 {change(earlyLines, 2, "2026/12/5,SECRET,ご本人,1回払い,,,1234,1234,,,,,"), 2},
		"early: two amounts":              {change(earlyLines, 1, "2026/12/5,SECRET,ご本人,1回払い,,'27/01,1234,1235,,,,,"), 1},
		"early: amount only once":         {change(earlyLines, 1, "2026/12/5,SECRET,ご本人,1回払い,,'27/01,1234,,,,,,"), 1},
		"early: field 9 is filled":        {change(earlyLines, 1, "2026/12/5,SECRET,ご本人,1回払い,,'27/01,1234,1234,1,,,,"), 1},
		"early: foreign without a rate":   {change(earlyLines, 2, "2026/12/4,SECRET,ご家族,1回払い,,'27/01,1234,,,10.00,USD,,12/05"), 2},
		"early: only a currency":          {change(earlyLines, 2, "2026/12/4,SECRET,ご家族,1回払い,,'27/01,1234,1234,,,USD,,"), 2},
		"early: foreign, two yen amounts": {change(earlyLines, 2, "2026/12/4,SECRET,ご家族,1回払い,,'27/01,1234,1235,,10.00,USD,150.0000,12/05"), 2},
		"early: refund":                   {change(earlyLines, 1, "2026/12/5,SECRET,ご本人,1回払い,,'27/01,-1234,-1234,,,,,"), 1},
		"early: no amount":                {change(earlyLines, 1, "2026/12/5,SECRET,ご本人,1回払い,,'27/01,,,,,,,"), 1},
		"early: not a number":             {change(earlyLines, 1, "2026/12/5,SECRET,ご本人,1回払い,,'27/01,12.34,12.34,,,,,"), 1},
		"early: no such day":              {change(earlyLines, 1, "2026/11/31,SECRET,ご本人,1回払い,,'27/01,1234,1234,,,,,"), 1},
		"early: no date":                  {change(earlyLines, 1, ",SECRET,ご本人,1回払い,,'27/01,1234,1234,,,,,"), 1},
		"early: a comma in the shop":      {change(earlyLines, 1, "2026/12/5,SEC,RET,ご本人,1回払い,,'27/01,1234,1234,,,,,"), 1},
		"early: a line of a final file":   {change(earlyLines, 3, finalLines[1]), 3},
		"early: an empty line":            {change(earlyLines, 2, "", earlyLines[1]), 2},

		"final: instalments":                {change(finalLines, 2, "2026/12/05,SECRET,1234,３,１,1234,"), 2},
		"final: second payment":             {change(finalLines, 2, "2026/12/05,SECRET,1234,１,２,1234,"), 2},
		"final: two amounts":                {change(finalLines, 2, "2026/12/05,SECRET,2468,１,１,1234,"), 2},
		"final: refund":                     {change(change(change(finalLines, 10, ",,,,,1066,"), 6, ",,,,,566"), 2, refund), 2},
		"final: refund with another sign":   {change(finalLines, 2, "2026/12/05,SECRET,▲1234,１,１,▲1234,"), 2},
		"final: not a number":               {change(finalLines, 2, "2026/12/05,SECRET,12.34,１,１,12.34,"), 2},
		"final: no such day":                {change(finalLines, 2, "2026/11/31,SECRET,1234,１,１,1234,"), 2},
		"final: a line of the early file":   {change(finalLines, 2, earlyLines[0]), 2},
		"final: an empty line":              {change(finalLines, 2, "", finalLines[1]), 2},
		"final: a purchase without heading": {change(finalLines, 1), 1},
		"final: wrong subtotal":             {change(finalLines, 6, ",,,,,3035"), 6},
		"final: wrong second subtotal":      {change(finalLines, 9, ",,,,,3534"), 9},
		"final: wrong grand total":          {change(finalLines, 10, ",,,,,3535,"), 10},
		"final: text after the grand total": {change(finalLines, 10, ",,,,,3534,SECRET"), 10},
		"final: a purchase is missing":      {change(finalLines, 3), 5},
		"final: no subtotal at the end":     {change(finalLines, 9), 9},
		"final: a heading without subtotal": {change(finalLines, 10, finalLines[6], finalLines[9]), 11},
		"final: no grand total":             {change(finalLines, 10), 0},
		"final: cut off":                    {finalLines[:3], 0},
		"final: something after the end":    {append(slices.Clone(finalLines), finalLines[1]), 11},
		"final: only a grand total":         {[]string{",,,,,0,"}, 0},
		"final: no purchase":                {[]string{finalLines[0], ",,,,,0", ",,,,,0,"}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			f := raw("202701.csv", c.lines...)
			w.options.PluginID = "smbc_card" // whatever kv thinks it is
			said := w.refuse(f)
			if c.line > 0 && !strings.Contains(said, fmt.Sprintf("line %d:", c.line)) {
				t.Errorf("kv does not name line %d: %q", c.line, said)
			}
			for _, secret := range []string{"SECRET", "EXAMPLE", "1234", "1235", "12.34", "3534", "3535", "3035", "2026/"} {
				if strings.Contains(said, secret) {
					t.Errorf("kv repeats %q: %q", secret, said)
				}
			}
			w.want()
		})
	}
	for name, text := range map[string]string{"empty": "", "only a line end": "\r\n", "not CP932": raw("", earlyLines...).text + "\x81\r\n"} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.options.PluginID = "smbc_card"
			w.refuse(file{"202701.csv", text})
			w.want()
		})
	}
}
