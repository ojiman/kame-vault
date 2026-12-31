package web

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	cookieName  = "kv_session"
	sessionDays = 90
	maxForm     = 64 << 10 // bytes
)

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// guard is around everything: it stops other hosts, other sites, and everything after a
// change of kv.json (design §10.2, §10.3).
func (s *site) guard(next http.Handler) http.Handler {
	next = http.NewCrossOriginProtection().Handler(next) // refuses with 403
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
		if !slices.Contains(s.hosts, r.Host) {
			s.problem(w, http.StatusForbidden)
			return
		}
		// Also a log-in, because it stores a session. The style is for the page that says it.
		if !strings.HasPrefix(r.URL.Path, "/static/") && s.settings() != nil {
			s.problem(w, http.StatusServiceUnavailable)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxForm)
		next.ServeHTTP(w, r)
	})
}

// ownerOnly lets only a browser with a session through.
func (s *site) ownerOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch ok, err := s.loggedIn(r); {
		case err != nil:
			s.problem(w, http.StatusInternalServerError)
		case !ok:
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// loggedIn reads the key each time, so a reset works at once.
func (s *site) loggedIn(r *http.Request) (bool, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false, nil
	}
	key, err := readKey(s.store.Dir())
	if err != nil {
		return false, nil // without a key, nobody is the owner
	}
	return s.store.HasSession(hash(c.Value), hash(key), s.now())
}

func (s *site) loginPage(w http.ResponseWriter, _ *http.Request) {
	s.render(w, http.StatusOK, "login.html", nil)
}

func (s *site) login(w http.ResponseWriter, r *http.Request) {
	key, err := readKey(s.store.Dir())
	given := strings.TrimSpace(r.PostFormValue("key")) // never from the address
	// The hashes are compared, so the time says nothing about the key.
	if err != nil || hash(given) != hash(key) {
		s.render(w, http.StatusForbidden, "login.html", "この鍵ではログインできません。")
		return
	}
	session, now := random(), s.now()
	if err := s.store.AddSession(hash(session), hash(key), now, now.AddDate(0, 0, sessionDays)); err != nil {
		s.problem(w, http.StatusInternalServerError)
		return
	}
	setCookie(w, session, sessionDays*24*time.Hour)
	http.Redirect(w, r, "/transactions", http.StatusSeeOther)
}

func (s *site) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := s.store.EndSession(hash(c.Value)); err != nil {
			s.problem(w, http.StatusInternalServerError)
			return
		}
	}
	setCookie(w, "", -time.Second)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// setCookie has no Secure: kv speaks only plain HTTP, on this computer (design §10.3).
func setCookie(w http.ResponseWriter, value string, age time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: "/", MaxAge: int(age / time.Second),
		HttpOnly: true, SameSite: http.SameSiteStrictMode})
}
