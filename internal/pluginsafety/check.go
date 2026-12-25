// Package pluginsafety checks that plugins keep to the plugin rules (design §5.3).
package pluginsafety

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Violation is one broken rule.
type Violation struct {
	Plugin string // folder name under the plugins directory
	File   string
	Reason string
}

// Check inspects every plugin folder under pluginsDir. registered holds the
// IDs of the plugins listed in the registry.
func Check(pluginsDir string, registered []string) ([]Violation, error) {
	entries, err := os.ReadDir(pluginsDir)
	if err != nil {
		return nil, err
	}
	var all []Violation
	for _, e := range entries {
		if !e.IsDir() {
			if e.Name() != "registry.go" {
				all = append(all, Violation{File: e.Name(), Reason: "only registry.go may be directly under the plugins folder"})
			}
			continue
		}
		vs, err := checkPlugin(pluginsDir, e.Name(), registered)
		if err != nil {
			return nil, err
		}
		all = append(all, vs...)
	}
	return all, nil
}

func checkPlugin(pluginsDir, name string, registered []string) ([]Violation, error) {
	var vs []Violation
	report := func(file, format string, args ...any) {
		vs = append(vs, Violation{name, file, fmt.Sprintf(format, args...)})
	}
	root := filepath.Join(pluginsDir, name)
	id := ""
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == filepath.Join(root, "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(pluginsDir, path)
		if err != nil {
			return err
		}
		switch {
		case strings.HasSuffix(path, "_test.go"), filepath.Ext(path) == ".md":
			return nil
		case filepath.Ext(path) != ".go":
			report(rel, "only .go and .md files are allowed outside testdata/")
			return nil
		}
		// Parsed whatever its build tags say, so a tag cannot hide a file.
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			report(rel, "does not parse: %v", err)
			return nil
		}
		packages := map[string]string{} // name in this file -> import path
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil || !allowedImports[p] {
				report(rel, "imports %s, which is not on the allowlist", imp.Path.Value)
				continue
			}
			local := p[strings.LastIndex(p, "/")+1:]
			if imp.Name != nil {
				local = imp.Name.Name
			}
			if local == "." {
				report(rel, "dot import of %s hides which names it uses", imp.Path.Value)
			}
			packages[local] = p
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok && slices.Contains(forbiddenNames[packages[x.Name]], n.Sel.Name) {
					report(rel, "uses %s.%s: a plugin may only read the file it is given", packages[x.Name], n.Sel.Name)
				}
			case *ast.CallExpr:
				if fn, ok := ast.Unparen(n.Fun).(*ast.Ident); ok && (fn.Name == "print" || fn.Name == "println") {
					report(rel, "uses the builtin %s", fn.Name)
				}
			}
			return true
		})
		for _, group := range f.Comments {
			for _, c := range group.List {
				for _, directive := range []string{"//go:linkname", "//go:embed"} {
					if strings.HasPrefix(c.Text, directive) {
						report(rel, "uses %s", directive)
					}
				}
			}
		}
		if found := pluginID(f); found != "" && filepath.Dir(path) == root {
			id = found
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	for _, ext := range []string{"csv", "golden"} {
		found, err := filepath.Glob(filepath.Join(root, "testdata", "*."+ext))
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			report("", "testdata/ needs at least one .%s file", ext)
		}
	}
	switch {
	case id == "":
		report("", "no ID found: Info() must return pluginkit.Info{ID: \"...\"} with a literal ID")
	case !slices.Contains(registered, id):
		report("", "plugin %q is not registered in plugins/registry.go", id)
	}
	return vs, nil
}

// pluginID returns the literal ID in the value returned by an Info method.
func pluginID(f *ast.File) string {
	id := ""
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name != "Info" {
			continue
		}
		ast.Inspect(fn, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			key, isIdent := kv.Key.(*ast.Ident)
			lit, isLit := kv.Value.(*ast.BasicLit)
			if isIdent && isLit && key.Name == "ID" && lit.Kind == token.STRING {
				id, _ = strconv.Unquote(lit.Value)
			}
			return true
		})
	}
	return id
}
