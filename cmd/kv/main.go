// Command kv is the kame-vault program. Everything it does is in internal/cli.
package main

import (
	"os"

	"github.com/mattn/go-isatty"

	"github.com/ojiman/kame-vault/internal/cli"
	"github.com/ojiman/kame-vault/plugins"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.Env{
		DataDir: os.Getenv("KV_DATA_DIR"),
		// Both ways: a script can read the output or give the input.
		Terminal: isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd()),
		Plugins:  plugins.All(),
		Stdin:    os.Stdin,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
	}))
}
