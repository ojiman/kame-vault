package importer

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
	"github.com/ojiman/kame-vault/plugins/mfme"
)

// MEFiles reads all Money Forward ME files in a folder. Its errors name files and
// lines, but no folders and no contents.
func MEFiles(folder string) ([]store.MEFile, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		if e := (*fs.PathError)(nil); errors.As(err, &e) {
			err = e.Err
		}
		return nil, fmt.Errorf("the folder cannot be read: %w", err)
	}
	plugin := mfme.New()
	var files []store.MEFile
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || !e.Type().IsRegular() {
			continue
		}
		f, err := read(filepath.Join(folder, e.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			continue // the user took it away
		}
		if err != nil {
			return nil, fmt.Errorf("%s cannot be read", e.Name())
		}
		if !plugin.Detect(f.name, f.data[:min(len(f.data), headSize)]) {
			continue
		}
		result, err := plugin.Parse(bytes.NewReader(f.data), f.name)
		if err != nil {
			return nil, fmt.Errorf("%s: %s", f.name, parseProblem(err))
		}
		files = append(files, store.MEFile{Name: f.name, SHA256: f.sha256(), Time: f.time, Result: result})
	}
	return files, nil
}

// InboxMEFile looks for the ME file of a period in the inbox.
func InboxMEFile(s *store.Store) store.FindMEFile {
	return func(p pluginkit.Period) (*store.MEFile, error) {
		inbox := filepath.Join(s.Dir(), inboxDir)
		if _, err := os.Stat(inbox); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		files, err := MEFiles(inbox)
		if err != nil {
			return nil, fmt.Errorf("inbox: %w", err)
		}
		for _, f := range files {
			if f.Result.SourcePeriod != nil && *f.Result.SourcePeriod == p {
				return &f, nil
			}
		}
		return nil, nil
	}
}
