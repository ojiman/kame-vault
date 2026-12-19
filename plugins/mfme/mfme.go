// Package mfme reads Money Forward ME exports (design §5.5).
package mfme

import (
	"errors"
	"io"

	"github.com/ojiman/kame-vault/pluginkit"
)

type plugin struct{}

// New returns the plugin.
func New() pluginkit.Plugin { return plugin{} }

func (plugin) Info() pluginkit.Info { return pluginkit.Info{} }

func (plugin) Detect(fileName string, head []byte) bool { return false }

func (plugin) Parse(r io.Reader, fileName string) (*pluginkit.Result, error) {
	return nil, errors.New("not implemented")
}
