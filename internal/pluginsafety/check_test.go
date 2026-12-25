package pluginsafety

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const safe = `package p

import "github.com/ojiman/kame-vault/pluginkit"

type plugin struct{}

func (plugin) Info() pluginkit.Info { return pluginkit.Info{ID: "p"} }
`

// Each case is a safe plugin plus one change; the check must report that change.
func TestCheck(t *testing.T) {
	cases := []struct {
		name, file, content string
		want                string // part of the reason; "" means no violation
	}{
		{"safe", "p/p.go", safe, ""},
		{"readme is fine", "p/README.md", "hello", ""},
		{"test files may use os", "p/p_test.go", "package p\n\nimport _ \"os\"\n", ""},
		{"forbidden import", "p/x.go", "package p\n\nimport _ \"os\"\n", `"os"`},
		{"forbidden import behind a build tag", "p/x.go", "//go:build linux\n\npackage p\n\nimport _ \"os/exec\"\n", `"os/exec"`},
		{"forbidden import in a subfolder", "p/sub/x.go", "package sub\n\nimport _ \"net\"\n", `"net"`},
		{"unsafe", "p/x.go", "package p\n\nimport _ \"unsafe\"\n", `"unsafe"`},
		{"cgo", "p/x.go", "package p\n\nimport \"C\"\n", `"C"`},
		{"linkname", "p/x.go", "package p\n\n//go:linkname now time.now\nfunc now()\n", "//go:linkname"},
		{"embed", "p/x.go", "package p\n\n//go:embed secret\nvar s string\n", "//go:embed"},
		{"prints", "p/x.go", "package p\n\nimport \"fmt\"\n\nfunc f() { fmt.Println(1) }\n", "fmt.Println"},
		{"prints through an alias", "p/x.go", "package p\n\nimport out \"fmt\"\n\nvar f = out.Printf\n", "fmt.Printf"},
		{"prints through a dot import", "p/x.go", "package p\n\nimport . \"fmt\"\n\nfunc f() { Println(1) }\n", "dot import"},
		{"prints with the builtin", "p/x.go", "package p\n\nfunc f() { (println)(1) }\n", "println"},
		{"reads stdin", "p/x.go", "package p\n\nimport \"fmt\"\n\nfunc f() { fmt.Scanln() }\n", "fmt.Scanln"},
		{"time", "p/x.go", "package p\n\nimport \"time\"\n\nvar t, _ = time.Parse(time.RFC3339, \"2099-01-20T00:00:00+09:00\")\n", `imports "time"`},
		{"formatting is fine", "p/x.go", "package p\n\nimport \"fmt\"\n\nvar s = fmt.Sprintf(\"%d\", 1)\n", ""},
		{"assembly", "p/x.s", "TEXT ·f(SB),0,$0\n", "only .go and .md"},
		{"code beside the registry", "extra.go", "package plugins\n\nimport _ \"net/http\"\n", "only registry.go"},
		{"no plugin ID", "p/p.go", "package p\n", "no ID"},
		{"broken Go", "p/x.go", "package p\n\nfunc {\n", "does not parse"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			vs := check(t, map[string]string{c.file: c.content}, []string{"p"})
			if c.want == "" {
				if len(vs) != 0 {
					t.Errorf("got %+v, want none", vs)
				}
				return
			}
			if len(vs) != 1 || !strings.Contains(vs[0].Reason, c.want) {
				t.Errorf("got %+v, want one violation with %q", vs, c.want)
			}
		})
	}
}

func TestCheckNeedsGolden(t *testing.T) {
	vs := check(t, map[string]string{"p/testdata/a.golden": ""}, []string{"p"})
	if len(vs) != 1 || !strings.Contains(vs[0].Reason, "testdata") {
		t.Errorf("got %+v, want one testdata violation", vs)
	}
}

// check runs Check on a safe plugin "p" with files changed; "" removes a file.
func check(t *testing.T, files map[string]string, registered []string) []Violation {
	t.Helper()
	all := map[string]string{
		"registry.go": "package plugins\n", "p/p.go": safe,
		"p/testdata/a.csv": "a\n", "p/testdata/a.golden": "{}\n",
	}
	for k, v := range files {
		all[k] = v
	}
	dir := t.TempDir()
	for name, content := range all {
		if content == "" {
			continue
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	vs, err := Check(dir, registered)
	if err != nil {
		t.Fatal(err)
	}
	return vs
}
