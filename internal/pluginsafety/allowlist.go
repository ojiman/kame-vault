package pluginsafety

// allowedImports is everything a plugin may import (design §5.3): the plugin
// contract, and standard packages for text and numbers. "time" is left out: it
// reads the computer's time zone, even in time.Parse, so the same file could
// give different dates. Plugins use pluginkit.ParseDate.
var allowedImports = map[string]bool{
	"github.com/ojiman/kame-vault/pluginkit": true,

	"bytes": true, "encoding/csv": true, "errors": true, "fmt": true,
	"io": true, "maps": true, "math": true, "regexp": true, "slices": true,
	"sort": true, "strconv": true, "strings": true,
	"unicode": true, "unicode/utf16": true, "unicode/utf8": true,
}

// forbiddenNames are the parts of allowed packages that read or write
// something other than the file the plugin was given.
var forbiddenNames = map[string][]string{
	"fmt": {"Print", "Printf", "Println", "Scan", "Scanf", "Scanln"},
}
