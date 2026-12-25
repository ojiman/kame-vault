package pluginsafety

// allowedImports is everything a plugin may import (design §5.3): the plugin
// contract, and standard packages that only work on text and numbers. Nothing
// here can open a file, use the network, or start a program.
var allowedImports = map[string]bool{
	"github.com/ojiman/kame-vault/pluginkit": true,

	"bytes": true, "encoding/csv": true, "errors": true, "fmt": true,
	"io": true, "maps": true, "math": true, "regexp": true, "slices": true,
	"sort": true, "strconv": true, "strings": true, "time": true,
	"unicode": true, "unicode/utf16": true, "unicode/utf8": true,
}
