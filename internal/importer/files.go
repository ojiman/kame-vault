package importer

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/ojiman/kame-vault/internal/store"
)

// lockFile is locked while kv works in the inbox.
const lockFile = "inbox.lock"

// Folders in the data folder (design §6.4).
const (
	inboxDir   = "inbox" // the user puts new files here
	archiveDir = "raw"   // raw/<sha256>/<file name>: every imported file
	asideDir   = "aside" // aside/<number>/<file name>: on the way out of the inbox
)

// isLink is why kv takes no links from the inbox: it could not move the file away.
const isLink = "this is a link or something else, not a file; put the file itself here"

// Inbox imports every file in the inbox folder of the data folder, and removes
// those that are imported and archived. Files left over from an interrupted run
// come first. Only one kv does this at a time; another one waits.
func Inbox(s *store.Store, o Options) ([]FileReport, error) {
	unlock, err := lock(filepath.Join(s.Dir(), lockFile))
	if err != nil {
		return nil, fmt.Errorf("the inbox cannot be locked: %w", err)
	}
	defer unlock()
	left, err := filepath.Glob(filepath.Join(globEscape(s.Dir()), asideDir, "*", "*"))
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, path := range left {
		// Back to the inbox, unless a new file has the name now.
		if o.DryRun || !putBack(s.Dir(), path) {
			paths = append(paths, path)
		}
	}
	entries, err := os.ReadDir(filepath.Join(s.Dir(), inboxDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("the inbox cannot be read: %w", err)
	}
	var reports []FileReport
	for _, e := range entries {
		switch {
		case strings.HasPrefix(e.Name(), "."): // not from the user: .DS_Store, downloads that still run
		case e.Type().IsRegular():
			paths = append(paths, filepath.Join(s.Dir(), inboxDir, e.Name()))
		case !e.IsDir():
			reports = append(reports, FileReport{File: e.Name(), Reason: isLink, PublicReason: isLink})
		}
	}

	for _, path := range paths {
		f, err := read(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue // the user took it away
		}
		if err != nil {
			reports = append(reports, FileReport{File: filepath.Base(path), Reason: unreadable, PublicReason: unreadable})
			continue
		}
		r, err := importFile(s, f, o)
		if err != nil {
			return reports, err
		}
		if r.Status != Refused && !o.DryRun {
			waiting, err := remove(s.Dir(), path, f)
			if err != nil {
				return append(reports, r), fmt.Errorf("%s: %w", f.name, err)
			}
			if waiting != "" {
				r.Warnings = append(r.Warnings, "another file with this name arrived; it waits in "+waiting+" for the next import")
			}
		}
		reports = append(reports, r)
	}
	return reports, nil
}

// lock waits until no other kv has the lock. The system frees it when kv ends, also
// after a crash. The file itself stays: removing it would let two kv have a lock.
func lock(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// archive writes raw/<sha256>/<file name>. It is safe to do again.
func archive(dataDir string, f file) error {
	dir := filepath.Join(dataDir, archiveDir, f.sha256())
	path := filepath.Join(dir, f.name)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, f.data) {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("archive: %w", err)
	}
	// Never leave half a file under the real name.
	tmp, err := os.CreateTemp(dir, ".tmp-*") // mode 0600
	if err != nil {
		return fmt.Errorf("archive: %w", err)
	}
	defer os.Remove(tmp.Name()) // does nothing after the rename
	_, err = tmp.Write(f.data)
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("archive: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("archive: %w", err)
	}
	for _, d := range []string{dir, filepath.Dir(dir), dataDir} {
		if err := syncDir(d); err != nil {
			return fmt.Errorf("archive: %w", err)
		}
	}
	return nil
}

// syncDir makes sure that new names in a folder survive a power cut.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// remove takes an imported file out of the inbox (or out of aside). The file on
// the disk may be another one by now, so it is moved aside first, where nobody
// writes, and compared. Another file goes back to the inbox. If its name is taken
// there, it stays aside, and remove returns where.
func remove(dataDir, path string, f file) (waiting string, err error) {
	if err := archive(dataDir, f); err != nil {
		return "", err
	}
	if filepath.Dir(path) == filepath.Join(dataDir, inboxDir) {
		aside, err := newAsideDir(dataDir)
		if err != nil {
			return "", err
		}
		to := filepath.Join(aside, f.name)
		if err := os.Rename(path, to); err != nil {
			os.Remove(aside)
			if errors.Is(err, fs.ErrNotExist) {
				return "", nil // the user took it away
			}
			return "", err
		}
		path = to
	}
	now, err := os.ReadFile(path)
	switch {
	case err != nil:
		return "", err
	case !bytes.Equal(now, f.data):
		if putBack(dataDir, path) {
			return "", nil
		}
		return filepath.Rel(dataDir, path)
	}
	if err := os.Remove(path); err != nil {
		return "", err
	}
	os.Remove(filepath.Dir(path)) // only if it is empty
	return "", nil
}

// newAsideDir makes the next free numbered folder.
func newAsideDir(dataDir string) (string, error) {
	parent := filepath.Join(dataDir, asideDir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		dir := filepath.Join(parent, strconv.Itoa(n))
		if err := os.Mkdir(dir, 0o700); !errors.Is(err, fs.ErrExist) {
			return dir, err
		}
	}
}

// putBack moves a file from aside to the inbox under its own name. It never
// replaces a file there; then the file stays aside, and the result is false.
func putBack(dataDir, path string) bool {
	inbox := filepath.Join(dataDir, inboxDir)
	if err := os.MkdirAll(inbox, 0o700); err != nil {
		return false
	}
	// Unlike a rename, a link fails if the name is taken.
	if err := os.Link(path, filepath.Join(inbox, filepath.Base(path))); err != nil {
		return false
	}
	os.Remove(path)
	os.Remove(filepath.Dir(path)) // only if it is empty
	return true
}

// globEscape makes a folder name safe for filepath.Glob.
func globEscape(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}
