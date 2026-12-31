package m5page

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ojiman/kame-vault/internal/cli"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/internal/web"
)

// secret is a row that nobody may see without the key.
var secret = tx{Day: "2026-12-05", Text: "SECRET SHOP", Amount: -4321, Account: "kumo_bank", Memo: "SECRET MEMO"}

// noData checks that an answer has nothing of the user.
func noData(t *testing.T, what string, a answer) {
	t.Helper()
	for _, s := range []string{"SECRET", "4321", "4,321", "Kumo", "kumo", "食費", "2026-12", "data-row", "data-total"} {
		if strings.Contains(a.body, s) || strings.Contains(a.location, s) {
			t.Errorf("%s: the answer has %q: %s %s", what, s, a.location, a.body)
		}
	}
}

// closed checks that a browser gets nothing but the log-in page.
func closed(t *testing.T, b *browser) {
	t.Helper()
	cookies := maps.Clone(b.cookies)
	filter := url.Values{"period": {"2026-12"}, "category": {""}, "account": {"kumo_bank"}, "text": {"SECRET"}}
	targets := []string{"/", "/transactions", "/transactions?period=2026-12", "/transactions?yen=none", "/nothing"}
	if b.filtered != "" {
		targets = append(targets, b.filtered, b.filtered+"&yen=none")
	}
	for _, target := range targets {
		a := b.as(cookies).get(target)
		noData(t, "GET "+target, a)
		if a.code != http.StatusSeeOther || a.location != "/login" {
			t.Errorf("GET %s: status %d, to %q, want the log-in page", target, a.code, a.location)
		}
	}
	a := b.as(cookies).post("/filter", filter)
	noData(t, "POST /filter", a)
	if a.code != http.StatusSeeOther || a.location != "/login" {
		t.Errorf("POST /filter: status %d, to %q, want the log-in page", a.code, a.location)
	}
	a = b.as(cookies).get("/login")
	noData(t, "GET /login", a)
	if a.code != http.StatusOK {
		t.Errorf("GET /login: status %d", a.code)
	}
}

// opened checks that a browser sees the data.
func opened(t *testing.T, b *browser) {
	t.Helper()
	if a := b.get("/transactions"); a.code != http.StatusOK || !strings.Contains(a.body, "SECRET SHOP") {
		t.Errorf("the page does not open: status %d, to %q", a.code, a.location)
	}
}

func TestOnlyWithASession(t *testing.T) {
	t.Run("never logged in", func(t *testing.T) {
		closed(t, newWorld(t, secret).visitor())
		b := newWorld(t, secret).owner()
		closed(t, b.as(map[string]string{})) // but the owner is
		if a := b.get(b.filtered); a.code != http.StatusOK || !strings.Contains(a.body, "SECRET SHOP") {
			t.Errorf("the list with a filter does not open for the owner: status %d", a.code)
		}
	})
	t.Run("made-up cookie", func(t *testing.T) {
		b := newWorld(t, secret).owner()
		opened(t, b)
		for name, value := range b.cookies {
			for _, wrong := range []string{"", "1", value + "0", value[1:], strings.Repeat("A", len(value))} {
				closed(t, b.as(map[string]string{name: wrong}))
			}
		}
		opened(t, b)
	})
	t.Run("the key is no session", func(t *testing.T) {
		b := newWorld(t, secret).owner()
		for name := range b.cookies {
			closed(t, b.as(map[string]string{name: b.key()}))
		}
	})
	t.Run("session of another data folder", func(t *testing.T) {
		closed(t, newWorld(t, secret).visitor().as(newWorld(t).owner().cookies))
	})
	t.Run("after log-out", func(t *testing.T) {
		w := newWorld(t, secret)
		b, other := w.owner(), w.owner()
		cookies := maps.Clone(b.cookies)
		if a := b.post("/logout", url.Values{}); a.code != http.StatusSeeOther || a.location != "/login" || len(b.cookies) > 0 {
			t.Errorf("log-out: status %d, to %q, cookies %v", a.code, a.location, b.cookies)
		}
		closed(t, b)
		closed(t, b.as(cookies)) // a copy of the cookie
		opened(t, other)
	})
	t.Run("after 90 days", func(t *testing.T) {
		b := newWorld(t, secret).owner()
		b.now = b.now.AddDate(0, 0, 89)
		opened(t, b) // using it does not make it longer
		b.now = b.now.Add(25 * time.Hour)
		closed(t, b)
	})
	t.Run("after a new start", func(t *testing.T) {
		w := newWorld(t, secret)
		cookies := w.owner().cookies
		w.store.Close()
		w.open()
		opened(t, w.visitor().as(cookies))
	})
}

// A reset works at once, while the page is open.
func TestResetOfTheKey(t *testing.T) {
	w := newWorld(t, secret)
	b, other, old := w.owner(), w.owner(), w.key()
	w.mustKv("web-key", "reset")
	if w.key() == old {
		t.Fatal("the key is the same")
	}
	closed(t, b)
	closed(t, other)
	if a := b.login(old); a.code != http.StatusForbidden || len(a.cookies) > 0 {
		t.Errorf("the old key: status %d, %d cookies", a.code, len(a.cookies))
	}
	b.login(w.key())
	opened(t, b)
	closed(t, other)
}

func TestLogIn(t *testing.T) {
	w := newWorld(t, secret)
	b := w.visitor()
	key := w.key()

	for _, wrong := range []string{"", " ", "x", key + "x", key[:len(key)-1], key[1:], strings.Repeat("A", len(key)), key + key} {
		a := b.login(wrong)
		noData(t, "wrong key", a)
		if a.code != http.StatusForbidden || len(a.cookies) > 0 {
			t.Errorf("key %q: status %d, %d cookies", wrong, a.code, len(a.cookies))
		}
		if wrong != "" && wrong != " " && wrong != "x" && strings.Contains(a.body, wrong) {
			t.Error("the page repeats what was entered")
		}
	}
	for _, target := range []string{"/login?key=" + key, "/?key=" + key, "/transactions?key=" + key} {
		a := b.get(target)
		noData(t, "key in the address", a)
		if len(a.cookies) > 0 {
			t.Errorf("GET %s: a cookie", strings.ReplaceAll(target, key, "…"))
		}
	}
	if a := b.post("/login?key="+key, url.Values{}); a.code != http.StatusForbidden || len(a.cookies) > 0 {
		t.Errorf("POST with the key in the address: status %d, %d cookies", a.code, len(a.cookies))
	}
	closed(t, b)

	a := b.login(" " + key + "\n") // as it comes from a terminal
	if a.code != http.StatusSeeOther || len(a.cookies) != 1 {
		t.Fatalf("the right key: status %d, %d cookies", a.code, len(a.cookies))
	}
	c := a.cookies[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("cookie: HttpOnly %t, SameSite %v, Path %q, Domain %q", c.HttpOnly, c.SameSite, c.Path, c.Domain)
	}
	if days := time.Duration(c.MaxAge) * time.Second / (24 * time.Hour); days != 90 {
		t.Errorf("the cookie stays for %d days", days)
	}
	if len(c.Value) < 43 || strings.Contains(c.Value, key) {
		t.Errorf("the cookie has %d characters, or the key", len(c.Value))
	}
	opened(t, b)
	second := w.owner()
	if second.cookies[c.Name] == c.Value {
		t.Error("two sessions have the same cookie")
	}

	// Who reads the database cannot log in.
	w.database(func(db *sql.DB) error { _, err := db.Exec("PRAGMA wal_checkpoint"); return err })
	files, err := filepath.Glob(filepath.Join(w.dir, store.FileName+"*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no database: %v", err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range append(forms(key), forms(c.Value)...) {
			if bytes.Contains(data, private) {
				t.Errorf("%s has the key or a session", filepath.Base(f))
			}
		}
	}
}

// forms returns a secret as text, and as the bytes that the text can stand for.
func forms(s string) [][]byte {
	out := [][]byte{[]byte(s)}
	for _, decode := range []func(string) ([]byte, error){hex.DecodeString, base64.RawURLEncoding.DecodeString,
		base64.URLEncoding.DecodeString, base64.RawStdEncoding.DecodeString, base64.StdEncoding.DecodeString} {
		if b, err := decode(s); err == nil {
			out = append(out, b)
		}
	}
	return out
}

func TestKeyFile(t *testing.T) {
	w := newWorld(t, secret)
	if _, err := os.Stat(filepath.Join(w.dir, web.KeyFile)); err == nil {
		t.Fatal("there is a key before the first start")
	}
	w.visitor()
	key := w.key()
	if len(key) < 43 || strings.ContainsAny(key, " \n") { // 256 bits as base64
		t.Errorf("the key has %d characters", len(key))
	}
	private := func() {
		t.Helper()
		if info, err := os.Stat(filepath.Join(w.dir, web.KeyFile)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("the key file: %v, %v", info.Mode(), err)
		}
	}
	private()
	w.visitor()
	if w.key() != key {
		t.Error("the next start made another key")
	}
	other := newWorld(t)
	other.visitor()
	if other.key() == key {
		t.Error("two data folders have the same key")
	}

	if output := w.mustKv("web-key", "show"); !slices.Contains(strings.Fields(output), key) {
		t.Errorf("web-key show: %q", output)
	}
	w.mustKv("web-key", "reset")
	private()
	for _, command := range []string{"show", "reset"} {
		now := w.key()
		code, output := w.kv(false, "web-key", command)
		if code == 0 || strings.Contains(output, now) || w.key() != now {
			t.Errorf("web-key %s without a terminal: %d, %q", command, code, output)
		}
	}
}

// An empty or damaged key file must not be a key that everybody can guess.
func TestDamagedKeyFile(t *testing.T) {
	for name, text := range map[string]string{"empty": "", "only a line end": "\n", "short": "abc\n"} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, secret)
			b := w.owner()
			w.write(web.KeyFile, text)
			closed(t, b)
			if a := b.login(strings.TrimSpace(text)); a.code == http.StatusSeeOther || len(a.cookies) > 0 {
				t.Errorf("log-in: status %d, %d cookies", a.code, len(a.cookies))
			}
			if _, err := web.New(w.store, web.Options{Addr: address, Now: time.Now, Settings: w.config.CheckCurrent}); err == nil {
				t.Error("the page starts with it")
			}
		})
	}
	t.Run("deleted", func(t *testing.T) {
		w := newWorld(t, secret)
		b := w.owner()
		if err := os.Remove(filepath.Join(w.dir, web.KeyFile)); err != nil {
			t.Fatal(err)
		}
		closed(t, b)
		if a := b.login(""); a.code == http.StatusSeeOther || len(a.cookies) > 0 {
			t.Errorf("log-in: status %d, %d cookies", a.code, len(a.cookies))
		}
	})
}

// A page of another site, or of another program on this computer, cannot send forms.
func TestOtherSites(t *testing.T) {
	w := newWorld(t, secret)
	b := w.owner()
	filter := url.Values{"period": {"2026-12"}, "category": {""}, "account": {""}, "text": {"SECRET"}}
	for _, header := range []string{"Sec-Fetch-Site: cross-site", "Sec-Fetch-Site: same-site", "Origin: http://evil.example",
		"Origin: http://127.0.0.1:9999", "Origin: null"} {
		for target, form := range map[string]url.Values{"/filter": filter, "/logout": {}, "/login": {"key": {w.key()}}} {
			a := b.post(target, form, header)
			noData(t, target, a)
			if a.code != http.StatusForbidden || len(a.cookies) > 0 {
				t.Errorf("POST %s with %s: status %d, %d cookies", target, header, a.code, len(a.cookies))
			}
		}
		opened(t, b)
	}
	for _, header := range []string{"Sec-Fetch-Site: same-origin", "Origin: http://" + address} {
		if a := b.post("/filter", filter, header); a.code != http.StatusSeeOther || a.location == "/login" {
			t.Errorf("POST /filter with %s: status %d, to %q", header, a.code, a.location)
		}
	}
	// What a form does, a link cannot do.
	for _, target := range []string{"/filter", "/logout"} {
		if a := b.get(target); a.code != http.StatusMethodNotAllowed && a.code != http.StatusNotFound {
			t.Errorf("GET %s: status %d", target, a.code)
		}
	}
	opened(t, b)
}

// The name of the host stops a site whose name leads to this computer.
func TestHost(t *testing.T) {
	w := newWorld(t, secret)
	b := w.owner()
	for _, host := range []string{"evil.example", "evil.example:8080", "127.0.0.1", "127.0.0.1:9999", "127.0.0.1.evil.example:8080",
		"localhost.evil.example:8080", "192.0.2.1:8080", "0.0.0.0:8080", ""} {
		for _, cookies := range []map[string]string{b.cookies, {}} {
			other := b.as(cookies)
			other.host = host
			for _, a := range []answer{other.get("/transactions"), other.get(b.filtered), other.get("/login"), other.login(w.key())} {
				noData(t, "host "+host, a)
				if a.code < 400 || a.code > 499 || len(a.cookies) > 0 {
					t.Errorf("host %q: status %d, %d cookies", host, a.code, len(a.cookies))
				}
			}
		}
	}
	b.host = "localhost:8080"
	opened(t, b)
}

func TestHeaders(t *testing.T) {
	w := newWorld(t, secret)
	b, visitor, stranger := w.owner(), w.visitor(), w.visitor()
	stranger.host = "evil.example"
	_, filtered := b.choose("text", "SECRET")
	answers := map[string]answer{
		"the page":          b.get("/transactions"),
		"/":                 b.get("/"),
		"a wrong value":     b.get("/transactions?period=x"),
		"no such page":      b.get("/nothing"),
		"no session":        visitor.get("/transactions"),
		"log-in page":       visitor.get("/login"),
		"wrong key":         visitor.login("x"),
		"another host":      stranger.get("/login"),
		"another site":      b.post("/filter", url.Values{}, "Origin: null"),
		"a wrong filter":    b.post("/filter", url.Values{"category": {"x"}}),
		"a filter":          b.post("/filter", url.Values{"text": {"SECRET"}}),
		"an unknown filter": b.get("/transactions?filter=0"),
	}
	w.write("kv.json", w.read("kv.json")+"\n")
	answers["a changed kv.json"] = b.get("/transactions")
	for name, a := range answers {
		if got := a.header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control %q", name, got)
		}
		var policy []string
		for d := range strings.SplitSeq(a.header.Get("Content-Security-Policy"), ";") {
			policy = append(policy, strings.TrimSpace(d))
		}
		slices.Sort(policy)
		if want := []string{"base-uri 'none'", "default-src 'self'", "form-action 'self'", "frame-ancestors 'none'"}; !slices.Equal(policy, want) {
			t.Errorf("%s: policy %q", name, policy)
		}
	}
	// Style and script are files of kv itself. They are there before the log-in.
	login := read(t, answers["log-in page"].body)
	for _, p := range []*page{filtered, login} {
		files := 0
		for _, n := range p.root.named("link", "script", "img", "iframe", "style") {
			address := or(n.attr["src"], n.attr["href"])
			if !strings.HasPrefix(address, "/") || strings.HasPrefix(address, "//") {
				t.Errorf("the page loads %q with <%s>, or has it inside", address, n.name)
				continue
			}
			files++
			a := visitor.get(address)
			noData(t, address, a)
			if a.code != http.StatusOK || a.body == "" {
				t.Errorf("%s: status %d", address, a.code)
			}
			if kind := a.header.Get("Content-Type"); n.name == "link" && !strings.HasPrefix(kind, "text/css") ||
				n.name == "script" && !strings.HasPrefix(kind, "text/javascript") {
				t.Errorf("%s: type %q", address, kind)
			}
		}
		if files == 0 {
			t.Error("the page has no style sheet")
		}
	}
}

// --- kv serve -----------------------------------------------------------------

func TestServe(t *testing.T) {
	w := newWorld(t, secret)
	s := w.serve("--addr", "127.0.0.1:0")
	if !strings.HasPrefix(s.url, "http://127.0.0.1:") {
		_, stdout, stderr := s.stop()
		t.Fatalf("kv serve does not say its address: %q %q", stdout, stderr)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	s.client.Jar = jar
	key := w.key()
	page := func(res *http.Response, err error) (string, string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.Request.URL.Path, string(body)
	}
	if at, body := page(s.client.Get(s.url)); at != "/login" || strings.Contains(body, "SECRET") {
		t.Errorf("before the log-in: %s", at)
	}
	if at, body := page(s.client.PostForm(s.url+"/login", url.Values{"key": {key}})); at != "/transactions" || !strings.Contains(body, "SECRET SHOP") {
		t.Errorf("after the log-in: %s", at)
	}
	if at, body := page(s.client.PostForm(s.url+"/filter", url.Values{"text": {"SECRET"}})); at != "/transactions" || !strings.Contains(body, "SECRET SHOP") {
		t.Errorf("a filter: %s", at)
	}
	page(s.client.Get(s.url + "/transactions?period=SECRET"))
	page(s.client.Get(s.url + "/SECRET"))
	page(s.client.PostForm(s.url+"/login", url.Values{"key": {"SECRET"}}))
	w.mustKv("web-key", "reset") // another kv, while this one runs
	if at, body := page(s.client.Get(s.url + "/transactions")); at != "/login" || strings.Contains(body, "SECRET") {
		t.Errorf("after a reset of the key: %s", at)
	}

	// It says its address, and nothing else.
	code, stdout, stderr := s.stop()
	if code != 0 || strings.Count(stdout, "\n") != 1 || stderr != "" {
		t.Errorf("status %d, output %q, errors %q", code, stdout, stderr)
	}
	for _, private := range []string{key, w.key(), "SECRET", w.dir} {
		if strings.Contains(stdout, private) {
			t.Error("kv serve prints the key, data, or a folder")
		}
	}
	if _, err := s.client.Get(s.url); err == nil {
		t.Error("kv serve still answers")
	}
}

// networkAddresses returns the addresses by which other computers reach this one.
func networkAddresses() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ip, ok := a.(*net.IPNet); ok && !ip.IP.IsLoopback() && !ip.IP.IsLinkLocalUnicast() {
			out = append(out, ip.IP.String())
		}
	}
	return out
}

// onlyAt checks that a kv serve listens on these addresses and on no other one: not on the
// network, and not on other addresses inside this computer, which every computer with Linux
// has. So this finds a server that listens everywhere, also on a computer without a network.
func onlyAt(t *testing.T, s running, own ...string) {
	t.Helper()
	client := &http.Client{Timeout: time.Second}
	for _, ip := range append([]string{"127.0.0.1", "127.0.0.2", "::1"}, networkAddresses()...) {
		if slices.Contains(own, ip) {
			continue
		}
		res, err := client.Get("http://" + net.JoinHostPort(ip, s.url[strings.LastIndex(s.url, ":")+1:]) + "/login")
		if err != nil {
			continue
		}
		res.Body.Close()
		if res.Header.Get("Content-Security-Policy") != "" { // it is kv (see TestHeaders), not another program
			t.Errorf("kv serve at %s answers on another address too", own[0])
		}
	}
}

// Plain HTTP is only for this computer.
func TestServeOnlyOnThisComputer(t *testing.T) {
	w := newWorld(t, secret)
	good := map[string][]string{"127.0.0.1:0": {"127.0.0.1"}, "localhost:0": {"127.0.0.1", "::1"}} // where it may listen
	if l, err := net.Listen("tcp", "[::1]:0"); err == nil {
		l.Close()
		good["[::1]:0"] = []string{"::1"}
	}
	for addr, own := range good {
		s := w.serve("--addr", addr)
		if s.url == "" {
			_, _, stderr := s.stop()
			t.Errorf("%s: kv serve does not start: %s", addr, stderr)
			continue
		}
		res, err := s.client.Get(s.url + "/login")
		if err != nil {
			t.Errorf("%s: %v", addr, err)
			continue
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", addr, res.StatusCode)
		}
		onlyAt(t, s, own...)
		s.stop()
	}

	public := []string{"0.0.0.0:0", ":0", "[::]:0", "192.0.2.1:0", "example.com:0", "127.0.0.1", "0", ""}
	bad := map[string]string{} // address → its name in the output
	for _, addr := range public {
		bad[addr] = addr
	}
	for _, ip := range networkAddresses() {
		bad[net.JoinHostPort(ip, "0")] = "a network address of this computer"
	}
	for addr, name := range bad {
		s := w.serve("--addr", addr)
		if code, stdout, stderr := s.stop(); s.url != "" || code == 0 || stdout != "" || !strings.Contains(stderr, "127.0.0.1") {
			t.Errorf("%q: status %d, output %q, errors %q; want a refusal that names 127.0.0.1", name, code, stdout, stderr)
		}
	}
	for _, args := range [][]string{{"serve", "more"}, {"serve", "--port", "8080"}, {"web-key"}, {"web-key", "new"}, {"web-key", "show", "more"}} {
		if code, output := w.kv(true, args...); code != 2 {
			t.Errorf("kv %s: status %d, %q", strings.Join(args, " "), code, output)
		}
	}
	// A program that is given no context runs until it is stopped. An error ends it.
	var out bytes.Buffer
	if code := cli.Run([]string{"serve", "--addr", ":0"}, cli.Env{DataDir: w.dir, Stdout: &out, Stderr: &out, Context: context.Background()}); code != 1 {
		t.Errorf("status %d", code)
	}
}
