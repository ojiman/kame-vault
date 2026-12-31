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
