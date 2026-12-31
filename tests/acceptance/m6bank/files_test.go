package m6bank

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins"
)

// The account had 100 yen before the first row. The newest row is first.
var good = []string{
	headings,
	`"2027年1月10日","カード　テスト","","JPY","","1500.000000","8300.000000"`,
	`"2027年1月10日","EXAMPLE ATM","EXAMPLE NOTE","JPY","","200.000000","9800.000000"`,
	`"2027年1月5日","EXAMPLE, SALARY","","JPY","10000.000000","","10000.000000"`,
	`"2026年12月31日","EXAMPLE SHOP","","JPY","","100.000000","0.000000"`,
}

const timeDeposits = `"日付","預金商品名","契約番号","明細番号","通貨","期間","摘要内容","お預かり額","お支払額","税引後利息額","取引後残高"`

func sonyBank(t *testing.T) pluginkit.Plugin {
	t.Helper()
	for _, p := range plugins.All() {
		if p.Info().ID == "sony_bank" {
			return p
		}
	}
	t.Fatal("there is no plugin sony_bank")
	return nil
}

// Money out is negative. For each day there is the balance of its uppermost row, but none
// for the oldest day: its first rows can be missing.
func TestStatement(t *testing.T) {
	p := sonyBank(t)
	if p.Info().Kind != pluginkit.KindBank {
		t.Errorf("kind %d, want a bank", p.Info().Kind)
	}
	f := lines(good...)
	r, err := p.Parse(strings.NewReader(f.text), f.name)
	if err != nil {
		t.Fatal(err)
	}
	var rows, balances []string
	for _, x := range r.Transactions {
		if x.AccountRef != "ordinary" || x.Amount.Currency != "JPY" || x.ExternalID != "" || x.Hints != (pluginkit.Hints{}) {
			t.Errorf("line %d: %+v", x.Line, x)
		}
		rows = append(rows, fmt.Sprintf("%d | %s | %s | %d | %s", x.Line, x.Date, x.Description, x.Amount.Minor, x.Memo))
	}
	for _, b := range r.Balances {
		balances = append(balances, fmt.Sprintf("%d | %s %s | %d %s | %d rows", b.Line, b.AccountRef, b.Date, b.Amount.Minor, b.Amount.Currency, b.Rows))
	}
	wantList(t, "rows", rows, []string{
		"2 | 2027-01-10 | カード　テスト | -1500 | ",
		"3 | 2027-01-10 | EXAMPLE ATM | -200 | EXAMPLE NOTE",
		"4 | 2027-01-05 | EXAMPLE, SALARY | 10000 | ",
		"5 | 2026-12-31 | EXAMPLE SHOP | -100 | ",
	})
	wantList(t, "balances", balances, []string{
		"2 | ordinary 2027-01-10 | 8300 JPY | 2 rows",
		"4 | ordinary 2027-01-05 | 10000 JPY | 1 rows",
	})
	if len(r.Assets) > 0 || r.SourcePeriod != nil || r.Coverage != nil || r.Statement != nil || len(r.Warnings) > 0 {
		t.Errorf("the plugin says more than the file does: %+v", r)
	}
}

// Another program can write the same file with other line ends, or without quotes. That
// changes nothing in it.
func TestQuotesAndLineEnds(t *testing.T) {
	all := statement(0, move{"1/5", "SALARY", 9000}, move{"1/10", "CARD", -500}).text
	for _, text := range []string{strings.ReplaceAll(all, "\r", ""), strings.ReplaceAll(all, `"`, "")} {
		w := newWorld(t)
		w.load(file{"FutsuRireki.csv", text})
		w.want("1/5 SALARY 9000", "1/10 CARD -500")
		w.wantBalances("1/10 8500")
	}
}

// A file without a row is fine.
func TestOnlyTheHeadings(t *testing.T) {
	w := newWorld(t)
	w.load(lines(headings))
	w.want()
	w.wantBalances()
}

// kv knows a bank file by its headings, whatever its name is, and takes no other file for
// one.
func TestWhichPlugin(t *testing.T) {
	var many []move
	for i := range 300 {
		many = append(many, move{"1/10", fmt.Sprintf("カフェ　テスト%d", i), 500})
	}
	for want, files := range map[string][]file{
		"sony_bank": {lines(good...), lines(headings), statement(100, many...)},
		"smbc_card": {cardFile("202702", move{"1/10", "SHOP", -500})},
		"mf_me":     {meFile("2026-11", move{"11/20", "SHOP", -500})},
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
	f := statement(100, many...)
	f.name = "download.csv"
	w.load(f)
	if n := len(w.transactions()); n != 300 {
		t.Errorf("%d rows, want 300", n)
	}
	// The person learns what kind of file it is, and not only that kv cannot read it.
	if said := w.refuse(file{"TeikiRireki.csv", cp932(timeDeposits + "\r\n")}); !strings.Contains(said, "time deposit") {
		t.Errorf("kv does not say that this is a file of time deposits: %q", said)
	}
}

// Everything that is not in the format document stops the whole file. kv names the line,
// and repeats nothing from the file.
func TestUnexpectedLines(t *testing.T) {
	// change replaces one line, or removes it if there is no new text.
	change := func(line int, text ...string) []string {
		return slices.Replace(slices.Clone(good), line-1, line, text...)
	}
	for name, c := range map[string]struct {
		lines []string
		line  int // 0 if it is the first line; then kv can also say that it does not know the file
	}{
		"other headings":             {change(1, strings.Replace(headings, "差引残高", "残高", 1)), 0},
		"no headings":                {change(1), 0},
		"a field is missing":         {change(3, `"2027年1月10日","SECRET","","JPY","200.000000","9800.000000"`), 3},
		"a field too many":           {change(3, good[2]+`,"SECRET"`), 3},
		"no date":                    {change(3, `"","SECRET","","JPY","","200.000000","9800.000000"`), 3},
		"no such day":                {change(5, `"2026年11月31日","SECRET","","JPY","","100.000000","0.000000"`), 5},
		"a date in another form":     {change(3, `"2027/1/10","SECRET","","JPY","","200.000000","9800.000000"`), 3},
		"no description":             {change(3, `"2027年1月10日","","SECRET","JPY","","200.000000","9800.000000"`), 3},
		"foreign money":              {change(3, `"2027年1月10日","SECRET","","USD","","200.000000","9800.000000"`), 3},
		"no currency":                {change(3, `"2027年1月10日","SECRET","","","","200.000000","9800.000000"`), 3},
		"money in and out":           {change(3, `"2027年1月10日","SECRET","","JPY","200.000000","200.000000","9800.000000"`), 3},
		"no money":                   {change(3, `"2027年1月10日","SECRET","","JPY","","","9800.000000"`), 3},
		"0 yen":                      {change(5, `"2026年12月31日","SECRET","","JPY","","0.000000","0.000000"`), 5},
		"less than 0 yen":            {change(5, `"2026年12月31日","SECRET","","JPY","","-100.000000","0.000000"`), 5},
		"half a yen":                 {change(5, `"2026年12月31日","SECRET","","JPY","","100.500000","0.000000"`), 5},
		"the balance has half a yen": {change(5, `"2026年12月31日","SECRET","","JPY","","100.000000","0.500000"`), 5},
		"no decimals":                {change(5, `"2026年12月31日","SECRET","","JPY","","100","0.000000"`), 5},
		"a comma in the amount":      {change(4, `"2027年1月5日","SECRET","","JPY","10,000.000000","","10000.000000"`), 4},
		"not a number":               {change(5, `"2026年12月31日","SECRET","","JPY","","SECRET","0.000000"`), 5},
		"no balance":                 {change(5, `"2026年12月31日","SECRET","","JPY","","100.000000",""`), 5},
		"an amount does not fit":     {change(3, `"2027年1月10日","SECRET","","JPY","","201.000000","9800.000000"`), 3},
		"a balance does not fit":     {change(2, `"2027年1月10日","SECRET","","JPY","","1500.000000","8301.000000"`), 2},
		"a row is missing":           {change(3), 2},
		"two rows of a day swapped":  {[]string{headings, good[2], good[1], good[3], good[4]}, 2},
		"the oldest row is first":    {[]string{headings, good[4], good[3], good[2], good[1]}, 2},
		// The amounts fit, but not the order of the days.
		"a newer day below an older one": {[]string{headings, `"2027年1月5日","SECRET","","JPY","","1500.000000","8300.000000"`,
			`"2027年1月10日","SECRET","","JPY","","200.000000","9800.000000"`}, 2},
		"something after the last row": {append(slices.Clone(good), "SECRET"), 6},
		"a quote is not closed":        {append(slices.Clone(good), `"SECRET`), 6},
		"cut off":                      {change(5, `"2026年12月31日","SECRET","","JPY"`), 5},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.load(statement(100, move{"1/4", "BEFORE", 50}))
			f := lines(c.lines...)
			// kv can also refuse it because no plugin knows it. The plugin itself has to refuse it too.
			said := map[string]string{"kv import": w.refuse(f)}
			if r, err := sonyBank(t).Parse(strings.NewReader(f.text), f.name); err == nil {
				t.Errorf("the plugin takes it: %+v", r)
			} else {
				said["the plugin"] = err.Error()
			}
			// If a row does not fit the one below it, both lines are right.
			below := c.line
			if slices.Contains([]string{"an amount does not fit", "a balance does not fit", "a row is missing", "two rows of a day swapped",
				"the oldest row is first", "a newer day below an older one"}, name) {
				below++
			}
			for who, text := range said {
				if c.line > 0 && !strings.Contains(text, fmt.Sprintf("line %d:", c.line)) && !strings.Contains(text, fmt.Sprintf("line %d:", below)) {
					t.Errorf("%s does not name line %d: %q", who, c.line, text)
				}
				for _, secret := range []string{"SECRET", "EXAMPLE", "テスト", "1500", "8300", "8301", "9800", "10000", "10,000", "201", "2027", "2026", "USD"} {
					if strings.Contains(text, secret) {
						t.Errorf("%s repeats %q: %q", who, secret, text)
					}
				}
			}
			w.want("1/4 BEFORE 50")
		})
	}
	for name, text := range map[string]string{"empty": "", "only a line end": "\r\n", "not CP932": lines(good...).text + "\x81\r\n"} {
		t.Run(name, func(t *testing.T) { newWorld(t).refuse(file{"FutsuRireki.csv", text}) })
	}
}

// Files that overlap give every row once, in whatever order they come.
func TestEveryRowOnce(t *testing.T) {
	for name, c := range map[string]struct {
		files []file
		want  []string
	}{
		"the second file has the first one in it": {
			[]file{statement(0, move{"1/5", "SALARY", 9000}, move{"1/10", "CARD", -500}),
				statement(0, move{"1/5", "SALARY", 9000}, move{"1/10", "CARD", -500}, move{"1/17", "RENT", -800})},
			[]string{"1/5 SALARY 9000", "1/10 CARD -500", "1/17 RENT -800"}},
		"two equal rows on one day": {
			[]file{statement(9000, move{"1/10", "ATM", -100}, move{"1/10", "ATM", -100})},
			[]string{"1/10 ATM -100", "1/10 ATM -100"}},
		"one in the morning, two in the evening": {
			[]file{statement(9000, move{"1/10", "ATM", -100}),
				statement(9000, move{"1/10", "ATM", -100}, move{"1/10", "ATM", -100})},
			[]string{"1/10 ATM -100", "1/10 ATM -100"}},
		"the same text in wide letters": {
			[]file{statement(9000, move{"1/10", "ATM 1", -100}), statement(9000, move{"1/10", "ＡＴＭ１", -100}, move{"1/11", "CARD", -500})},
			nil}, // which text stays depends on the order; the number is checked
	} {
		t.Run(name, func(t *testing.T) {
			inEveryOrder(t, newWorld, c.files, func(w *world) {
				if c.want == nil {
					if n := len(w.transactions()); n != 2 {
						w.t.Errorf("%d rows, want 2", n)
					}
					return
				}
				w.want(c.want...)
			})
		})
	}
}
