package pluginsafety_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins"
)

var update = flag.Bool("update", false, "rewrite the .golden files")

// testdata returns the made-up files of a plugin. The folder of a plugin has its ID as
// the name, without "_".
func testdata(t *testing.T, p pluginkit.Plugin) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("../../plugins", strings.ReplaceAll(p.Info().ID, "_", ""), "testdata", "*.csv"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no testdata: %v", err)
	}
	return files
}

// Every plugin reads its made-up files as its .golden files say.
func TestGolden(t *testing.T) {
	for _, p := range plugins.All() {
		t.Run(p.Info().ID, func(t *testing.T) {
			for _, file := range testdata(t, p) {
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				if !p.Detect(filepath.Base(file), data) {
					t.Errorf("%s: not detected", file)
				}
				r, err := p.Parse(bytes.NewReader(data), filepath.Base(file))
				if err != nil {
					t.Errorf("%s: %v", file, err)
					continue
				}
				got, err := json.MarshalIndent(r, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, '\n')
				golden := strings.TrimSuffix(file, ".csv") + ".golden"
				if *update {
					if err := os.WriteFile(golden, got, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(golden)
				if err != nil {
					t.Error(err)
					continue
				}
				if !bytes.Equal(got, want) {
					t.Errorf("%s: result differs from %s:\n%s", file, golden, got)
				}
			}
		})
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) {
	return 0, &os.PathError{Op: "read", Path: "/private/EXAMPLE-PRIVATE.csv", Err: os.ErrPermission}
}

// A failed read must not carry the path of the user's file.
func TestReadErrorHidesPath(t *testing.T) {
	for _, p := range plugins.All() {
		_, err := p.Parse(brokenReader{}, filepath.Base(testdata(t, p)[0]))
		if err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("%s: error = %v, want one without the path", p.Info().ID, err)
		}
	}
}
