package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/money"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
)

// maxFilters is how many filters kv remembers. Then it forgets all of them, and the page
// asks to choose the filters again.
const maxFilters = 10000

// choice is an <option>.
type choice struct {
	Value, Text string
	Selected    bool
}

type row struct {
	ID                         int64
	Date, ShortDate            string
	Description, Memo, Account string
	Amount                     string
	MoneyOut                   bool
	Totals                     string // yes, no, transfer
	Category                   string
}

type listPage struct {
	Periods, Categories, Accounts []choice
	Text                          string
	Older, Newer                  string // addresses, or empty
	Rows                          []row
	Out, In                       string
	NoYen                         int
	OnlyNoYen                     bool
	NoYenLink, AllLink            string
	Empty                         bool // there are no transactions at all
}

// transactions is V6 (design §10.1).
func (s *site) transactions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	number := q.Get("filter")
	f, ok := s.filterOf(number)
	if q.Has("filter") && !ok {
		s.problem(w, http.StatusNotFound)
		return
	}
	periods, err := s.store.Periods()
	if err != nil {
		s.problem(w, http.StatusInternalServerError)
		return
	}
	if len(periods) > 0 {
		f.Period = periods[0]
	}
	if q.Has("period") {
		if f.Period, err = pluginkit.ParsePeriod(q.Get("period")); err != nil {
			s.problem(w, http.StatusBadRequest)
			return
		}
	}
	if f.NoYen = q.Has("yen"); f.NoYen && q.Get("yen") != "none" {
		s.problem(w, http.StatusBadRequest)
		return
	}
	p, err := s.listPage(f, number, periods)
	if err != nil {
		s.problem(w, http.StatusInternalServerError)
		return
	}
	s.render(w, http.StatusOK, "transactions.html", p)
}

// listPage makes the page of a filter. The number is the one of the filter, or empty, and
// periods are all that have rows.
func (s *site) listPage(f store.Filter, number string, periods []pluginkit.Period) (listPage, error) {
	list, err := s.store.List(f)
	if err != nil {
		return listPage{}, err
	}
	p := listPage{Text: f.Text, NoYen: list.NoYen, OnlyNoYen: f.NoYen, Empty: len(periods) == 0,
		NoYenLink: address(f.Period, number, true), AllLink: address(f.Period, number, false)}
	if !p.Empty {
		older, newer := around(periods, f.Period)
		if older != nil {
			p.Older = address(*older, number, f.NoYen)
		}
		if newer != nil {
			p.Newer = address(*newer, number, f.NoYen)
		}
		if !slices.Contains(periods, f.Period) {
			periods = append([]pluginkit.Period{f.Period}, periods...)
		}
	}
	for _, x := range periods {
		p.Periods = append(p.Periods, choice{x.String(), fmt.Sprintf("%d年%d月", x.Year, x.Month), x == f.Period})
	}
	for _, c := range s.categoryChoices() {
		c.Selected = c.Value == f.Category
		p.Categories = append(p.Categories, c)
	}
	names := map[string]string{}
	p.Accounts = []choice{{"", "すべての口座", f.Account == ""}}
	for _, a := range s.store.Accounts() {
		names[a.ID] = a.Name
		p.Accounts = append(p.Accounts, choice{a.ID, a.Name, a.ID == f.Account})
	}
	for _, t := range list.Rows {
		x, err := newRow(t, names[t.Account])
		if err != nil {
			return listPage{}, err
		}
		p.Rows = append(p.Rows, x)
	}
	p.Out, err = amountText(pluginkit.Money{Minor: list.Out, Currency: "JPY"})
	if err == nil {
		p.In, err = amountText(pluginkit.Money{Minor: list.In, Currency: "JPY"})
	}
	return p, err
}

// around returns the nearest periods with rows before and after p, or nil. The newest
// period is the first one in the list.
func around(periods []pluginkit.Period, p pluginkit.Period) (older, newer *pluginkit.Period) {
	for _, x := range periods {
		if p.Before(x) {
			newer = &x
		}
		if x.Before(p) {
			return &x, newer
		}
	}
	return nil, newer
}

func newRow(t store.Transaction, account string) (row, error) {
	x := row{ID: t.ID, Date: t.Date.String(), ShortDate: fmt.Sprintf("%d/%d", t.Date.Month, t.Date.Day),
		Description: t.Description, Memo: t.Memo, Account: account, MoneyOut: t.Amount.Minor < 0, Totals: "yes", Category: t.Category}
	switch {
	case t.IsTransfer:
		x.Totals = "transfer"
	case !t.IncludeInTotals:
		x.Totals = "no"
	}
	if x.Category == "" && !t.IsTransfer {
		x.Category = "未分類"
	}
	var err error
	x.Amount, err = amountText(t.Amount)
	return x, err
}

// amountText writes "-1,234円" or "-12.50 USD".
func amountText(m pluginkit.Money) (string, error) {
	text, err := money.Format(m)
	if yen, ok := strings.CutSuffix(text, " JPY"); ok {
		text = yen + "円"
	}
	return text, err
}

// address is the address of a list. The number stands for the category, the account, and
// the text: browsers keep addresses, so these are never in one (design §10.1).
func address(p pluginkit.Period, number string, noYen bool) string {
	q := url.Values{"period": {p.String()}}
	if number != "" {
		q.Set("filter", number)
	}
	if noYen {
		q.Set("yen", "none")
	}
	return "/transactions?" + q.Encode()
}

// filterOf returns the filter of a number, if kv knows it.
func (s *site) filterOf(number string) (store.Filter, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.filters[number]
	return f, ok
}

func (s *site) remember(f store.Filter) (number string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.filters) >= maxFilters {
		clear(s.filters)
	}
	number = random()
	s.filters[number] = f
	return number
}

// filter takes the form above the list, and goes to the list.
func (s *site) filter(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.problem(w, http.StatusBadRequest)
		return
	}
	f := store.Filter{Category: r.PostForm.Get("category"), Account: r.PostForm.Get("account"),
		Text: strings.TrimSpace(r.PostForm.Get("text"))}
	known := slices.ContainsFunc(s.categoryChoices(), func(c choice) bool { return c.Value == f.Category }) &&
		(f.Account == "" || slices.ContainsFunc(s.store.Accounts(), func(a config.Account) bool { return a.ID == f.Account }))
	q := url.Values{}
	if text := r.PostForm.Get("period"); text != "" {
		period, err := pluginkit.ParsePeriod(text)
		known = known && err == nil
		q.Set("period", period.String())
	}
	if yen := r.PostForm.Get("yen"); yen != "" {
		known = known && yen == "none"
		q.Set("yen", "none")
	}
	if !known {
		s.problem(w, http.StatusBadRequest)
		return
	}
	if f != (store.Filter{}) {
		q.Set("filter", s.remember(f))
	}
	target := "/transactions"
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// categoryChoices is everything that can be chosen as a category. A major category with
// minor ones has a second line for its rows without a minor one.
func (s *site) categoryChoices() []choice {
	out := []choice{{Value: "", Text: "すべてのカテゴリ"}, {Value: "none", Text: "未分類"}}
	tree := s.store.CategoryTree()
	for i, c := range tree {
		major, minor, isMinor := strings.Cut(c, "/")
		if isMinor {
			out = append(out, choice{Value: c, Text: major + " / " + minor})
			continue
		}
		out = append(out, choice{Value: c, Text: c})
		if i+1 < len(tree) && strings.HasPrefix(tree[i+1], c+"/") {
			out = append(out, choice{Value: c + "/", Text: c + " / 中項目なし"})
		}
	}
	return out
}
