package m5check

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// known makes shops known: one small purchase in each, long before.
func known(shops ...string) (rows []tx) {
	for _, s := range shops {
		rows = append(rows, tx{Day: "2026-03-02", Text: s, Amount: -1})
	}
	return rows
}

func with(rows []tx, more ...tx) []tx { return append(slices.Clone(rows), more...) }

// Which spending is listed, and why. The check starts on 2026-12-01, and 10,000 yen are
// large. The periods: 2026-10 is 09-25 to 10-22, 2026-11 is 10-23 to 11-24, 2026-12 is
// 11-25 to 12-24, 2027-01 is 12-25 to 01-24.
func TestReasons(t *testing.T) {
	rent := func(day string, yen int64) tx { return tx{Day: day, Text: "RENT", Amount: -yen} }
	out := func(x tx) tx { x.Flag = "out"; return x }
	for _, c := range []struct {
		name string
		rows []tx
		want []string
	}{
		// Large.
		{"just below, at, and above the limit", with(known("A"), tx{Day: "2026-12-10", Text: "A", Amount: -9999},
			tx{Day: "2026-12-11", Text: "A", Amount: -10000}, tx{Day: "2026-12-12", Text: "A", Amount: -10001}),
			[]string{"12-12 A: large", "12-11 A: large"}},
		{"no yen amount", with(known("A"), tx{Day: "2026-12-10", Text: "A", Amount: -5, Account: "umi_dollar", Currency: "USD"}),
			[]string{"12-10 A: large"}},

		// New merchant.
		{"a new shop, and again on another day", []tx{{Day: "2026-12-10", Text: "NEW", Amount: -100}, {Day: "2026-12-11", Text: "NEW", Amount: -200}},
			[]string{"12-10 NEW: new"}},
		{"a new shop, twice on its first day", []tx{{Day: "2026-12-10", Text: "NEW", Amount: -100}, {Day: "2026-12-10", Text: "NEW", Amount: -200}},
			[]string{"12-10 NEW: new", "12-10 NEW: new"}},
		{"known from another account, and written in another width", with(known("ＳＨＯＰ　カフェ"),
			tx{Day: "2026-12-10", Text: "SHOP ｶﾌｪ", Amount: -100, Account: "kumo_bank"}), nil},
		{"known only from what is no spending that counts", []tx{
			{Day: "2026-11-10", Text: "MOVED", Amount: -100, Flag: "transfer"}, {Day: "2026-12-10", Text: "MOVED", Amount: -200},
			{Day: "2026-11-10", Text: "REFUND", Amount: 100}, {Day: "2026-12-10", Text: "REFUND", Amount: -200},
			{Day: "2026-11-10", Text: "CANCELLED", Amount: -100, Flag: "out"}, {Day: "2026-12-10", Text: "CANCELLED", Amount: -200}},
			[]string{"12-10 CANCELLED: new", "12-10 MOVED: new", "12-10 REFUND: new"}},
		{"no description, each time", []tx{{Day: "2026-11-10", Text: "", Amount: -100}, {Day: "2026-12-10", Text: "", Amount: -200},
			{Day: "2026-12-11", Text: " 　", Amount: -300}}, []string{"12-11: new", "12-10: new"}},
		{"similar names are other shops", with(known("SHOP"), tx{Day: "2026-12-10", Text: "SHOP 2", Amount: -100}, tx{Day: "2026-12-11", Text: "shop", Amount: -100}),
			[]string{"12-11 shop: new", "12-10 SHOP 2: new"}},

		// Repeated.
		{"the same twice", with(known("A"), tx{Day: "2026-12-10", Text: "A", Amount: -620}, tx{Day: "2026-12-10", Text: "Ａ", Amount: -620}),
			[]string{"12-10 A: repeated", "12-10 Ａ: repeated"}},
		{"the same twice, one is left out of totals", with(known("A"), tx{Day: "2026-12-10", Text: "A", Amount: -620},
			tx{Day: "2026-12-10", Text: "A", Amount: -620, Flag: "out"}), []string{"12-10 A: repeated", "12-10 A: repeated"}},
		{"another day, amount, account, or currency is not the same", with(known("A"), tx{Day: "2026-12-10", Text: "A", Amount: -620},
			tx{Day: "2026-12-11", Text: "A", Amount: -620}, tx{Day: "2026-12-10", Text: "A", Amount: -621},
			tx{Day: "2026-12-10", Text: "A", Amount: -620, Account: "kumo_bank"}, tx{Day: "2026-12-10", Text: "A", Amount: -620, Currency: "USD"}),
			[]string{"12-10 A: large"}}, // the one in dollars has no yen amount
		{"all three reasons", []tx{{Day: "2026-12-10", Text: "TV", Amount: -50000}, {Day: "2026-12-10", Text: "TV", Amount: -50000}},
			[]string{"12-10 TV: large new repeated", "12-10 TV: large new repeated"}},

		// What is never listed, and what stays.
		{"money in and transfers", []tx{{Day: "2026-12-10", Text: "SALARY", Amount: 300000}, {Day: "2026-12-10", Text: "MOVED", Amount: -300000, Flag: "transfer"}}, nil},
		{"left out of totals", []tx{{Day: "2026-12-10", Text: "TV", Amount: -50000, Flag: "out"}}, []string{"12-10 TV: large new"}},
		{"before the first day of the check", []tx{{Day: "2026-11-30", Text: "A", Amount: -50000}, {Day: "2026-12-01", Text: "B", Amount: -50000}},
			[]string{"12-01 B: large new"}},

		// Monthly payments are not large.
		{"in both periods before", []tx{rent("2026-10-05", 80000), rent("2026-11-05", 80000), rent("2026-12-05", 80000)}, nil},
		{"the first two months", []tx{rent("2026-12-05", 80000), rent("2027-01-05", 80000), rent("2027-02-05", 80000)},
			[]string{"01-05 RENT: large", "12-05 RENT: large new"}},
		{"10% more", []tx{rent("2026-10-05", 80000), rent("2026-11-05", 80000), rent("2026-12-05", 88000)}, nil},
		{"above 10% more", []tx{rent("2026-10-05", 80000), rent("2026-11-05", 80000), rent("2026-12-05", 88001)}, []string{"12-05 RENT: large"}},
		{"10% less", []tx{rent("2026-10-05", 80000), rent("2026-11-05", 80000), rent("2026-12-05", 72000)}, nil},
		{"above 10% less", []tx{rent("2026-10-05", 80000), rent("2026-11-05", 80000), rent("2026-12-05", 71999)}, []string{"12-05 RENT: large"}},
		{"10% is not a full yen", []tx{rent("2026-10-05", 10005), rent("2026-11-05", 10005), rent("2026-12-05", 11005), rent("2026-12-06", 11006)},
			[]string{"12-06 RENT: large"}}, // 1000.5 yen
		{"like the period before, not like the one before that", []tx{rent("2026-10-05", 50000), rent("2026-11-05", 80000), rent("2026-12-05", 80000)}, nil},
		{"like two periods before only", []tx{rent("2026-10-05", 80000), rent("2026-11-05", 50000), rent("2026-12-05", 80000)}, []string{"12-05 RENT: large"}},
		{"one of two rows of the period before", []tx{rent("2026-10-05", 80000), rent("2026-11-05", 30000), rent("2026-11-06", 80000), rent("2026-12-05", 82000)}, nil},
		{"a period is missing", []tx{rent("2026-09-05", 80000), rent("2026-10-05", 80000), rent("2026-12-05", 80000)}, []string{"12-05 RENT: large"}},
		{"by period, not by month", []tx{rent("2026-10-22", 80000), rent("2026-10-23", 80000), rent("2026-12-24", 80000)}, nil},
		{"another account", []tx{rent("2026-10-05", 80000), rent("2026-11-05", 80000),
			{Day: "2026-12-05", Text: "RENT", Amount: -80000, Account: "kumo_bank"}}, []string{"12-05 RENT: large"}},
		{"another name", []tx{rent("2026-10-05", 80000), rent("2026-11-05", 80000), {Day: "2026-12-05", Text: "RENT 2", Amount: -80000}},
			[]string{"12-05 RENT 2: large new"}},
		{"no description at all", []tx{{Day: "2026-10-05", Amount: -80000}, {Day: "2026-11-05", Amount: -80000}, {Day: "2026-12-05", Amount: -80000}},
			[]string{"12-05: large new"}},
		{"no yen amount in any month", []tx{{Day: "2026-10-05", Text: "CLOUD", Amount: -5, Currency: "USD"},
			{Day: "2026-11-05", Text: "CLOUD", Amount: -5, Currency: "USD"}, {Day: "2026-12-05", Text: "CLOUD", Amount: -5, Currency: "USD"}},
			[]string{"12-05 CLOUD: large"}},
		{"twice in one month", []tx{rent("2026-10-05", 80000), rent("2026-11-05", 80000), rent("2026-12-05", 80000), rent("2026-12-05", 80000)},
			[]string{"12-05 RENT: repeated", "12-05 RENT: repeated"}},
		{"grown over the limit", []tx{rent("2026-10-05", 9800), rent("2026-11-05", 9800), rent("2026-12-05", 10000)}, nil},
		{"grown over the limit, the earlier ones do not count", []tx{out(rent("2026-10-05", 9800)), out(rent("2026-11-05", 9800)), rent("2026-12-05", 10000)},
			[]string{"12-05 RENT: large new"}},
		{"the same, and the shop is known", with(known("RENT"), out(rent("2026-10-05", 9800)), out(rent("2026-11-05", 9800)), rent("2026-12-05", 10000)),
			[]string{"12-05 RENT: large"}},
		{"only one of the earlier ones counts", []tx{rent("2026-10-05", 80000), out(rent("2026-11-05", 80000)), rent("2026-12-05", 80000)},
			[]string{"12-05 RENT: large"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			for i := range c.rows {
				c.rows[i].ID = fmt.Sprint("id", i) // so that a file does not have to have all equal rows
			}
			b := newWorld(t, c.rows...).owner()
			b.wantToCheck(c.want...)

			// The order of the imports makes no difference.
			w := newWorld(t)
			for i := range c.rows {
				w.load(c.rows[len(c.rows)-1-i])
			}
			w.owner().wantToCheck(c.want...)
		})
	}
}

// It makes no difference for later rows if the earlier ones are checked.
func TestCheckedHistory(t *testing.T) {
	file := settings()
	file["check"] = object{"from": "2026-09-25"}
	w := makeWorld(t, file)
	w.load(tx{Day: "2026-10-05", Text: "RENT", Amount: -80000}, tx{Day: "2026-11-05", Text: "RENT", Amount: -80000},
		tx{Day: "2026-11-06", Text: "SHOP", Amount: -100},
		tx{Day: "2026-10-07", Text: "CANCELLED", Amount: -80000, Flag: "out"}, tx{Day: "2026-11-07", Text: "CANCELLED", Amount: -80000, Flag: "out"},
		tx{Day: "2026-10-08", Text: "CANCELLED TOO", Amount: -80000, Flag: "out"}, tx{Day: "2026-11-08", Text: "CANCELLED TOO", Amount: -80000, Flag: "out"})
	b := w.owner()
	for _, row := range b.open("/transactions?show=check").rows() {
		p := b.open("/transactions?show=check")
		row = p.root.with("data-row", row.attr["data-row"])[0]
		if p.field(row, "description") != "CANCELLED TOO" {
			b.done(p.fill(p.form(row, "checked")))
		}
	}
	unchecked := []string{"11-08 CANCELLED TOO: large new", "10-08 CANCELLED TOO: large new"}
	b.wantToCheck(unchecked...)
	w.load(tx{Day: "2026-12-05", Text: "RENT", Amount: -80000}, tx{Day: "2026-12-06", Text: "SHOP", Amount: -100},
		tx{Day: "2026-12-07", Text: "CANCELLED", Amount: -80000}, tx{Day: "2026-12-08", Text: "CANCELLED TOO", Amount: -80000})
	b.wantToCheck(append([]string{"12-08 CANCELLED TOO: large new", "12-07 CANCELLED: large new"}, unchecked...)...)
}

// For money of another country, the yen amount is what counts.
func TestLargeIsInYen(t *testing.T) {
	w := newWorld(t, with(known("A", "B", "C"),
		tx{Day: "2026-12-12", Text: "A", Amount: -9999, Currency: "USD"},
		tx{Day: "2026-12-11", Text: "B", Amount: -20000, Currency: "USD"},
		tx{Day: "2026-12-10", Text: "C", Amount: -6400, Currency: "USD"})...)
	w.database(func(db *sql.DB) error { // no command stores rates yet
		_, err := db.Exec(`UPDATE transactions SET amount_jpy =
			CASE description WHEN 'A' THEN -14998 WHEN 'B' THEN -9999 ELSE -10000 END WHERE currency = 'USD'`)
		return err
	})
	w.owner().wantToCheck("12-12 A: large", "12-10 C: large")
}

// The settings say from when on, and what is large.
func TestCheckFromSettings(t *testing.T) {
	file := settings()
	file["check"] = object{"from": "2026-12-11", "large_amount": 500}
	w := makeWorld(t, file)
	w.load(with(known("A"), tx{Day: "2026-12-10", Text: "A", Amount: -500}, tx{Day: "2026-12-11", Text: "A", Amount: -500},
		tx{Day: "2026-12-12", Text: "A", Amount: -499})...)
	w.owner().wantToCheck("12-11 A: large")

	// Without check.from, it is the first day after the move from ME.
	file = settings()
	delete(file, "check")
	w = moved(t, file, tx{Day: "2026-11-24", Text: "LAST IN ME", Amount: -50000}, tx{Day: "2026-11-01", Text: "KNOWN IN ME", Amount: -5})
	w.load(tx{Day: "2026-11-25", Text: "FIRST", Amount: -50000}, tx{Day: "2026-11-26", Text: "KNOWN IN ME", Amount: -7})
	w.owner().wantToCheck("11-25 FIRST: large new")
}

// "To check only" is about all periods: a shop can send a charge months late.
func TestAllPeriods(t *testing.T) {
	w := newWorld(t,
		tx{Day: "2026-12-10", Text: "OLD SHOP", Amount: -100, Category: "食費/外食"},
		tx{Day: "2027-01-10", Text: "TV", Amount: -50000, Account: "kumo_bank", Category: "日用品"},
		tx{Day: "2027-02-10", Text: "OLD SHOP", Amount: -300},
		tx{Day: "2027-02-11", Text: "SALARY", Amount: 1000},
		tx{Day: "2027-02-12", Text: "BOOK", Amount: -20, Account: "umi_dollar", Currency: "USD"})
	b := w.owner()
	b.wantToCheck("02-12 BOOK: large new", "01-10 TV: large new", "12-10 OLD SHOP: new")

	// The number is always there, and says the same everywhere.
	for _, target := range []string{"/", "/transactions?period=2027-01", "/transactions?period=2026-12", "/transactions?period=2026-10"} {
		p := b.open(target)
		p.wantTotal("to-check", 3)
		if _, filtered := b.choose("text", "nothing like this"); filtered.total("to-check") != 3 {
			t.Errorf("with a filter, %d rows are to check", filtered.total("to-check"))
		}
		var links []string
		for _, a := range p.addresses() {
			if u, err := url.Parse(a); err == nil && u.Query().Get("show") == "check" {
				links = append(links, a)
			}
		}
		if len(links) == 0 {
			t.Fatalf("%s: no link to the rows to check", target)
		}
		b.open(links[0]).want("BOOK", "TV", "OLD SHOP")
	}

	// In the list of a period, a row says if and why it is to check.
	p := b.open("/transactions?period=2027-02")
	for text, want := range map[string]string{"BOOK": "large new/no", "OLD SHOP": "/", "SALARY": "/"} {
		if got := p.reasons(p.row(text)) + "/" + p.checked(p.row(text)); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}

	// The other filters work with it, and it stays when they are sent.
	p = b.open("/transactions?show=check")
	p.wantTotal("out", 50100)
	p.wantTotal("no-yen", 1)
	var filters *node
	for _, f := range p.root.named("form") {
		if f.attr["action"] == "/filter" {
			filters = f
		}
	}
	for field, c := range map[string]struct {
		value string
		want  []string
	}{
		"text":     {"old", []string{"OLD SHOP"}},
		"account":  {"kumo_bank", []string{"TV"}},
		"category": {"食費", []string{"OLD SHOP"}},
	} {
		r := p.fill(filters)
		r.fields.Set(field, c.value)
		a := b.press(r)
		if a.code != http.StatusSeeOther {
			t.Fatalf("%s: status %d", field, a.code)
		}
		list := b.open(a.location)
		list.want(c.want...)
		list.wantTotal("to-check", 3)
	}

	for _, wrong := range []string{"show=x", "show="} {
		if a := b.get("/transactions?" + wrong); a.code != http.StatusBadRequest || strings.Contains(a.body, "data-row") {
			t.Errorf("%s: status %d", wrong, a.code)
		}
	}
}
