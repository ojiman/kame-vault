//go:build ignore

// A made-up plugin that breaks the rules on purpose: it imports net/http and
// has no testdata folder. The safety check must catch both.
package bad

import (
	"io"
	"net/http"

	"github.com/ojiman/kame-vault/pluginkit"
)

type plugin struct{}

func (plugin) Info() pluginkit.Info { return pluginkit.Info{ID: "bad", Name: "Bad"} }

func (plugin) Detect(string, []byte) bool { return false }

func (plugin) Parse(io.Reader, string) (*pluginkit.Result, error) {
	_, _ = http.Get("https://example.invalid/")
	return &pluginkit.Result{}, nil
}
