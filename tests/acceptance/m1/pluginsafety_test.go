package m1

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/pluginsafety"
	"github.com/ojiman/kame-vault/plugins"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasViolation(vs []pluginsafety.Violation, plugin, reason string) bool {
	for _, v := range vs {
		if v.Plugin == plugin && strings.Contains(v.Reason, reason) {
			return true
		}
	}
	return false
}

func TestRealPluginsAreSafe(t *testing.T) {
	var ids []string
	for _, p := range plugins.All() {
		ids = append(ids, p.Info().ID)
	}
	vs := val(pluginsafety.Check("../../../plugins", ids)).ok(t)
	for _, v := range vs {
		t.Errorf("violation: %+v", v)
	}
}

// The check is only worth something if it fails on a bad plugin.
func TestBadPluginIsCaught(t *testing.T) {
	src, err := os.ReadFile("testdata/badplugin/bad.go")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "bad", "bad.go"), strings.Replace(string(src), "//go:build ignore\n", "", 1))
	vs := val(pluginsafety.Check(dir, []string{"bad"})).ok(t)
	if !hasViolation(vs, "bad", "net/http") {
		t.Errorf("net/http import not reported; got %+v", vs)
	}
	if !hasViolation(vs, "bad", "testdata") {
		t.Errorf("missing testdata folder not reported; got %+v", vs)
	}
}

func TestUnregisteredPluginIsCaught(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "good", "good.go"), `package good

import (
	"io"

	"github.com/ojiman/kame-vault/pluginkit"
)

type plugin struct{}

func (plugin) Info() pluginkit.Info { return pluginkit.Info{ID: "good", Name: "Good"} }

func (plugin) Detect(string, []byte) bool { return false }

func (plugin) Parse(io.Reader, string) (*pluginkit.Result, error) { return &pluginkit.Result{}, nil }
`)
	write(t, filepath.Join(dir, "good", "testdata", "sample.csv"), "a,b\n")
	write(t, filepath.Join(dir, "good", "testdata", "sample.golden"), "{}\n")
	vs := val(pluginsafety.Check(dir, nil)).ok(t)
	if !hasViolation(vs, "good", "not registered") {
		t.Errorf("unregistered plugin not reported; got %+v", vs)
	}
	if len(vs) != 1 {
		t.Errorf("a safe plugin should have only the registry violation; got %+v", vs)
	}
}
