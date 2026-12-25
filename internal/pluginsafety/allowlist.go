package pluginsafety

// allowedImports is everything a plugin may import (design §5.3): the plugin
// contract, and standard packages for text and numbers.
var allowedImports = map[string]bool{
	"github.com/ojiman/kame-vault/pluginkit": true,

	"bytes": true, "encoding/csv": true, "errors": true, "fmt": true,
	"io": true, "maps": true, "math": true, "regexp": true, "slices": true,
	"sort": true, "strconv": true, "strings": true, "time": true,
	"unicode": true, "unicode/utf16": true, "unicode/utf8": true,
}

// forbiddenNames are the parts of allowed packages that read or write
// something other than the file the plugin was given: standard input and
// output, and the system's time zone data.
var forbiddenNames = map[string][]string{
	"fmt":  {"Print", "Printf", "Println", "Scan", "Scanf", "Scanln"},
	"time": {"LoadLocation", "Local"},
}
