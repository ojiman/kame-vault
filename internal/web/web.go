// Package web is the page that kv serve shows (design §10). It needs the owner's key.
package web

import (
	"errors"
	"net/http"
	"time"

	"github.com/ojiman/kame-vault/internal/store"
)

// KeyFile is the name of the file with the owner's key in the data folder.
const KeyFile = "web-key"

// Options is what the page needs from outside.
type Options struct {
	Addr     string           // the address that the browser uses, for example 127.0.0.1:8080
	Now      func() time.Time // for the end of a session
	Settings func() error     // fails if kv.json is not the one that kv started with
}

// New returns the whole site. It makes the owner's key if there is none.
func New(s *store.Store, o Options) (http.Handler, error) {
	return nil, errors.New("not implemented yet")
}
