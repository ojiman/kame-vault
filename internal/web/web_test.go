package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
)

func newTestSite(t *testing.T) *site {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, config.FileName),
		[]byte(`{"accounts": [{"id": "my_bank", "name": "My Bank", "kind": "bank", "currency": "JPY"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	x, err := newSite(s, Options{Addr: "127.0.0.1:8080", Now: time.Now, Settings: cfg.CheckCurrent})
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// The number of a filter is only random: what makes it takes no argument. The filter
// itself is only in memory. The acceptance tests cannot prove that from outside.
func TestNumberOfAFilter(t *testing.T) {
	var _ func() string = random

	s := newTestSite(t)
	form := url.Values{"category": {"食費/外食"}, "account": {"my_bank"}, "text": {" Aoba "}}
	r := httptest.NewRequest(http.MethodPost, "/filter", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.filter(w, r)
	number, ok := strings.CutPrefix(w.Header().Get("Location"), "/transactions?filter=")
	if !ok || len(number) != len(random()) {
		t.Fatalf("to %q", w.Header().Get("Location"))
	}
	if want := (store.Filter{Category: "食費/外食", Account: "my_bank", Text: "Aoba"}); len(s.filters) != 1 || s.filters[number] != want {
		t.Errorf("in memory: %+v, want %+v", s.filters, want)
	}
}

// The arrows next to the month never lead to an empty page.
func TestAround(t *testing.T) {
	month := func(m int) pluginkit.Period { return pluginkit.Period{Year: 2026, Month: time.Month(m)} }
	periods := []pluginkit.Period{month(12), month(11), month(8)}
	for _, c := range []struct{ at, older, newer int }{
		{12, 11, 0}, {11, 8, 12}, {8, 0, 11}, {10, 8, 11}, {1, 0, 8},
	} {
		older, newer := around(periods, month(c.at))
		if (older == nil) != (c.older == 0) || older != nil && *older != month(c.older) ||
			(newer == nil) != (c.newer == 0) || newer != nil && *newer != month(c.newer) {
			t.Errorf("around month %d: %v and %v, want %d and %d", c.at, older, newer, c.older, c.newer)
		}
	}
}

// After a change of kv.json nothing goes on, also not a log-in: it would store a session.
func TestLogInWithChangedSettings(t *testing.T) {
	s := newTestSite(t)
	key, err := readKey(s.store.Dir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.store.Dir(), config.FileName), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, r := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/login", strings.NewReader(url.Values{"key": {key}}.Encode())),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/logout", nil),
		httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/login", nil),
	} {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Set-Cookie") != "" || !strings.Contains(w.Body.String(), "kv.json") {
			t.Errorf("%s %s: status %d, cookie %t", r.Method, r.URL.Path, w.Code, w.Header().Get("Set-Cookie") != "")
		}
	}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/static/kv.css", nil))
	if w.Code != http.StatusOK {
		t.Errorf("the style of the page that says it: status %d", w.Code)
	}
}

// Only "show all" ends the list of rows without a yen amount.
func TestNoYenStays(t *testing.T) {
	s := newTestSite(t)
	post := func(form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/filter", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.filter(w, r)
		return w
	}
	w := post(url.Values{"account": {"my_bank"}, "period": {"2026-11"}, "yen": {"none"}})
	to, err := url.Parse(w.Header().Get("Location"))
	if err != nil || to.Query().Get("yen") != "none" || to.Query().Get("filter") == "" {
		t.Errorf("status %d, to %q", w.Code, w.Header().Get("Location"))
	}
	if w := post(url.Values{"yen": {"x"}}); w.Code != http.StatusBadRequest {
		t.Errorf("a wrong value: status %d", w.Code)
	}
	for _, only := range []bool{true, false} {
		at := place{Period: "2026-11", filter: store.Filter{Period: pluginkit.Period{Year: 2026, Month: 11}, NoYen: only}}
		if only {
			at.Yen = "none"
		}
		p, err := s.listPage(at,
			[]pluginkit.Period{{Year: 2026, Month: 12}, {Year: 2026, Month: 11}, {Year: 2026, Month: 10}})
		if err != nil {
			t.Fatal(err)
		}
		var page strings.Builder
		if err := templates.ExecuteTemplate(&page, "transactions.html", p); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(p.Older, "yen=none") != only || strings.Contains(p.Newer, "yen=none") != only ||
			strings.Contains(page.String(), `type="hidden" name="yen" value="none"`) != only || strings.Contains(p.AllLink, "yen") {
			t.Errorf("only rows without yen %t: older %q, newer %q, all %q", only, p.Older, p.Newer, p.AllLink)
		}
	}
}

// kv can run for months.
func TestFiltersDoNotFillTheMemory(t *testing.T) {
	s := &site{filters: map[string]store.Filter{}}
	var last string
	for range maxFilters + 5 {
		last = s.remember(store.Filter{Text: "a"})
	}
	if _, ok := s.filterOf(last); !ok || len(s.filters) > maxFilters {
		t.Errorf("%d filters, the last one is there: %t", len(s.filters), ok)
	}
}

// A new import can take away the only reason of a checked row. The user can still take the
// check back.
func TestCheckedWithoutAReason(t *testing.T) {
	for _, c := range []struct {
		row  row
		form bool
	}{{row{Checked: true}, true}, {row{}, false}, {row{Reasons: []reason{{"new", "初めての店"}}}, true}} {
		var page strings.Builder
		if err := templates.ExecuteTemplate(&page, "transactions.html", listPage{Rows: []row{c.row}}); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(page.String(), `action="/transactions/0/checked"`) != c.form ||
			strings.Contains(page.String(), `name="to" value="no"><button class="plain">確認済み`) != c.row.Checked {
			t.Errorf("%+v: not the right form", c.row)
		}
	}
}
