// Package web is the page that kv serve shows (design §10). It needs the owner's key.
package web

import (
	"bytes"
	"embed"
	"html/template"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/ojiman/kame-vault/internal/store"
)

// Options is what the page needs from outside.
type Options struct {
	Addr     string           // where kv listens, for example 127.0.0.1:8080
	Now      func() time.Time // for the end of a session
	Settings func() error     // fails if kv.json is not the one that kv started with
}

//go:embed templates static
var files embed.FS

var templates = template.Must(template.ParseFS(files, "templates/*.html"))

type site struct {
	store    *store.Store
	hosts    []string // what a browser may call this computer
	now      func() time.Time
	settings func() error

	mu      sync.Mutex
	filters map[string]store.Filter // by the number in the address
	last    *change                 // of a category; only this one can be taken back
}

// New returns the whole site. It makes the owner's key if there is none.
func New(s *store.Store, o Options) (http.Handler, error) {
	x, err := newSite(s, o)
	if err != nil {
		return nil, err
	}
	return x.handler(), nil
}

func newSite(s *store.Store, o Options) (*site, error) {
	if _, err := Key(s.Dir()); err != nil {
		return nil, err
	}
	_, port, err := net.SplitHostPort(o.Addr)
	if err != nil {
		return nil, err
	}
	return &site{store: s, hosts: []string{o.Addr, "localhost:" + port}, now: o.Now, settings: o.Settings,
		filters: map[string]store.Filter{}}, nil
}

// handler has two parts, so that a new page needs a session if nobody thinks of it.
func (s *site) handler() http.Handler {
	owner := http.NewServeMux()
	owner.Handle("GET /{$}", http.RedirectHandler("/transactions", http.StatusSeeOther))
	owner.HandleFunc("GET /transactions", s.transactions)
	owner.HandleFunc("POST /filter", s.filter)
	owner.HandleFunc("POST /transactions/{id}/checked", s.change(s.changeChecked))
	owner.HandleFunc("POST /transactions/{id}/totals", s.change(s.changeTotals))
	owner.HandleFunc("POST /transactions/{id}/category", s.change(s.changeCategory))
	owner.HandleFunc("POST /undo", s.undo)
	owner.HandleFunc("POST /logout", s.logout)
	owner.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { s.problem(w, http.StatusNotFound) })

	all := http.NewServeMux()
	all.HandleFunc("GET /login", s.loginPage)
	all.HandleFunc("POST /login", s.login)
	all.HandleFunc("GET /static/{name}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, files, "static/"+r.PathValue("name"))
	})
	all.Handle("/", s.ownerOnly(owner))
	return s.guard(all)
}

// render writes a page only when all of it is there.
func (s *site) render(w http.ResponseWriter, code int, name string, data any) {
	var page bytes.Buffer
	if err := templates.ExecuteTemplate(&page, name, data); err != nil {
		http.Error(w, "kv cannot show this page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	page.WriteTo(w)
}

// problem says what is wrong, without repeating anything from the request.
func (s *site) problem(w http.ResponseWriter, code int) {
	s.render(w, code, "problem.html", map[int]string{
		http.StatusBadRequest:          "この条件では表示できません。",
		http.StatusForbidden:           "この要求は受け付けられません。",
		http.StatusNotFound:            "見つかりません。kv を起動し直した後は、絞り込みの条件をもう一度選んでください。",
		http.StatusConflict:            "この変更は取り消せません。その後に別の変更や取り込みがありました。",
		http.StatusServiceUnavailable:  "kv.json が変更されました。kv serve を起動し直してください。",
		http.StatusInternalServerError: "表示できませんでした。データを読み書きできないか、合計が大きすぎます。",
	}[code])
}
