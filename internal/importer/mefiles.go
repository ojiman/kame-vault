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

// MEFiles reads all Money Forward ME files in a folder: those that kv import --inbox
// would take. Anything else that looks like one is an error, because it can be the
// file of a month that would be missing. Errors name files and lines, but no folders
// and no contents.
func MEFiles(folder string) ([]store.MEFile, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, fmt.Errorf("the folder cannot be read: %w", withoutPath(err))
	}
	var files []store.MEFile
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || e.IsDir() {
			continue
		}
		path := filepath.Join(folder, e.Name())
		head, err := readHead(path)
		if err == nil && !mfme.LooksLikeExport(e.Name(), head) {
			continue
		}
		if err == nil && !e.Type().IsRegular() {
			return nil, fmt.Errorf("%s: %s", e.Name(), isLink)
		}
		var f file
		if err == nil {
			f, err = read(path)
		}
		if err != nil {
			if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
				continue // the user or another kv took it away
			}
			return nil, fmt.Errorf("%s cannot be read", e.Name())
		}
		if !mfme.New().Detect(f.name, f.data[:min(len(f.data), headSize)]) {
			return nil, fmt.Errorf("%s looks like an ME file, but its name or its first line is different", f.name)
		}
		result, err := parseME(f)
		if err != nil {
			return nil, err
		}
		files = append(files, store.MEFile{Name: f.name, SHA256: f.sha256(), Time: f.time, Result: result})
	}
	return files, nil
}

func parseME(f file) (*pluginkit.Result, error) {
	result, err := mfme.New().Parse(bytes.NewReader(f.data), f.name)
	if err != nil {
		return nil, fmt.Errorf("%s looks like an ME file, but kv cannot read it: %s", f.name, parseProblem(err))
	}
	return result, nil
}

func withoutPath(err error) error {
	if e := (*fs.PathError)(nil); errors.As(err, &e) {
		return e.Err
	}
	return err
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

// ArchivedMEFile reads an imported ME file again.
func ArchivedMEFile(s *store.Store) store.ReadMEFile {
	return func(m store.MEFile) (*pluginkit.Result, error) {
		f, err := read(filepath.Join(s.Dir(), archiveDir, m.SHA256, m.Name))
		if err != nil || f.sha256() != m.SHA256 {
			return nil, fmt.Errorf("the archived copy of %s is missing or changed: put the file in the inbox again", m.Name)
		}
		return parseME(f)
	}
}
