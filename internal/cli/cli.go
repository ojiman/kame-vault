// Package cli is the kv command line (design §11).
package cli

import (
	"io"

	"github.com/ojiman/kame-vault/pluginkit"
)

// Env is everything the commands use from outside.
type Env struct {
	DataDir        string
	Terminal       bool // a person is at an interactive terminal
	Plugins        []pluginkit.Plugin
	Stdout, Stderr io.Writer
}

// Run runs one command and returns the exit code: 0 only if all of it worked.
func Run(args []string, env Env) int { return 1 }
