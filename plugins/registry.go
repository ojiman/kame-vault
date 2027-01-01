// Package plugins lists the plugins built into kame-vault.
package plugins

import (
	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins/mfme"
	"github.com/ojiman/kame-vault/plugins/smbccard"
	"github.com/ojiman/kame-vault/plugins/sonybank"
)

// All returns every built-in plugin. A new plugin is added here by PR.
func All() []pluginkit.Plugin {
	return []pluginkit.Plugin{mfme.New(), smbccard.New(), sonybank.New()}
}
