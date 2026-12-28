// Package smbccard reads the card statements of Sumitomo Mitsui Card. The format is
// described in docs/plugins/smbc_card.md.
package smbccard

import (
	"errors"
	"io"

	"github.com/ojiman/kame-vault/pluginkit"
)

type plugin struct{}

// New returns the plugin.
func New() pluginkit.Plugin { return plugin{} }

func (plugin) Info() pluginkit.Info {
	return pluginkit.Info{
		ID:          "smbc_card",
		Name:        "三井住友カード",
		Kind:        pluginkit.KindCard,
		Description: "Card charges of one payment month, before and after they are final",
	}
}

func (plugin) Detect(fileName string, head []byte) bool { return false }

func (plugin) Parse(r io.Reader, fileName string) (*pluginkit.Result, error) {
	return nil, errors.New("not implemented")
}
