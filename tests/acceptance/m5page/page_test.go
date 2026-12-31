package m5page

import (
	"database/sql"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/store"
)

// Every column, for rows from Money Forward ME and from a card file.
func TestRows(t *testing.T) {
	type o = object
	w := makeWorld(t, o{
		"accounts": []o{{"id": "hoshi_card", "name": "Hoshi Card", "kind": "card", "currency": "JPY"},
			{"id": "kumo_bank", "name": "Kumo Bank", "kind": "bank", "currency": "JPY"}},
		"account_refs": []o{{"plugin": "smbc_card", "ref": "vpass", "account": "hoshi_card"},
			{"plugin": "mf_me", "ref": "ME Bank", "account": "kumo_bank"}},
		"period": o{"start_day": 25, "shift": "previous_business_day"},
		"source_categories": o{"mf_me": o{"食費/外食": "食費/外食", "食費/食費": "食費", "収入/給与": "収入/給与・賞与",
			"その他/その他": "その他", "現金・カード/カード引き落とし": "その他"}},
		"check":     o{"from": "2026-12-01"},
		"migration": o{"me_period": o{"start_day": 25, "shift": "previous_business_day"}},
	})
	cp932 := func(lines ...string) string {
		text, err := japanese.ShiftJIS.NewEncoder().String(strings.Join(lines, "\r\n") + "\r\n")
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	w.write("inbox/mf_cf_2026-12.csv", cp932(
		`"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"`,
		`"1","2026/12/10","食堂　テスト","-1450","ME Bank","食費","外食","友人と","0","a1"`,
		`"1","2026/12/09","スーパー テスト","-12345","ME Bank","食費","食費","","0","a2"`,
		`"0","2026/12/08","立て替え","-800","ME Bank","その他","その他","","0","a3"`,
		`"1","2026/12/07","給与","1312000","ME Bank","収入","給与","","0","a4"`,
		`"0","2026/12/06","カード引き落とし","-50000","ME Bank","現金・カード","カード引き落とし","","1","a5"`,
		`"0","2026/12/05","口座の移動","-60000","ME Bank","","","","1","a6"`,
		`"1","2026/12/04","なぞの店","-1","ME Bank","未分類","未分類","","0","a7"`))
	w.write("inbox/202701.csv", cp932(
		"2026/12/11,EXAMPLE STORE,ご本人,1回払い,,'27/01,1234,1234,,,,,",
		"2026/12/3,EXAMPLE SHOP,ご家族,1回払い,,'27/01,1500,,,10.00,USD,150.0000,12/05"))
	for _, name := range []string{"mf_cf_2026-12.csv", "202701.csv"} {
		w.loadFile(filepath.Join(w.dir, "inbox", name))
	}

	p := w.owner().open("/")
	var got []string
	for _, r := range p.rows() {
		var fields []string
		for _, f := range []string{"date", "description", "memo", "amount", "account", "category", "totals"} {
			fields = append(fields, p.field(r, f))
		}
		got = append(got, strings.Join(fields, " | "))
	}
	want := []string{ // the newest first
		"2026-12-11 | EXAMPLE STORE | ご本人 | -1234 | Hoshi Card | 未分類 | yes",
		"2026-12-10 | 食堂　テスト | 友人と | -1450 | Kumo Bank | 食費/外食 | yes",
		"2026-12-09 | スーパー テスト |  | -12345 | Kumo Bank | 食費 | yes",
		"2026-12-08 | 立て替え |  | -800 | Kumo Bank | その他 | no",
		"2026-12-07 | 給与 |  | 1312000 | Kumo Bank | 収入/給与・賞与 | yes",
		"2026-12-06 | カード引き落とし |  | -50000 | Kumo Bank | その他 | transfer",
		"2026-12-05 | 口座の移動 |  | -60000 | Kumo Bank |  | transfer",
		"2026-12-04 | なぞの店 |  | -1 | Kumo Bank | 未分類 | yes",
		"2026-12-03 | EXAMPLE SHOP | ご家族 10.00 USD 150.0000 12/05 | -1500 | Hoshi Card | 未分類 | yes",
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	p.wantTotal("rows", 9)
	p.wantTotal("out", 1234+1450+12345+1+1500)
	p.wantTotal("in", 1312000)
	p.wantTotal("no-yen", 0)

	// The mark of a row is its ID in the database.
	txs, err := w.store.Transactions()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range p.rows() {
		if !slices.ContainsFunc(txs, func(x store.Transaction) bool {
			return r.attr["data-row"] == itoa(x.ID) && p.field(r, "description") == strings.TrimSpace(x.Description)
		}) {
			t.Errorf("row %q is not the one with this ID", r.attr["data-row"])
		}
	}
}

func TestPeriods(t *testing.T) {
	b := newWorld(t,
		tx{Day: "2026-10-23", Text: "first day of November"},
		tx{Day: "2026-12-24", Text: "last day of December"},
		tx{Day: "2026-12-25", Text: "first day of January"},
		tx{Day: "2027-01-24", Text: "last day of January"},
		tx{Day: "2027-01-25", Text: "first day of February"},
	).owner()

	for _, target := range []string{"/", "/transactions", "/transactions?period=2027-02"} {
		p := b.open(target)
		p.want("first day of February")
		if got := p.choice("period").selected(); got != "2027-02" {
			t.Errorf("%s: the period is %q", target, got)
		}
		var periods []string
		for _, o := range p.choice("period").named("option") {
			periods = append(periods, o.attr["value"])
		}
		if want := []string{"2027-02", "2027-01", "2026-12", "2026-11"}; !slices.Equal(periods, want) {
			t.Errorf("%s: periods %q, want %q", target, periods, want)
		}
	}
	b.open("/transactions?period=2027-01").want("last day of January", "first day of January")
	b.open("/transactions?period=2026-12").want("last day of December")
	b.open("/transactions?period=2026-11").want("first day of November")
	b.open("/transactions?period=2026-10").want() // no rows
	b.open("/transactions?period=2031-01").want()

	// An empty database.
	p := newWorld(t).owner().open("/")
	p.want()
	p.wantTotal("out", 0)
	p.wantTotal("in", 0)
}

func TestFilters(t *testing.T) {
	const cafe, store, market, other, car, special, juice, yen, moved, salary, back = "カフェ　テスト", "ＥＸＡＭＰＬＥ　Ｓｔｏｒｅ",
		"スーパー", "その他の店", "車の店", "特別な店", "100% JUICE", "100 YEN_SHOP", "口座の移動", "給与", "Store の返金"
	w := newWorld(t,
		tx{Day: "2026-12-20", Text: market, Amount: -100, Category: "食費"},
		tx{Day: "2026-12-19", Text: cafe, Amount: -200, Category: "食費/外食"},
		tx{Day: "2026-12-18", Text: store, Amount: -300, Category: "食費/外食", Account: "kumo_bank"},
		tx{Day: "2026-12-17", Text: other, Amount: -400, Category: "その他", Memo: "store"},
		tx{Day: "2026-12-16", Text: car, Amount: -500, Category: "車/その他"},
		tx{Day: "2026-12-15", Text: special, Amount: -600, Category: "その他/特別な支出"},
		tx{Day: "2026-12-14", Text: juice, Amount: -700},
		tx{Day: "2026-12-13", Text: yen, Amount: -800, Flag: "out"},
		tx{Day: "2026-12-12", Text: moved, Amount: -900, Flag: "transfer"},
		tx{Day: "2026-12-11", Text: salary, Amount: 9000, Category: "収入/給与・賞与", Account: "kumo_bank"},
		tx{Day: "2026-12-10", Text: back, Amount: 50, Category: "食費", Account: "kumo_bank"},
		tx{Day: "2026-11-24", Text: "Store of another period", Amount: -5, Category: "食費", Account: "kumo_bank"},
	)
	b := w.owner()
	for _, c := range []struct {
		filters, want []string
	}{
		{nil, []string{market, cafe, store, other, car, special, juice, yen, moved, salary, back}},
		// A major category has its minor ones, and "食費/" is 中項目なし.
		{[]string{"category", "食費"}, []string{market, cafe, store, back}},
		{[]string{"category", "食費/"}, []string{market, back}},
		{[]string{"category", "食費/外食"}, []string{cafe, store}},
		{[]string{"category", "食費/食料品"}, nil},
		{[]string{"category", "その他"}, []string{other, special}},
		{[]string{"category", "その他/"}, []string{other}},
		{[]string{"category", "車/その他"}, []string{car}},
		{[]string{"category", "車"}, []string{car}},
		{[]string{"category", "none"}, []string{juice, yen}}, // no transfers
		{[]string{"account", "kumo_bank"}, []string{store, salary, back}},
		{[]string{"account", "umi_dollar"}, nil},
		// Width, spaces, and case do not matter.
		{[]string{"text", "store"}, []string{store, back}},
		{[]string{"text", "ｅｘａｍｐｌｅ ｓｔｏｒｅ"}, []string{store}},
		{[]string{"text", "EXAMPLESTORE"}, []string{store}},
		{[]string{"text", "ｶﾌｪﾃｽﾄ"}, []string{cafe}},
		{[]string{"text", " フェ "}, []string{cafe}},
		{[]string{"text", "%"}, []string{juice}},
		{[]string{"text", "_"}, []string{yen}},
		{[]string{"text", "100_"}, nil},
		{[]string{"text", `\`}, nil},
		{[]string{"text", "'"}, nil},
		{[]string{"category", "食費", "account", "kumo_bank"}, []string{store, back}},
		{[]string{"category", "食費", "text", "store"}, []string{store, back}},
		{[]string{"account", "kumo_bank", "text", "給"}, []string{salary}},
		{[]string{"category", "食費/外食", "account", "kumo_bank", "text", "store"}, []string{store}},
		{[]string{"category", "食費", "account", "hoshi_card", "text", "store"}, nil},
	} {
		t.Run(strings.Join(c.filters, " "), func(t *testing.T) {
			b := *b
			b.world = &world{t: t}
			_, p := b.choose(c.filters...)
			p.want(c.want...)
			// The form shows what was chosen.
			chosen := map[string]string{"category": "", "account": "", "text": ""}
			for i := 0; i < len(c.filters); i += 2 {
				chosen[c.filters[i]] = c.filters[i+1]
			}
			if got := p.choice("text").attr["value"]; strings.TrimSpace(got) != strings.TrimSpace(chosen["text"]) {
				t.Errorf("the form has the text %q", got)
			}
			for _, name := range []string{"category", "account"} {
				if got := p.choice(name).selected(); got != chosen[name] {
					t.Errorf("the form has the %s %q", name, got)
				}
			}
			if got := p.choice("period").selected(); got != "2026-12" {
				t.Errorf("the form has the period %q", got)
			}
		})
	}

	// The filters stay when the user goes to another period.
	form := url.Values{"period": {"2026-11"}, "category": {"食費"}, "account": {"kumo_bank"}, "text": {"store"}}
	b.open(b.post("/filter", form).location).want("Store of another period")

	// Everything in the tree can be chosen, and every account.
	p := b.open("/transactions")
	var categories, accounts []string
	for _, o := range p.choice("category").named("option") {
		categories = append(categories, o.attr["value"])
	}
	for _, o := range p.choice("account").named("option") {
		accounts = append(accounts, o.attr["value"]+"="+strings.TrimSpace(o.content()))
	}
	for _, c := range append([]string{"", "none", "食費/", "車/"}, w.config.Categories.Tree...) {
		if !slices.Contains(categories, c) {
			t.Errorf("the category %q cannot be chosen", c)
		}
	}
	for _, a := range []string{"hoshi_card=Hoshi Card", "kumo_bank=Kumo Bank", "umi_dollar=Umi Dollar"} {
		if !slices.Contains(accounts, a) {
			t.Errorf("the account %q cannot be chosen: %q", a, accounts)
		}
	}
}

// A category whose name starts like another one is not in it.
func TestSimilarCategories(t *testing.T) {
	file := settings()
	file["categories"] = []object{{"name": "車", "minor": []string{"点検"}}, {"name": "車検"}, {"name": "点検"}}
	file["source_categories"] = object{"test": object{"車": "車", "車/点検": "車/点検", "車検": "車検", "点検": "点検"}}
	w := makeWorld(t, file)
	for i, c := range []string{"車", "車/点検", "車検", "点検"} {
		w.load(tx{Day: "2026-12-1" + itoa(int64(9-i)), Text: c, Amount: -1, Category: c})
	}
	b := w.owner()
	for category, want := range map[string][]string{"車": {"車", "車/点検"}, "車/": {"車"}, "車/点検": {"車/点検"}, "車検": {"車検"}, "点検": {"点検"}} {
		_, p := b.choose("category", category)
		p.want(want...)
	}
}

func TestTotals(t *testing.T) {
	w := newWorld(t,
		tx{Day: "2026-12-20", Text: "shop", Amount: -1500, Category: "食費"},
		tx{Day: "2026-12-19", Text: "other shop", Amount: -20},
		tx{Day: "2026-12-18", Text: "left out", Amount: -4000, Category: "食費", Flag: "out"},
		tx{Day: "2026-12-17", Text: "moved", Amount: -50000, Flag: "transfer"},
		tx{Day: "2026-12-17", Text: "moved", Amount: 50000, Account: "kumo_bank", Flag: "transfer"},
		tx{Day: "2026-12-16", Text: "salary", Amount: 300000, Account: "kumo_bank"},
		tx{Day: "2026-12-15", Text: "refund", Amount: 30, Category: "食費"},
		tx{Day: "2026-12-14", Text: "book", Amount: -1250, Account: "umi_dollar", Currency: "USD", Category: "食費"},
		tx{Day: "2026-12-13", Text: "song", Amount: -99, Account: "umi_dollar", Currency: "USD"},
		tx{Day: "2026-11-24", Text: "older song", Amount: -5, Account: "umi_dollar", Currency: "USD"},
		tx{Day: "2026-10-05", Text: "with a rate", Amount: -1000, Account: "umi_dollar", Currency: "USD"},
		tx{Day: "2026-10-05", Text: "without a rate", Amount: -700, Account: "umi_dollar", Currency: "USD"},
	)
	// No command stores exchange rates yet. The yen amount is what counts, not the currency.
	w.database(func(db *sql.DB) error {
		_, err := db.Exec("UPDATE transactions SET amount_jpy = -1503 WHERE description = 'with a rate'")
		return err
	})
	b := w.owner()
	check := func(p *page, rows, out, in, noYen int) {
		t.Helper()
		for name, want := range map[string]int{"rows": rows, "out": out, "in": in, "no-yen": noYen} {
			p.wantTotal(name, want)
		}
	}
	// noYen follows the link next to the number.
	noYen := func(p *page) *page {
		t.Helper()
		var links []string
		for _, a := range p.addresses() {
			if u, err := url.Parse(a); err == nil && u.Query().Get("yen") == "none" {
				links = append(links, a)
			}
		}
		if len(links) != 1 {
			t.Fatalf("links to the rows without yen: %q", links)
		}
		return b.open(links[0])
	}

	all := b.open("/")
	check(all, 9, 1520, 300030, 2)
	if got := all.field(all.rows()[7], "amount"); got != "-12.50USD" {
		t.Errorf("a price in dollars is %q", got)
	}
	noYen(all).want("book", "song")
	_, food := b.choose("category", "食費")
	check(food, 4, 1500, 30, 1)
	noYen(food).want("book")
	_, dollars := b.choose("account", "umi_dollar")
	check(dollars, 2, 0, 0, 2)
	older := b.open("/transactions?period=2026-11")
	check(older, 1, 0, 0, 1)
	noYen(older).want("older song")
	converted := b.open("/transactions?period=2026-10")
	check(converted, 2, 1503, 0, 1)
	noYen(converted).want("without a rate")
}

// Browsers keep addresses and titles, and some send them to an account on the internet.
func TestAddresses(t *testing.T) {
	rows := []tx{
		{Day: "2026-12-20", Text: "Clinic Aoba", Amount: -100, Category: "食費/外食", Account: "kumo_bank", Memo: "a memo"},
		{Day: "2026-12-20", Text: "Aoba Dollar", Amount: -100, Category: "食費/外食", Account: "umi_dollar", Currency: "USD"}}
	b := newWorld(t, rows...).owner()
	private := []string{"aoba", "clinic", "食費", "外食", "kumo", "umi_", "dollar", "memo"}
	clean := func(what, text string) {
		t.Helper()
		if decoded, err := url.QueryUnescape(text); err == nil {
			text += " " + decoded
		}
		for _, s := range private {
			if strings.Contains(strings.ToLower(text), s) {
				t.Errorf("%s has %q: %s", what, s, text)
			}
		}
	}
	for _, filters := range [][]string{nil, {"text", "Aoba"}, {"category", "食費/外食"}, {"category", "食費"}, {"account", "kumo_bank"}, {"account", "umi_dollar"},
		{"text", "Clinic", "category", "食費/外食", "account", "kumo_bank"}} {
		location, p := b.choose(filters...)
		clean("Location", location)
		clean("the title", p.title())
		if len(p.rows()) == 0 {
			t.Errorf("%q: no rows", filters)
		}
		for _, a := range p.addresses() {
			clean("an address on the page", a)
		}
		// A form with GET would put its fields into the address.
		for _, form := range p.root.named("form") {
			if strings.EqualFold(form.attr["method"], "post") {
				continue
			}
			for _, n := range form.named("input", "select", "textarea", "button") {
				if !slices.Contains([]string{"", "period", "show", "yen", "filter"}, n.attr["name"]) {
					t.Errorf("%q: the field %q of a form with GET", filters, n.attr["name"])
				}
			}
		}
	}

	// The number says nothing about the filter, also not in another form. So after each new
	// start, the same filter has another number: all are equally long, none has a longer part
	// in common with the first, and no place in it always has the same character.
	one := number(t, b.filtered)
	if len(one) < 16 || len(one) > 64 {
		t.Errorf("the number of a filter has %d characters", len(one))
	}
	var starts []*browser
	for range 12 {
		starts = append(starts, b.visitor().as(b.cookies))
	}
	for _, filters := range [][]string{{"text", "Clinic Aoba"}, {"category", "食費/外食"}, {"account", "kumo_bank"},
		{"text", "Clinic Aoba", "category", "食費/外食", "account", "kumo_bank"}, {"text", strings.Repeat("Clinic Aoba ", 40)}} {
		var numbers []string
		for _, start := range starts {
			location, _ := start.choose(filters...)
			numbers = append(numbers, number(t, location))
		}
		if slices.ContainsFunc(numbers, func(n string) bool { return len(n) != len(one) }) {
			t.Errorf("%.40q: the numbers %q are not all as long as others", filters, numbers)
			continue
		}
		first := numbers[0]
		for i := range first {
			if !slices.ContainsFunc(numbers, func(n string) bool { return n[i] != first[i] }) {
				t.Errorf("%.40q: all numbers have the same character at %d: %q", filters, i, numbers)
				break
			}
		}
		for i := 0; i+12 <= len(first); i++ {
			if slices.ContainsFunc(numbers[1:], func(n string) bool { return strings.Contains(n, first[i:i+12]) }) {
				t.Errorf("%.40q: the numbers have a part in common: %q", filters, numbers)
				break
			}
		}
	}

	// kv does not know a number any more. It must not show the list without the filter.
	target, _ := b.choose("text", "Aoba")
	restarted := b.visitor().as(b.cookies)
	for _, a := range []answer{restarted.get(target), b.get("/transactions?filter=0"), b.get("/transactions?period=2026-12&filter=" + one + "0")} {
		if a.code != http.StatusNotFound || strings.Contains(a.body, "data-row") || strings.Contains(a.body, "Aoba") {
			t.Errorf("an unknown number: status %d, %s", a.code, a.body)
			continue
		}
		if !slices.ContainsFunc(read(t, a.body).addresses(), func(a string) bool {
			return strings.HasPrefix(a, "/transactions") && !strings.Contains(a, "filter=")
		}) {
			t.Error("no way back to the list")
		}
	}
	if restarted.get("/transactions").code != http.StatusOK {
		t.Error("the list without a filter does not open")
	}
}

func number(t *testing.T, location string) string {
	t.Helper()
	u, err := url.Parse(location)
	if err != nil || u.Path != "/transactions" || u.Host != "" {
		t.Fatalf("a filter leads to %q", location)
	}
	return u.Query().Get("filter")
}

// A shop can write what it wants on a statement.
func TestTextFromFiles(t *testing.T) {
	const bad, memo, name = `<script>alert(1)</script>"><img src=x onerror=alert(2)>`, `</td><b title='x'>memo</b> {{.}} &amp;`, `<i>Bank</i> & "Co"`
	file := settings()
	file["accounts"].([]object)[0]["name"] = name
	file["categories"] = []object{{"name": `<u>A & "B"`}, {"name": "食費", "minor": []string{"外食", "食料品"}}}
	file["source_categories"] = object{"test": object{"x": `<u>A & "B"`}}
	w := makeWorld(t, file)
	w.load(tx{Day: "2026-12-05", Text: bad, Memo: memo, Amount: -500, Category: "x"})
	b := w.owner()
	for _, filters := range [][]string{nil, {"text", bad}, {"category", `<u>A & "B"`}} {
		_, p := b.choose(filters...)
		p.want(bad)
		row := p.rows()[0]
		for field, want := range map[string]string{"memo": memo, "account": name, "category": `<u>A & "B"`, "amount": "-500"} {
			if got := p.field(row, field); got != want {
				t.Errorf("%s: %q, want %q", field, got, want)
			}
		}
		if n := len(p.root.named("img", "b", "i", "u")); n > 0 {
			t.Errorf("%d elements came from a text", n)
		}
	}
	// The same with a value that kv refuses.
	for _, a := range []answer{b.get("/transactions?period=" + url.QueryEscape(bad)), b.post("/filter", url.Values{"category": {bad}})} {
		if strings.Contains(a.body, "<img") || strings.Contains(a.body, "alert(1)</script>") {
			t.Errorf("an error page repeats HTML: %s", html.EscapeString(a.body))
		}
	}
}

// A wrong value is an error. An empty list would look like "nothing was spent".
func TestWrongValues(t *testing.T) {
	b := newWorld(t, secret).owner()
	for _, query := range []string{"period=x", "period=2026-13", "period=2026-1", "period=", "period=2026-12&yen=x", "yen="} {
		a := b.get("/transactions?" + query)
		if a.code != http.StatusBadRequest || strings.Contains(a.body, "SECRET") || strings.Contains(a.body, "data-row") {
			t.Errorf("%s: status %d", query, a.code)
		}
	}
	for _, wrong := range [][2]string{{"period", "x"}, {"period", "2026-13"}, {"category", "なし"}, {"category", "食費/なし"}, {"category", "外食"},
		{"category", "なし/"}, {"category", "/"}, {"category", "食費/外食/"}, {"account", "nobody"}, {"account", "Kumo Bank"}} {
		form := url.Values{"period": {"2026-12"}, "category": {""}, "account": {""}, "text": {""}}
		form.Set(wrong[0], wrong[1])
		a := b.post("/filter", form)
		if a.code != http.StatusBadRequest || strings.Contains(a.body, "SECRET") || strings.Contains(a.body, "data-row") {
			t.Errorf("%s %q: status %d", wrong[0], wrong[1], a.code)
		}
	}
	if a := b.get("/nothing"); a.code != http.StatusNotFound {
		t.Errorf("a page that does not exist: status %d", a.code)
	}
}

// Only the file changes. No other kv has seen it.
func TestChangedSettings(t *testing.T) {
	w := newWorld(t, secret)
	b := w.owner()
	target, _ := b.choose("text", "SECRET")
	w.write("kv.json", w.read("kv.json")+"\n")
	for _, a := range []answer{b.get("/transactions"), b.get(target), b.post("/filter", url.Values{"text": {"SECRET"}})} {
		if a.code != http.StatusServiceUnavailable || !strings.Contains(a.body, "kv.json") || strings.Contains(a.body, "SECRET") ||
			strings.Contains(a.body, "data-row") {
			t.Errorf("status %d, to %q, %s", a.code, a.location, a.body)
		}
	}
}

// kv import works while the page is open, and the page works while kv imports.
func TestImportWhileTheServerRuns(t *testing.T) {
	w := newWorld(t, tx{Day: "2026-12-05", Text: "first", Amount: -1})
	b := w.owner()
	b.open("/").want("first")
	want := []string{"first"}
	for i := range 5 {
		text := "shop " + itoa(int64(i))
		w.putInInbox(tx{Day: "2026-12-06", Text: text, Amount: -1, Memo: "new"})
		want = append(want, text)
		done := make(chan string)
		go func() {
			code, output := w.kv(false, "import", "--inbox")
			if code == 0 {
				output = ""
			}
			done <- output
		}()
		for running := true; running; {
			select {
			case problem := <-done:
				if problem != "" {
					t.Errorf("import: %s", problem)
				}
				running = false
			default:
				if a := b.get("/"); a.code != http.StatusSeeOther {
					t.Errorf("status %d", a.code)
				}
				if a := b.get("/transactions"); a.code != http.StatusOK {
					t.Errorf("status %d: %s", a.code, a.body)
				}
			}
		}
	}
	got := b.open("/").texts()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
}

func TestCheckSettings(t *testing.T) {
	load := func(check any) (*config.Config, error) {
		t.Helper()
		file := settings()
		delete(file, "check")
		if check != nil {
			file["check"] = check
		}
		w := &world{t: t, dir: t.TempDir()}
		w.writeSettings(file)
		return config.Load(w.dir)
	}
	for _, c := range []struct {
		check  any
		from   string // empty = not set
		amount int64
	}{
		{nil, "", 10000},
		{object{}, "", 10000},
		{object{"from": "2026-12-25"}, "2026-12-25", 10000},
		{object{"large_amount": 1}, "", 1},
		{object{"from": "2026-12-25", "large_amount": 30000}, "2026-12-25", 30000},
	} {
		cfg, err := load(c.check)
		if err != nil {
			t.Errorf("%v: %v", c.check, err)
			continue
		}
		from := ""
		if cfg.Check.From != nil {
			from = cfg.Check.From.String()
		}
		if from != c.from || cfg.Check.LargeAmount != c.amount {
			t.Errorf("%v: from %q, large amount %d", c.check, from, cfg.Check.LargeAmount)
		}
	}
	for _, wrong := range []object{{"from": "2026-02-30"}, {"from": "2026/12/25"}, {"from": "2026-12"}, {"from": ""}, {"from": 20261225},
		{"large_amount": 0}, {"large_amount": -1}, {"large_amount": 1.5}, {"large_amount": "10000"}, {"form": "2026-12-25"}} {
		if _, err := load(wrong); err == nil {
			t.Errorf("%v was taken", wrong)
		}
	}
}

// Without a date to check from, only the page does not start.
func TestNoCheckDate(t *testing.T) {
	file := settings()
	delete(file, "check")
	w := makeWorld(t, file)
	if output := w.mustKv("config", "check"); !strings.Contains(output, "check.from") {
		t.Errorf("kv config check: %q", output)
	}
	s := w.serve("--addr", "127.0.0.1:0")
	if code, stdout, stderr := s.stop(); s.url != "" || code != 1 || stdout != "" || !strings.Contains(stderr, "check.from") {
		t.Errorf("kv serve: status %d, output %q, errors %q", code, stdout, stderr)
	}
	w.putInInbox(tx{Day: "2026-12-05", Text: "shop", Amount: -1})
	if output := w.mustKv("import", "--inbox"); !strings.Contains(output, "1 new") {
		t.Errorf("kv import: %q", output)
	}

	// The cutover gives the date.
	file["migration"] = object{"cutover": "2026-11", "me_period": object{"start_day": 25, "shift": "previous_business_day"}}
	w.writeSettings(file)
	if output := w.mustKv("config", "check"); strings.Contains(output, "check.from") {
		t.Errorf("kv config check with a cutover: %q", output)
	}
	if s := w.serve("--addr", "127.0.0.1:0"); s.url == "" {
		_, _, stderr := s.stop()
		t.Errorf("kv serve with a cutover: %q", stderr)
	}
}

// A database from before this milestone. Nothing in it changes, and its rows are on the
// page. testdata/m4.sql was made with that version, from made-up files.
func TestDatabaseFromM4(t *testing.T) {
	dump, err := os.ReadFile("testdata/m4.sql")
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, dir: t.TempDir()}
	w.now = settingsTime
	w.writeSettings(oldSettings())
	w.database(func(db *sql.DB) error { _, err := db.Exec(string(dump)); return err })
	before := w.tables(nil)
	if len(before["transactions"].rows) == 0 || len(before["final_rows"].rows) == 0 || len(before["learned_categories"].rows) == 0 {
		t.Fatal("this test needs a database with transactions, a final card file, and a learned category")
	}
	w.open()
	b := w.owner()
	b.open("/transactions?period=2026-12").want("EXAMPLE STORE", "CAFE", "MOVED")
	b.open("/transactions?period=2026-11").want("CAFE", "LEFT OUT", "CAFE")
	after := w.tables(before)
	for name, table := range before {
		if name != "settings" && !slices.Equal(after[name].rows, table.rows) {
			t.Errorf("the table %s changed:\n  %s\nbefore:\n  %s", name, strings.Join(after[name].rows, "\n  "), strings.Join(table.rows, "\n  "))
		}
	}
}
