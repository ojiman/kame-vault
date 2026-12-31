package m5check

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// some rows of December 2026: a new shop, a large purchase, two of the same, and a transfer.
var some = []tx{
	{Day: "2026-12-14", Text: "NEW SHOP", Amount: -300, Category: "食費"},
	{Day: "2026-12-13", Text: "TV", Amount: -50000},
	{Day: "2026-12-12", Text: "CAFE", Amount: -620, Memo: "MEMO OF THE CAFE"},
	{Day: "2026-12-11", Text: "MOVED", Amount: -7000, Flag: "transfer"},
	{Day: "2026-03-02", Text: "CAFE", Amount: -610},
}

func TestChecked(t *testing.T) {
	w := newWorld(t, some...)
	b := w.owner()
	before, others := w.state(), w.state("checked_rows")
	b.wantToCheck("12-14 NEW SHOP: new", "12-13 TV: large new")

	// From the list of rows to check, kv goes back to it, and the row is gone.
	list := b.open("/transactions?show=check")
	check := list.fill(list.form(list.row("TV"), "checked"))
	after := b.done(check)
	after.want("NEW SHOP")
	after.wantTotal("to-check", 1)
	w.same("a check changes nothing else", w.state("checked_rows"), others)

	// In its period it is still there, with its reasons.
	p := b.open(december)
	if row := p.row("TV"); p.checked(row) != "yes" || p.reasons(row) != "large new" || p.field(row, "totals") != "yes" {
		t.Errorf("TV: checked %q, reasons %q", p.checked(row), p.reasons(row))
	}
	p.wantTotal("out", 300+50000+620)

	// The same button on an old page does not take the check back.
	b.done(check)
	b.wantToCheck("12-14 NEW SHOP: new")

	// Undo.
	uncheck := p.fill(p.form(p.row("TV"), "checked"))
	b.done(uncheck)
	b.wantToCheck("12-14 NEW SHOP: new", "12-13 TV: large new")
	b.done(uncheck)
	b.wantToCheck("12-14 NEW SHOP: new", "12-13 TV: large new")
	w.same("after the undo", w.state(), before)
}

// An import never takes a check back.
func TestCheckedStays(t *testing.T) {
	cafe := func(id string) tx { return tx{Day: "2026-12-12", Text: "CAFE", Amount: -620, ID: id} }
	first := []tx{{Day: "2026-03-02", Text: "CAFE", Amount: -1, ID: "0"}, cafe("1"), cafe("2")}
	w := newWorld(t, first...)
	b := w.owner()
	b.wantToCheck("12-12 CAFE: repeated", "12-12 CAFE: repeated")
	for range 2 {
		p := b.open("/transactions?show=check")
		b.done(p.fill(p.form(p.rows()[0], "checked")))
	}
	b.wantToCheck()

	path := w.putInInbox(append(first, tx{Day: "2026-12-13", Text: "CAFE", Amount: -5, ID: "3"})...)
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	w.loadFile(path)
	b.wantToCheck()
	w.write("test-again.csv", string(text))
	w.mustKv("import", "--again", filepath.Join(w.dir, "test-again.csv"))
	b.wantToCheck()

	// A third one is a new question. The two that are checked stay checked.
	w.load(cafe("4"))
	b.wantToCheck("12-12 CAFE: repeated")
	listed := b.open("/transactions?show=check").rows()[0].attr["data-row"]
	month := b.open(december)
	for _, x := range w.all() {
		id := itoa(x.ID)
		if (x.ExternalID == "4") != (id == listed) {
			t.Errorf("the row %s from the bank is listed: %v", x.ExternalID, id == listed)
		}
		if x.ExternalID == "1" || x.ExternalID == "2" {
			if got := month.checked(month.root.with("data-row", id)[0]); got != "yes" {
				t.Errorf("the row %s from the bank: checked %q", x.ExternalID, got)
			}
		}
	}
}

func TestLeaveOutOfTotals(t *testing.T) {
	w := newWorld(t, some...)
	b := w.owner()
	const column = "transactions.include_in_totals"
	before, others := w.state(), w.state(column)
	p := b.open(december)
	leaveOut := p.fill(p.form(p.row("TV"), "totals"))
	p = b.done(leaveOut)
	p.want("NEW SHOP", "TV", "CAFE", "MOVED")
	p.wantTotal("out", 300+620)
	if got := p.field(p.row("TV"), "totals"); got != "no" {
		t.Errorf("TV in totals: %q", got)
	}
	w.same("totals change nothing else", w.state(column), others)
	b.wantToCheck("12-14 NEW SHOP: new", "12-13 TV: large new") // it is another question

	b.done(leaveOut) // an old page
	p = b.open(december)
	p.wantTotal("out", 300+620)
	putBack := p.fill(p.form(p.row("TV"), "totals"))
	b.done(putBack).wantTotal("out", 300+50000+620)
	b.done(putBack).wantTotal("out", 300+50000+620)
	w.same("after the undo", w.state(), before)

	// A transfer is in no total, and that cannot be changed here.
	for _, form := range p.row("MOVED").named("form") {
		if strings.HasSuffix(form.attr["action"], "/totals") {
			t.Error("a transfer has a form for totals")
		}
	}
	for _, r := range []request{leaveOut, putBack} {
		r.target = "/transactions/" + w.id("MOVED") + "/totals"
		b.refused("a transfer", r)
	}
}

// The page does the same as kv categorize.
func TestCategory(t *testing.T) {
	rows := []tx{{Day: "2026-12-14", Text: "SHOP", Amount: -1, Memo: "chosen"}, {Day: "2026-12-13", Text: "ＳＨＯＰ", Amount: -2},
		{Day: "2026-11-13", Text: "SHOP", Amount: -3}, {Day: "2026-12-12", Text: "SHOP", Amount: -4, Category: "日用品"},
		{Day: "2026-12-11", Text: "SHOP", Amount: -5, Account: "kumo_bank"}, {Day: "2026-12-10", Text: "OTHER", Amount: -6},
		{Day: "2026-12-09", Text: "", Amount: -7}, {Day: "2026-11-09", Text: "", Amount: -8}, {Day: "2026-12-08", Text: "MOVED", Amount: -9, Flag: "transfer"}}
	for _, c := range []struct {
		row      int
		category string
		filled   int
	}{{0, "食費/外食", 2}, {0, "食費", 2}, {0, "none", 0}, {3, "食費", 3}, {5, "その他", 0}, {6, "その他", 0}, {8, "食費", 0}} {
		page, command := newWorld(t, rows...), newWorld(t, rows...)
		txs, err := page.store.Transactions()
		if err != nil {
			t.Fatal(err)
		}
		id := ""
		for _, x := range txs {
			if x.Amount.Minor == rows[c.row].Amount {
				id = itoa(x.ID)
			}
		}
		b := page.owner()
		p := b.open(december)
		name := c.category
		if name == "none" {
			name = "未分類"
		}
		p = b.done(p.fill(p.form(p.root.with("data-row", id)[0], "category"), name))
		if got := p.total("filled"); got != c.filled && (c.filled > 0 || got != -1) {
			t.Errorf("%d to %s: the page says %d rows were filled, want %d", c.row, c.category, got, c.filled)
		}
		command.mustKv("categorize", id, c.category)
		got, want := page.state(), command.state()
		for _, table := range []string{"transactions", "learned_categories", "checked_rows"} {
			if !slices.Equal(got[table], want[table]) {
				t.Errorf("%d to %s: %s is\n  %s\nafter kv categorize\n  %s", c.row, c.category, table,
					strings.Join(got[table], "\n  "), strings.Join(want[table], "\n  "))
			}
		}
	}

	// All categories can be chosen, and no others.
	w := newWorld(t, some...)
	b := w.owner()
	p := b.open(december)
	form := p.form(p.row("TV"), "category")
	for _, c := range append([]string{"未分類"}, w.config.Categories.Tree...) {
		p.fill(form, c)
	}
	for _, wrong := range []string{"なし", "食費/なし", "外食", "食費/", "", "NONE", "<b>"} {
		r := p.fill(form)
		r.fields.Set("category", wrong)
		if a := b.refused("the category "+wrong, r); strings.Contains(a.body, "<b>") {
			t.Error("the answer repeats HTML")
		}
	}
	r := p.fill(form)
	r.fields.Del("category")
	b.refused("no category in the form", r)
}

// Card rows that the final file does not have (design §6.4).
func TestNotInFinal(t *testing.T) {
	file := settings()
	file["account_refs"] = append(file["account_refs"].([]object), object{"plugin": "smbc_card", "ref": "vpass", "account": "hoshi_card"})
	w := makeWorld(t, file)
	w.write("inbox/202701.csv", cp932(
		"2026/12/5,SHOP,ご本人,1回払い,,'27/01,500,500,,,,,",
		"2026/12/6,BOOKS,ご本人,1回払い,,'27/01,900,900,,,,,",
		"2026/12/28,LATE SHOP,ご本人,1回払い,,'27/01,700,700,,,,,"))
	w.loadFile(filepath.Join(w.dir, "inbox/202701.csv"))
	b := w.owner()
	if n := b.open(december).total("not-in-final"); n > 0 {
		t.Errorf("before the final file, %d rows are not in it", n)
	}
	w.write("inbox/202701.csv", cp932("EXAMPLE TARO,1234-56**-****-****,EXAMPLE CARD",
		"2026/12/05,SHOP,500,１,１,500,", ",,,,,500", ",,,,,500,"))
	w.loadFile(filepath.Join(w.dir, "inbox/202701.csv"))

	for _, target := range []string{"/", december, "/transactions?period=2027-01"} {
		b.open(target).wantTotal("not-in-final", 2) // of all periods
	}
	p := b.open(december)
	for text, marks := range map[string]int{"SHOP": 0, "BOOKS": 1} {
		if n := len(p.row(text).with("data-field", "not-in-final")); n != marks {
			t.Errorf("%s has %d marks, want %d", text, n, marks)
		}
	}
	report := func() string {
		w.write("test-more.csv", `[{"Day": "2026-12-20", "Text": "MORE", "Amount": -1}]`)
		return w.mustKv("import", filepath.Join(w.dir, "test-more.csv"))
	}
	if out := report(); !strings.Contains(out, "2 stored card rows are not in the final file") {
		t.Errorf("kv import says %s", out)
	}

	p = b.open("/transactions?show=not-in-final")
	p.want("LATE SHOP", "BOOKS")
	p = b.done(p.fill(p.form(p.row("LATE SHOP"), "totals")))
	p.want("BOOKS") // back to the same list
	p.wantTotal("not-in-final", 1)
	p = b.done(p.fill(p.form(p.row("BOOKS"), "totals")))
	p.want()
	if n := b.open(december).total("not-in-final"); n > 0 {
		t.Errorf("%d rows are left", n)
	}
	if out := report(); strings.Contains(out, "not in the final file") {
		t.Errorf("kv import still says %s", out)
	}
}

// changes returns one request for every change, and the undo of a category.
func (b *browser) changes() map[string]request {
	b.t.Helper()
	p := b.change("NEW SHOP", "category", "その他")
	if p.undo() == nil {
		b.t.Fatal("the change of a category cannot be taken back")
	}
	all := map[string]request{"undo": p.fill(p.undo())}
	row := p.row("TV")
	for _, what := range []string{"checked", "totals"} {
		all[what] = p.fill(p.form(row, what))
	}
	all["category"] = p.fill(p.form(row, "category"), "食費")
	return all
}

// Only the owner, only on this page, and only with a button.
func TestWhoCanChange(t *testing.T) {
	w := newWorld(t, some...)
	b := w.owner()
	changes := b.changes()
	before := w.state()
	unchanged := func(what string, r request, a answer, codes ...int) {
		t.Helper()
		if !slices.Contains(codes, a.code) || a.code == http.StatusSeeOther && a.location != "/login" {
			t.Errorf("%s, %s: status %d, to %q", what, r.target, a.code, a.location)
		}
		w.noData(what+", "+r.target, a)
		w.same(what+", "+r.target, w.state(), before)
	}

	// Sessions that are over.
	loggedOut, expired, reset := w.visitor(), w.visitor(), w.visitor()
	for _, old := range []*browser{loggedOut, expired, reset} {
		old.site = b.site
		if old.login(w.key()); len(old.cookies) == 0 {
			t.Fatal("no session")
		}
	}
	cookies := loggedOut.as(loggedOut.cookies)
	loggedOut.post("/logout", url.Values{})

	for name, r := range changes {
		for _, header := range []string{"Sec-Fetch-Site: cross-site", "Sec-Fetch-Site: same-site", "Origin: http://evil.example",
			"Origin: http://127.0.0.1:9999", "Origin: null"} {
			unchanged(name+" with "+header, r, b.press(r, header), http.StatusForbidden)
		}
		other := b.as(b.cookies)
		other.host = "evil.example"
		unchanged(name+" for another host", r, other.press(r), http.StatusForbidden)
		unchanged(name+" without a session", r, b.as(map[string]string{}).press(r), http.StatusSeeOther)
		unchanged(name+" after log-out", r, cookies.as(cookies.cookies).press(r), http.StatusSeeOther)
		unchanged(name+" after 90 days", r, func() answer {
			now := w.now
			defer func() { w.now = now }()
			w.now = now.AddDate(0, 0, 91)
			return expired.as(expired.cookies).press(r)
		}(), http.StatusSeeOther)
		for _, target := range []string{r.target, r.target + "?" + r.fields.Encode()} {
			unchanged("GET for "+name, r, b.get(target), http.StatusNotFound, http.StatusMethodNotAllowed)
		}
		if name == "undo" {
			continue
		}
		for _, id := range []string{"999999", "0", "-1", "x", "1x", "9223372036854775808"} {
			r.target = "/transactions/" + id + "/" + name
			unchanged(name+" of a row that does not exist", r, b.press(r), http.StatusNotFound, http.StatusBadRequest)
		}
	}
	w.mustKv("web-key", "reset")
	for name, r := range changes {
		unchanged(name+" with a session from before a reset", r, reset.as(reset.cookies).press(r), http.StatusSeeOther)
	}

	// The same requests work for the owner, so the refusals above say something.
	b = b.as(map[string]string{})
	if b.login(w.key()); len(b.cookies) == 0 {
		t.Fatal("no session")
	}
	for _, name := range []string{"undo", "checked", "totals", "category"} {
		if a := b.press(changes[name], "Origin: http://"+address); a.code != http.StatusSeeOther || a.location == "/login" {
			t.Errorf("%s for the owner: status %d, to %q", name, a.code, a.location)
		}
		now := w.state()
		if slices.Equal(now["transactions"], before["transactions"]) && slices.Equal(now["checked_rows"], before["checked_rows"]) {
			t.Errorf("%s changed nothing", name)
		}
		before = now
	}
}

// Only the file changes. No other kv has seen it.
func TestChangesWithChangedSettings(t *testing.T) {
	w := newWorld(t, some...)
	b := w.owner()
	changes := b.changes()
	before := w.state()
	w.write("kv.json", w.read("kv.json")+"\n")
	for name, r := range changes {
		a := b.press(r)
		if a.code != http.StatusServiceUnavailable || !strings.Contains(a.body, "kv.json") {
			t.Errorf("%s: status %d", name, a.code)
		}
		w.noData(name, a)
		w.same(name, w.state(), before)
	}
}

// After a change kv shows the same list, and its address says nothing about it.
func TestBackToTheSameList(t *testing.T) {
	w := newWorld(t, append(slices.Clone(some),
		tx{Day: "2026-12-15", Text: "TELESCOPE", Amount: -5, Account: "umi_dollar", Currency: "USD", Category: "食費/外食"})...)
	b := w.owner()
	// ready opens a list, and returns a change that can be sent from there. An undo needs a
	// change of a category before it.
	ready := func(target, what string) request {
		p := b.open(target)
		if what == "undo" { // to another category that is in the filter too
			form := p.form(p.rows()[0], "category")
			category := "食費/外食"
			if p.fill(form).fields.Get("category") == category {
				category = "食費/食料品"
			}
			return b.undoOf(b.done(p.fill(form, category)))
		}
		return p.fill(p.form(p.rows()[0], what))
	}
	filtered, _ := b.choose("text", "telescope", "account", "umi_dollar", "category", "食費")
	for _, target := range []string{december, "/transactions?show=check", december + "&yen=none", filtered, filtered + "&show=check", filtered + "&yen=none"} {
		from, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		for _, what := range []string{"totals", "category", "undo", "checked"} {
			r := ready(target, what)
			a := b.press(r)
			to, err := url.Parse(a.location)
			if err != nil || a.code != http.StatusSeeOther || to.Path != "/transactions" || to.Host != "" {
				t.Fatalf("%s from %s: status %d, to %q", what, target, a.code, a.location)
			}
			for _, name := range []string{"show", "yen", "filter"} {
				if to.Query().Get(name) != from.Query().Get(name) || to.Query().Has(name) != from.Query().Has(name) {
					t.Errorf("%s from %s: to %q", what, target, a.location)
				}
			}
			if from.Query().Get("show") == "" && to.Query().Get("period") != "2026-12" {
				t.Errorf("%s from %s: to %q", what, target, a.location)
			}
			addresses := append(b.open(a.location).addresses(), a.location)
			for _, address := range addresses {
				text, err := url.QueryUnescape(address)
				if err != nil {
					t.Fatal(err)
				}
				for _, private := range []string{"telescope", "食", "dollar"} {
					if strings.Contains(strings.ToLower(text), private) {
						t.Errorf("%s from %s: the address %q has %q", what, target, address, private)
					}
				}
			}
			// Back to what it was, for the next one.
			if what == "totals" || what == "checked" {
				p := b.open(december)
				for _, row := range p.rows() {
					if row.attr["data-row"] == strings.Split(r.target, "/")[2] {
						b.done(p.fill(p.form(row, what)))
					}
				}
			}
		}
	}

	// No field of a form can send the browser somewhere else.
	for _, what := range []string{"totals", "category", "undo", "checked"} {
		for name := range ready(filtered, what).fields {
			for _, bad := range []string{"https://evil.example/", "//evil.example/", `/\evil.example`, "/logout", "\r\nX: y"} {
				r := ready(filtered, what)
				r.fields.Set(name, bad)
				a := b.press(r)
				if a.code == http.StatusSeeOther {
					if u, err := url.Parse(a.location); err != nil || u.Host != "" || u.Scheme != "" || u.Path != "/transactions" || strings.Contains(a.location, "evil") {
						t.Errorf("%s with %s = %q leads to %q", what, name, bad, a.location)
					}
				} else {
					if a.code < 400 || a.code > 499 {
						t.Errorf("%s with %s = %q: status %d", what, name, bad, a.code)
					}
					w.noData(what+" with a wrong "+name, a)
				}
			}
		}
	}
}

// What the user does here is no difference for kv verify.
func TestVerifyAfterChanges(t *testing.T) {
	file := settings()
	file["check"] = object{"from": "2026-10-23"} // so that ME rows can be checked too
	w := moved(t, file, tx{Day: "2026-11-02", Text: "TV", Amount: -50000}, tx{Day: "2026-11-03", Text: "CAFE", Amount: -5, Category: "食費/外食"})
	w.write("exports/mf_cf_2026-11.csv", w.read("inbox/mf_cf_2026-11.csv"))
	b := w.owner()
	for _, what := range []string{"checked", "totals", "category"} {
		p := b.open("/transactions?period=2026-11")
		b.done(p.fill(p.form(p.row("TV"), what), map[string][]string{"category": {"日用品"}}[what]...))
		if out := w.mustKv("verify", "mf_me", filepath.Join(w.dir, "exports")); !strings.Contains(out, "2026-11: ok") {
			t.Errorf("after %s: %s", what, out)
		}
	}
}
