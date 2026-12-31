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

// noCategory is how the page calls a row without a category. If the user has a category of
// this name, that one is meant.
const noCategory = "未分類"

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
	Reasons                    []reason
	Checked, NotInFinal        bool
}

type reason struct{ Name, Text string }

type listPage struct {
	Periods, Categories, Accounts []choice
	Text                          string
	Older, Newer                  string // addresses, or empty
	Rows                          []row
	Out, In                       string
	NoYen, ToCheck, NotInFinal    int
	NoYenLink, AllLink            string
	CheckLink, NotInFinalLink     string
	PeriodLink                    string // from a list of all periods back to one
	Empty                         bool   // there are no transactions at all
	Place                         place
	Tree                          []choice // what a row can get
	Change                        *change  // the last one, if the page comes from it
}

// place is a list that the page shows: what is in its address. A form of a change has the
// same, so that kv can go back to the list.
type place struct {
	Show, Period, Yen, Number string
	filter                    store.Filter
}

var shows = map[string]store.Show{"": store.All, "check": store.ToCheck, "not-in-final": store.NotInFinal}

// placeOf reads an address or a form. The status is 200 if it is a list of kv.
func (s *site) placeOf(q url.Values) (p place, status int) {
	p = place{Show: q.Get("show"), Period: q.Get("period"), Yen: q.Get("yen"), Number: q.Get("filter")}
	var ok bool
	if p.filter, ok = s.filterOf(p.Number); q.Has("filter") && !ok {
		return p, http.StatusNotFound
	}
	if p.filter.Show, ok = shows[p.Show]; !ok || q.Has("show") && p.Show == "" {
		return p, http.StatusBadRequest
	}
	if p.filter.NoYen = q.Has("yen"); p.filter.NoYen && p.Yen != "none" {
		return p, http.StatusBadRequest
	}
	if q.Has("period") {
		var err error
		if p.filter.Period, err = pluginkit.ParsePeriod(p.Period); err != nil {
			return p, http.StatusBadRequest
		}
	}
	return p, http.StatusOK
}

// address is the address of the list. The number stands for the category, the account, and
// the text: browsers keep addresses, so these are never in one (design §10.1).
func (p place) address() string {
	q := url.Values{}
	for name, value := range map[string]string{"show": p.Show, "period": p.Period, "yen": p.Yen, "filter": p.Number} {
		if value != "" {
			q.Set(name, value)
		}
	}
	if len(q) == 0 {
		return "/transactions"
	}
	return "/transactions?" + q.Encode()
}

func (p place) at(period pluginkit.Period) place { p.Period = period.String(); return p }
func (p place) yen(yen string) place             { p.Yen = yen; return p }
func (p place) show(show string) place           { p.Show, p.Yen = show, ""; return p }

// transactions is V6 (design §10.1).
func (s *site) transactions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	at, status := s.placeOf(q)
	if status != http.StatusOK {
		s.problem(w, status)
		return
	}
	periods, err := s.store.Periods()
	if err != nil {
		s.problem(w, http.StatusInternalServerError)
		return
	}
	if !q.Has("period") && len(periods) > 0 {
		at.filter.Period = periods[0]
		at.Period = periods[0].String()
	}
	p, err := s.listPage(at, periods)
	if err != nil {
		s.problem(w, http.StatusInternalServerError)
		return
	}
	p.Change = s.lastChange(q.Get("changed"))
	s.render(w, http.StatusOK, "transactions.html", p)
}

// listPage makes the page of a list. The periods are all that have rows.
func (s *site) listPage(at place, periods []pluginkit.Period) (listPage, error) {
	f := at.filter
	list, err := s.store.List(f)
	if err != nil {
		return listPage{}, err
	}
	p := listPage{Text: f.Text, NoYen: list.NoYen, ToCheck: list.ToCheck, NotInFinal: list.NotInFinal, Empty: len(periods) == 0, Place: at,
		NoYenLink: at.yen("none").address(), AllLink: at.yen("").address(),
		CheckLink: at.show("check").address(), NotInFinalLink: at.show("not-in-final").address(), PeriodLink: at.show("").address()}
	if !p.Empty {
		older, newer := around(periods, f.Period)
		if older != nil {
			p.Older = at.at(*older).address()
		}
		if newer != nil {
			p.Newer = at.at(*newer).address()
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
	p.Tree = []choice{{Value: noCategory, Text: noCategory}}
	for _, c := range s.store.CategoryTree() {
		p.Tree = append(p.Tree, choice{Value: c, Text: strings.Replace(c, "/", " / ", 1)})
	}
	names := map[string]string{}
	p.Accounts = []choice{{"", "すべての口座", f.Account == ""}}
	for _, a := range s.store.Accounts() {
		names[a.ID] = a.Name
		p.Accounts = append(p.Accounts, choice{a.ID, a.Name, a.ID == f.Account})
	}
	for _, t := range list.Rows {
		x, err := s.newRow(t, names[t.Account])
		if err != nil {
			return listPage{}, err
		}
		if f.Show != store.All {
			x.ShortDate = fmt.Sprintf("%d/%s", t.Date.Year, x.ShortDate)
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

func (s *site) newRow(t store.ListRow, account string) (row, error) {
	x := row{ID: t.ID, Date: t.Date.String(), ShortDate: fmt.Sprintf("%d/%d", t.Date.Month, t.Date.Day),
		Description: t.Description, Memo: t.Memo, Account: account, MoneyOut: t.Amount.Minor < 0, Totals: "yes", Category: t.Category,
		Checked: t.Checked, NotInFinal: t.NotInFinal}
	switch {
	case t.IsTransfer:
		x.Totals = "transfer"
	case !t.IncludeInTotals:
		x.Totals = "no"
	}
	if x.Category == "" && !t.IsTransfer {
		x.Category = noCategory
	}
	if t.Reasons.Large && t.AmountJPY == nil {
		x.Reasons = append(x.Reasons, reason{"large", "円の金額が不明"})
	} else if t.Reasons.Large {
		limit, err := amountText(pluginkit.Money{Minor: s.store.LargeAmount(), Currency: "JPY"})
		if err != nil {
			return x, err
		}
		x.Reasons = append(x.Reasons, reason{"large", limit + "以上"})
	}
	if t.Reasons.NewMerchant {
		x.Reasons = append(x.Reasons, reason{"new", "初めての店"})
	}
	if t.Reasons.Repeated > 1 {
		x.Reasons = append(x.Reasons, reason{"repeated", fmt.Sprintf("同じ内容が%d件", t.Reasons.Repeated)})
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
	for _, name := range []string{"period", "show", "yen"} {
		if r.PostForm.Get(name) == "" {
			r.PostForm.Del(name)
		}
	}
	r.PostForm.Del("filter")
	at, status := s.placeOf(r.PostForm)
	f := store.Filter{Category: r.PostForm.Get("category"), Account: r.PostForm.Get("account"),
		Text: strings.TrimSpace(r.PostForm.Get("text"))}
	known := slices.ContainsFunc(s.categoryChoices(), func(c choice) bool { return c.Value == f.Category }) &&
		(f.Account == "" || slices.ContainsFunc(s.store.Accounts(), func(a config.Account) bool { return a.ID == f.Account }))
	if status != http.StatusOK || !known {
		s.problem(w, http.StatusBadRequest)
		return
	}
	if f != (store.Filter{}) {
		at.Number = s.remember(f)
	}
	http.Redirect(w, r, at.address(), http.StatusSeeOther)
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
