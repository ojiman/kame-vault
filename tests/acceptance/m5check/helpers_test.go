// Package m5check holds the acceptance tests for checking and correcting on the
// transactions page: which spending is listed (design §6.9), the three changes, and the
// undo of a category (design §10.2). The owner reviews them as the definition of
// "correct"; after that, agents may not edit them.
//
// All data is made up. The tests read the page by the marks of tests/acceptance/m5page
// (data-row, data-field, data-total) and by these:
//
//	data-field="reasons"       in a row that has a reason to be checked. In it, data-reason is
//	                           on each reason: large, new, repeated.
//	data-field="checked"       in the same rows, with data-value="yes" or "no"
//	data-field="not-in-final"  in a card row that the final file does not have
//	data-total="to-check"      how many rows are to check, of all periods and all filters
//	data-total="not-in-final"  how many are not in the final file; not there if none is
//	data-total="filled"        after a change of a category: how many other rows got it
//	?show=check, ?show=not-in-final   only these rows, of all periods
//
// Every change is a form with POST in its row: /transactions/<ID>/checked, …/totals, and
// …/category with a <select name="category">. The one for the undo goes to /undo. The
// other fields are up to kv: the tests send a form as a browser does.
package m5check

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/japanese"

	"github.com/ojiman/kame-vault/internal/cli"
	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/internal/web"
	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins"
)

// --- A made-up bank -----------------------------------------------------------

// tx is a transaction in a made-up file. The zero value of a field says nothing.
type tx struct {
	Day      string // 2026-12-05
	Text     string
	Amount   int64  // negative = money out
	Account  string // the ID of the account; empty = hoshi_card
	Currency string // empty = JPY
	Category string // its full name in the tree
	Memo     string
	Flag     string // "out" (of totals) or "transfer"
	ID       string // from the bank
}

// bank is a plugin for files that are a list of tx as JSON.
type bank struct{}

func (bank) Info() pluginkit.Info {
	return pluginkit.Info{ID: "test", Name: "Test", Kind: pluginkit.KindBank}
}

func (bank) Detect(name string, _ []byte) bool { return strings.HasPrefix(name, "test") }

func (bank) Parse(r io.Reader, _ string) (*pluginkit.Result, error) {
	var list []tx
	if err := json.NewDecoder(r).Decode(&list); err != nil {
		return nil, errors.New("not a test file")
	}
	res := &pluginkit.Result{}
	for i, x := range list {
		date, err := pluginkit.ParseDate(x.Day, "2006-01-02")
		if err != nil {
			return nil, err
		}
		yes, no := true, false
		hints := pluginkit.Hints{Category: x.Category, IsTransfer: &no, IncludeInTotals: &yes}
		switch x.Flag {
		case "out":
			hints.IncludeInTotals = &no
		case "transfer":
			hints.IsTransfer = &yes
		}
		res.Transactions = append(res.Transactions, pluginkit.Transaction{
			Line: i + 1, AccountRef: or(x.Account, "hoshi_card"), Date: date,
			Amount:      pluginkit.Money{Minor: x.Amount, Currency: or(x.Currency, "JPY")},
			Description: x.Text, Memo: x.Memo, Hints: hints, ExternalID: x.ID,
		})
	}
	return res, nil
}

func or(s, otherwise string) string {
	if s == "" {
		return otherwise
	}
	return s
}

// --- A data folder ------------------------------------------------------------

type object = map[string]any

// settings is a kv.json with three accounts. A period starts on the 25th, or on the last
// business day before it: 2026-12 is 11-25 to 12-24, and 2027-01 is 12-25 to 01-24.
func settings() object {
	same := object{} // the files use the names of the default tree
	for _, c := range []string{"食費", "食費/食料品", "食費/外食", "その他", "その他/特別な支出", "車", "車/その他", "日用品", "収入/給与・賞与"} {
		same[c] = c
	}
	account := func(id, name, kind, currency string) object {
		return object{"id": id, "name": name, "kind": kind, "currency": currency}
	}
	ref := func(id string) object { return object{"plugin": "test", "ref": id, "account": id} }
	return object{
		"accounts": []object{account("hoshi_card", "Hoshi Card", "card", "JPY"),
			account("kumo_bank", "Kumo Bank", "bank", "JPY"), account("umi_dollar", "Umi Dollar", "bank", "USD")},
		"account_refs":      []object{ref("hoshi_card"), ref("kumo_bank"), ref("umi_dollar")},
		"period":            object{"start_day": 25, "shift": "previous_business_day"},
		"source_categories": object{"test": same},
		"check":             object{"from": "2026-12-01"},
	}
}

type world struct {
	t       *testing.T
	dir     string
	store   *store.Store
	config  *config.Config
	now     time.Time // what the page thinks it is
	plugins []pluginkit.Plugin
	files   int
}

// newWorld makes a data folder with these transactions.
func newWorld(t *testing.T, rows ...tx) *world {
	t.Helper()
	w := makeWorld(t, settings())
	if len(rows) > 0 {
		w.load(rows...)
	}
	return w
}

func makeWorld(t *testing.T, file object) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), now: time.Date(2026, 12, 31, 3, 0, 0, 0, time.UTC),
		plugins: append(plugins.All(), bank{})}
	w.writeSettings(file)
	w.open()
	return w
}

func (w *world) writeSettings(file object) {
	w.t.Helper()
	text, err := json.Marshal(file)
	if err != nil {
		w.t.Fatal(err)
	}
	w.write("kv.json", string(text))
}

// write makes a file in the data folder.
func (w *world) write(name, text string) {
	w.t.Helper()
	path := filepath.Join(w.dir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) read(name string) string {
	w.t.Helper()
	data, err := os.ReadFile(filepath.Join(w.dir, name))
	if err != nil {
		w.t.Fatal(err)
	}
	return string(data)
}

func (w *world) open() {
	w.t.Helper()
	var err error
	if w.config, err = config.Load(w.dir); err != nil {
		w.t.Fatalf("kv.json: %v", err)
	}
	if w.store, err = store.Open(w.dir, w.config); err != nil {
		w.t.Fatalf("open: %v", err)
	}
	w.t.Cleanup(func() { w.store.Close() })
}

// putInInbox makes a file with these transactions and returns its path.
func (w *world) putInInbox(rows ...tx) string {
	w.t.Helper()
	text, err := json.Marshal(rows)
	if err != nil {
		w.t.Fatal(err)
	}
	w.files++
	name := fmt.Sprintf("inbox/test%d.csv", w.files)
	w.write(name, string(text))
	return filepath.Join(w.dir, name)
}

func (w *world) load(rows ...tx) { w.t.Helper(); w.loadFile(w.putInInbox(rows...)) }

func (w *world) loadFile(path string) {
	w.t.Helper()
	reports, err := importer.Files(w.store, []string{path}, importer.Options{Plugins: w.plugins})
	if err != nil || len(reports) != 1 || reports[0].Status == importer.Refused {
		w.t.Fatalf("import: %+v, %v", reports, err)
	}
}

// key is the owner's key.
func (w *world) key() string { w.t.Helper(); return strings.TrimSpace(w.read(web.KeyFile)) }

// kv runs a command, at a terminal or without one.
func (w *world) kv(terminal bool, args ...string) (code int, output string) {
	var out bytes.Buffer
	code = cli.Run(args, cli.Env{DataDir: w.dir, Terminal: terminal, Plugins: w.plugins, Stdout: &out, Stderr: &out,
		Context: context.Background()})
	return code, out.String()
}

// mustKv is kv at a terminal, for a command that has to work.
func (w *world) mustKv(args ...string) string {
	w.t.Helper()
	code, output := w.kv(true, args...)
	if code != 0 {
		w.t.Fatalf("kv %s: %d, %s", strings.Join(args, " "), code, output)
	}
	return output
}

// database opens the database without kv.
func (w *world) database(f func(db *sql.DB) error) {
	w.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(w.dir, store.FileName))
	if err != nil {
		w.t.Fatal(err)
	}
	if err := errors.Join(f(db), db.Close()); err != nil {
		w.t.Fatal(err)
	}
}

// --- A browser ----------------------------------------------------------------

const address = "127.0.0.1:8080"

// browser sends requests to the site, without a network. It sends no headers of its own,
// as a program that is no browser.
type browser struct {
	*world
	site    http.Handler
	host    string
	cookies map[string]string
}

// visitor returns a browser that is not logged in.
func (w *world) visitor() *browser {
	w.t.Helper()
	site, err := web.New(w.store, web.Options{Addr: address, Now: func() time.Time { return w.now }, Settings: w.config.CheckCurrent})
	if err != nil {
		w.t.Fatalf("the site does not start: %v", err)
	}
	return &browser{world: w, site: site, host: address, cookies: map[string]string{}}
}

// owner returns a browser that is logged in.
func (w *world) owner() *browser {
	w.t.Helper()
	b := w.visitor()
	if a := b.login(w.key()); a.code != http.StatusSeeOther || len(b.cookies) == 0 {
		w.t.Fatalf("log-in with the right key: %d, %d cookies", a.code, len(b.cookies))
	}
	return b
}

// as returns the same browser with other cookies.
func (b *browser) as(cookies map[string]string) *browser {
	other := *b
	other.cookies = maps.Clone(cookies)
	return &other
}

type answer struct {
	code     int
	location string
	header   http.Header
	cookies  []*http.Cookie
	body     string
}

func (b *browser) get(target string, headers ...string) answer {
	b.t.Helper()
	return b.send(http.MethodGet, target, nil, headers...)
}

func (b *browser) post(target string, form url.Values, headers ...string) answer {
	b.t.Helper()
	return b.send(http.MethodPost, target, form, headers...)
}

func (b *browser) login(key string) answer {
	b.t.Helper()
	return b.post("/login", url.Values{"key": {key}})
}

// send sends a request with headers like "Origin: null", and keeps the cookies.
func (b *browser) send(method, target string, form url.Values, headers ...string) answer {
	b.t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
	r.Host = b.host
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for _, h := range headers {
		name, value, _ := strings.Cut(h, ": ")
		r.Header.Set(name, value)
	}
	for name, value := range b.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	rec := httptest.NewRecorder()
	b.site.ServeHTTP(rec, r)
	res := rec.Result()
	for _, c := range res.Cookies() {
		if c.MaxAge < 0 || c.Value == "" {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}
	return answer{res.StatusCode, res.Header.Get("Location"), res.Header, res.Cookies(), rec.Body.String()}
}

// open loads a page that has to work.
func (b *browser) open(target string) *page {
	b.t.Helper()
	a := b.get(target)
	for a.code == http.StatusSeeOther { // for example from / to the page
		a = b.get(a.location)
	}
	if a.code != http.StatusOK {
		b.t.Fatalf("%s: status %d: %s", target, a.code, a.body)
	}
	return read(b.t, a.body)
}

// choose sends the form with the filters: choose("category", "食費", "account", "kumo_bank").
// It returns the address of the list, and the list.
func (b *browser) choose(filters ...string) (string, *page) {
	b.t.Helper()
	form := url.Values{"period": {"2026-12"}, "category": {""}, "account": {""}, "text": {""}}
	for i := 0; i < len(filters); i += 2 {
		if !form.Has(filters[i]) {
			b.t.Fatalf("there is no filter %q", filters[i])
		}
		form.Set(filters[i], filters[i+1])
	}
	a := b.post("/filter", form)
	if a.code != http.StatusSeeOther {
		b.t.Fatalf("filter %q: status %d: %s", filters, a.code, a.body)
	}
	return a.location, b.open(a.location)
}

// --- A page -------------------------------------------------------------------

// node is an element of a page.
type node struct {
	name     string
	attr     map[string]string
	children []*node // a text is a node without a name
	text     string
}

type page struct {
	t    *testing.T
	root *node
}

// read parses HTML. The pages of kv close every element, so the parser for XML can do it.
func read(t *testing.T, body string) *page {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(body))
	d.Strict, d.AutoClose, d.Entity = false, xml.HTMLAutoClose, xml.HTMLEntity
	open := []*node{{}}
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("the page is not well-formed: %v\n%s", err, body)
		}
		last := open[len(open)-1]
		switch x := token.(type) {
		case xml.StartElement:
			n := &node{name: strings.ToLower(x.Name.Local), attr: map[string]string{}}
			for _, a := range x.Attr {
				n.attr[strings.ToLower(a.Name.Local)] = a.Value
			}
			last.children = append(last.children, n)
			open = append(open, n)
		case xml.EndElement:
			open = open[:len(open)-1]
		case xml.CharData:
			last.children = append(last.children, &node{text: string(x)})
		}
	}
	return &page{t, open[0]}
}

// all returns every element for which f is true.
func (n *node) all(f func(*node) bool) []*node {
	var out []*node
	for _, c := range n.children {
		if c.name != "" && f(c) {
			out = append(out, c)
		}
		out = append(out, c.all(f)...)
	}
	return out
}

func (n *node) named(names ...string) []*node {
	return n.all(func(c *node) bool { return slices.Contains(names, c.name) })
}

func (n *node) with(attr, value string) []*node {
	return n.all(func(c *node) bool { got, ok := c.attr[attr]; return ok && got == value })
}

// content is the text of an element, without buttons.
func (n *node) content() string {
	out := n.text
	for _, c := range n.children {
		if c.name != "button" {
			out += c.content()
		}
	}
	return out
}

// selected is the value of the chosen option of a <select>.
func (n *node) selected() string {
	options := n.named("option")
	for _, o := range options {
		if _, ok := o.attr["selected"]; ok {
			return o.attr["value"]
		}
	}
	if len(options) > 0 {
		return options[0].attr["value"]
	}
	return ""
}

// field is one part of a row, or "" if the row does not show it.
func (p *page) field(row *node, name string) string {
	p.t.Helper()
	found := row.with("data-field", name)
	if len(found) == 0 && name == "memo" {
		return ""
	}
	if len(found) != 1 {
		p.t.Fatalf("row %s has %d fields %q", row.attr["data-row"], len(found), name)
	}
	n := found[0]
	switch name {
	case "date":
		for _, c := range append(n.named("time"), n) {
			if c.name == "time" {
				return c.attr["datetime"]
			}
		}
	case "amount": // "-1,234円" is -1234, "-12.50 USD" is -12.50USD
		return strings.NewReplacer(",", "", "円", "", " ", "").Replace(strings.TrimSpace(n.content()))
	case "totals":
		return n.attr["data-value"]
	case "category": // a later version can have a choice here
		if s := n.named("select"); len(s) == 1 {
			return s[0].selected()
		}
	}
	return strings.TrimSpace(n.content())
}

func (p *page) rows() []*node {
	return p.root.all(func(n *node) bool { _, ok := n.attr["data-row"]; return ok })
}

// texts returns the descriptions of the rows, from the top.
func (p *page) texts() []string {
	p.t.Helper()
	out := []string{}
	for _, r := range p.rows() {
		out = append(out, p.field(r, "description"))
	}
	return out
}

// want checks which rows are on the page, from the top.
func (p *page) want(texts ...string) {
	p.t.Helper()
	if got := p.texts(); !slices.Equal(got, texts) {
		p.t.Errorf("rows:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(texts, "\n  "))
	}
	p.wantTotal("rows", len(texts))
}

// wantTotal checks a number above the list, without its sign and its unit.
func (p *page) wantTotal(name string, want int) {
	p.t.Helper()
	found := p.root.with("data-total", name)
	if len(found) != 1 {
		p.t.Errorf("the page has %d totals %q", len(found), name)
		return
	}
	digits := strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, found[0].content())
	if digits != fmt.Sprint(want) {
		p.t.Errorf("%s: %q, want %d", name, strings.TrimSpace(found[0].content()), want)
	}
}

// choice returns a <select> or <input> of the form with the filters.
func (p *page) choice(name string) *node {
	p.t.Helper()
	for _, form := range p.root.named("form") {
		if form.attr["action"] != "/filter" {
			continue
		}
		if found := form.with("name", name); len(found) == 1 {
			return found[0]
		}
	}
	p.t.Fatalf("the form with the filters has no %q", name)
	return nil
}

func (p *page) title() string {
	p.t.Helper()
	found := p.root.named("title")
	if len(found) != 1 {
		p.t.Fatalf("the page has %d titles", len(found))
	}
	return found[0].content()
}

// addresses returns every address on the page.
func (p *page) addresses() []string {
	var out []string
	p.root.all(func(n *node) bool {
		for _, a := range []string{"href", "src", "action", "formaction"} {
			if v, ok := n.attr[a]; ok {
				out = append(out, v)
			}
		}
		return false
	})
	return out
}

// --- What is new on the page --------------------------------------------------

// row finds the only row with this description.
func (p *page) row(text string) *node {
	p.t.Helper()
	var found []*node
	for _, r := range p.rows() {
		if p.field(r, "description") == text {
			found = append(found, r)
		}
	}
	if len(found) != 1 {
		p.t.Fatalf("%d rows %q on the page: %q", len(found), text, p.texts())
	}
	return found[0]
}

// reasons returns why a row is to check, for example "large new".
func (p *page) reasons(row *node) string {
	p.t.Helper()
	var out []string
	for _, field := range row.with("data-field", "reasons") {
		for _, name := range []string{"large", "new", "repeated"} {
			for _, r := range field.with("data-reason", name) {
				if strings.TrimSpace(r.content()) == "" {
					p.t.Errorf("the reason %q has no words", name)
				}
				out = append(out, name)
			}
		}
		if n := len(field.all(func(n *node) bool { _, ok := n.attr["data-reason"]; return ok })); n != len(out) {
			p.t.Errorf("%d reasons, but only %q are known", n, out)
		}
	}
	return strings.Join(out, " ")
}

// checked is "yes" or "no", or "" for a row without a reason.
func (p *page) checked(row *node) string {
	p.t.Helper()
	found := row.with("data-field", "checked")
	if (len(found) == 1) != (p.reasons(row) != "") || len(found) > 1 {
		p.t.Fatalf("row %q has the reasons %q and %d fields \"checked\"", p.field(row, "description"), p.reasons(row), len(found))
	}
	if len(found) == 0 {
		return ""
	}
	return found[0].attr["data-value"]
}

// total is a number above the list, or -1 if it is not there.
func (p *page) total(name string) int {
	p.t.Helper()
	found := p.root.with("data-total", name)
	if len(found) == 0 {
		return -1
	}
	n := 0
	for _, r := range found[0].content() {
		if r >= '0' && r <= '9' {
			n = n*10 + int(r-'0')
		}
	}
	return n
}

// toCheck returns the rows to check of all periods, like "12-10 SHOP: large new", the
// newest day first. The order within a day is up to kv, so here it is always by text.
func (b *browser) toCheck() []string {
	b.t.Helper()
	p := b.open("/transactions?show=check")
	out, day, first := []string{}, "9999", 0
	for i, r := range p.rows() {
		if date := p.field(r, "date"); date > day {
			b.t.Errorf("%s is listed after %s", date, day)
		} else if date < day {
			slices.Sort(out[first:])
			day, first = date, i
		}
		out = append(out, strings.TrimSpace(p.field(r, "date")[5:]+" "+p.field(r, "description"))+": "+p.reasons(r))
		if p.checked(r) != "no" {
			b.t.Errorf("%s is listed, and checked is %q", out[len(out)-1], p.checked(r))
		}
	}
	slices.Sort(out[first:])
	p.wantTotal("rows", len(out))
	p.wantTotal("to-check", len(out))
	return out
}

func (b *browser) wantToCheck(want ...string) {
	b.t.Helper()
	if got := b.toCheck(); !slices.Equal(got, want) {
		b.t.Errorf("to check:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// form finds the form of a change in a row: checked, totals, or category.
func (p *page) form(row *node, what string) *node {
	p.t.Helper()
	action := "/transactions/" + row.attr["data-row"] + "/" + what
	var found []*node
	for _, f := range row.named("form") {
		if f.attr["action"] == action {
			found = append(found, f)
		}
	}
	if len(found) != 1 {
		p.t.Fatalf("row %q has %d forms for %s", p.field(row, "description"), len(found), action)
	}
	return found[0]
}

// undo finds the form that takes the last category change back, or nil.
func (p *page) undo() *node {
	p.t.Helper()
	var found []*node
	for _, f := range p.root.named("form") {
		if f.attr["action"] == "/undo" {
			found = append(found, f)
		}
	}
	switch len(found) {
	case 0:
		return nil
	case 1:
		return found[0]
	}
	p.t.Fatalf("%d forms to undo", len(found))
	return nil
}

// request is a form that is ready to be sent.
type request struct {
	target string
	fields url.Values
}

// fill reads a form as a browser does when its only button is pressed. A category is
// chosen by its name on the page.
func (p *page) fill(form *node, category ...string) request {
	p.t.Helper()
	if !strings.EqualFold(form.attr["method"], "post") {
		p.t.Fatalf("the form for %s has the method %q", form.attr["action"], form.attr["method"])
	}
	r := request{form.attr["action"], url.Values{}}
	for _, n := range form.named("input", "select", "button") {
		name, value := n.attr["name"], n.attr["value"]
		switch {
		case name == "":
			continue
		case n.name == "select":
			value = n.selected()
		case n.attr["type"] == "checkbox" || n.attr["type"] == "radio":
			if _, ok := n.attr["checked"]; !ok {
				continue
			}
		}
		r.fields.Add(name, value)
	}
	if len(category) == 0 {
		return r
	}
	for _, s := range form.with("name", "category") {
		for _, o := range s.named("option") {
			if o.attr["value"] == category[0] || strings.TrimSpace(o.content()) == category[0] {
				r.fields.Set("category", o.attr["value"])
				return r
			}
		}
	}
	p.t.Fatalf("the category %q cannot be chosen", category[0])
	return r
}

func (b *browser) press(r request, headers ...string) answer {
	b.t.Helper()
	return b.post(r.target, r.fields, headers...)
}

// done sends a change that has to work, and returns the list after it.
func (b *browser) done(r request) *page {
	b.t.Helper()
	a := b.press(r)
	if a.code != http.StatusSeeOther || !strings.HasPrefix(a.location, "/transactions") {
		b.t.Fatalf("%s: status %d, to %q: %s", r.target, a.code, a.location, a.body)
	}
	return b.open(a.location)
}

const december = "/transactions?period=2026-12"

// change makes a change in a row of December 2026, and returns the list after it.
func (b *browser) change(text, what string, category ...string) *page {
	b.t.Helper()
	p := b.open(december)
	return b.done(p.fill(p.form(p.row(text), what), category...))
}

// --- What is stored -----------------------------------------------------------

// state returns the rows of all tables. Tables and columns ("transactions.category") can
// be left out. Log-ins and the counter of changes are never in it.
func (w *world) state(without ...string) map[string][]string {
	w.t.Helper()
	without = append(without, "web_sessions", "settings.category_changes", "checked_rows.checked_at")
	list := func(db *sql.DB, query string) (out []string, err error) {
		rows, err := db.Query(query)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, rows.Err()
	}
	all := map[string][]string{}
	w.database(func(db *sql.DB) error {
		tables, err := list(db, "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
		if err != nil {
			return err
		}
		for _, table := range tables {
			if slices.Contains(without, table) {
				continue
			}
			columns, err := list(db, "SELECT name FROM pragma_table_info('"+table+"')")
			if err != nil {
				return err
			}
			columns = slices.DeleteFunc(columns, func(c string) bool { return slices.Contains(without, table+"."+c) })
			if all[table], err = list(db, "SELECT json_array("+strings.Join(columns, ", ")+") FROM "+table+" ORDER BY 1"); err != nil {
				return err
			}
		}
		return nil
	})
	return all
}

// same checks that two states are equal, and says which tables are not.
func (w *world) same(what string, got, want map[string][]string) {
	w.t.Helper()
	for table := range want {
		if !slices.Equal(got[table], want[table]) {
			w.t.Errorf("%s: %s is\n  %s\nwant\n  %s", what, table, strings.Join(got[table], "\n  "), strings.Join(want[table], "\n  "))
		}
	}
}

// refused sends a request that must change nothing.
func (b *browser) refused(what string, r request, headers ...string) answer {
	b.t.Helper()
	before := b.state()
	a := b.press(r, headers...)
	if a.code < 400 || a.code > 499 {
		b.t.Errorf("%s: %s: status %d, to %q", what, r.target, a.code, a.location)
	}
	b.noData(what+", "+r.target, a)
	b.same(what, b.state(), before)
	return a
}

// noData checks that an answer says nothing about any stored row, not even as plain text.
func (w *world) noData(what string, a answer) {
	w.t.Helper()
	private := []string{"data-row"}
	amounts := map[string]bool{}
	for _, x := range w.all() {
		private = append(private, x.Description, x.Memo)
		n := max(x.Amount.Minor, -x.Amount.Minor)
		if x.Amount.Currency == "USD" {
			amounts[fmt.Sprintf("%d.%02d", n/100, n%100)] = true
		} else {
			amounts[itoa(n)] = true
		}
	}
	for _, x := range w.config.Accounts {
		private = append(private, x.ID, x.Name)
	}
	where, err := url.QueryUnescape(a.location)
	if err != nil {
		w.t.Errorf("%s: to %q: %v", what, a.location, err)
	}
	for _, text := range private {
		if text = strings.TrimSpace(text); text != "" && strings.Contains(html.UnescapeString(a.body)+"\n"+where, text) {
			w.t.Errorf("%s: the answer has %q", what, text)
		}
	}
	// A number of one or two digits can be something else, so it needs a currency.
	for _, m := range amountInText.FindAllStringSubmatch(html.UnescapeString(a.body)+"\n"+where, -1) {
		if n := strings.ReplaceAll(m[2], ",", ""); amounts[n] && (len(n) > 2 || m[1] != "" || m[3] != "") {
			w.t.Errorf("%s: the answer has the amount %q", what, m[0])
		}
	}
}

// amountInText is a number, with its currency if there is one before or after it.
var amountInText = regexp.MustCompile(`((?:[¥￥$円]|JPY|USD)\s*[-−+]?\s*)?([0-9][0-9,]*(?:\.[0-9]+)?)(\s*(?:円|JPY|USD))?`)

// id is the number of the only row with this description.
func (w *world) id(text string) string {
	w.t.Helper()
	txs, err := w.store.Transactions()
	if err != nil {
		w.t.Fatal(err)
	}
	var found []string
	for _, t := range txs {
		if t.Description == text {
			found = append(found, fmt.Sprint(t.ID))
		}
	}
	if len(found) != 1 {
		w.t.Fatalf("%d rows %q", len(found), text)
	}
	return found[0]
}

// --- Money Forward ME ---------------------------------------------------------

func cp932(lines ...string) string {
	text, err := japanese.ShiftJIS.NewEncoder().String(strings.Join(lines, "\r\n") + "\r\n")
	if err != nil {
		panic(err)
	}
	return text
}

// moved makes a data folder after the move from ME, with these ME rows of the period
// 2026-11 (10-23 to 11-24). Later rows come from other files.
func moved(t *testing.T, file object, me ...tx) *world {
	t.Helper()
	month := object{"start_day": 25, "shift": "previous_business_day"}
	file["migration"] = object{"cutover": "2026-11", "me_period": month}
	file["account_refs"] = append(file["account_refs"].([]object), object{"plugin": "mf_me", "ref": "ME Card", "account": "hoshi_card"})
	file["source_categories"].(object)["mf_me"] = object{"食費/外食": "食費/外食", "食費/食料品": "食費/食料品"}
	w := makeWorld(t, file)
	lines := []string{`"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"`}
	for i, x := range me {
		major, minor, _ := strings.Cut(or(x.Category, "未分類/未分類"), "/")
		lines = append(lines, fmt.Sprintf(`"1","%s","%s","%d","ME Card","%s","%s","","0","me%d"`,
			strings.ReplaceAll(x.Day, "-", "/"), x.Text, x.Amount, major, minor, i))
	}
	w.write("inbox/mf_cf_2026-11.csv", cp932(lines...))
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC) // exported after the end of the period
	if err := os.Chtimes(filepath.Join(w.dir, "inbox/mf_cf_2026-11.csv"), at, at); err != nil {
		t.Fatal(err)
	}
	w.mustKv("migrate", "confirm")
	w.loadFile(filepath.Join(w.dir, "inbox/mf_cf_2026-11.csv"))
	return w
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func (w *world) all() []store.Transaction {
	w.t.Helper()
	txs, err := w.store.Transactions()
	if err != nil {
		w.t.Fatal(err)
	}
	return txs
}

// by is where the category of a row comes from (design §6.8), or "".
func (w *world) by(id string) (by string) {
	w.t.Helper()
	w.database(func(db *sql.DB) error {
		return db.QueryRow("SELECT coalesce(category_by, '') FROM transactions WHERE id = ?", id).Scan(&by)
	})
	return by
}
