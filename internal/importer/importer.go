// Package importer brings statement files into the store (design §6.4). Each
// file is one database transaction: all of it is stored, or nothing.
package importer

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
)

// Options change how files are imported.
type Options struct {
	Plugins  []pluginkit.Plugin
	PluginID string // use this plugin instead of asking every plugin
	DryRun   bool   // report only; change nothing
	Again    bool   // read a file again that was already imported
}

// Status says what happened to a file.
type Status int

const (
	Refused Status = iota
	Imported
	AlreadyImported
)

// FileReport says what happened to one file. For an imported file, every row is
// in exactly one of Inserted, AlreadyStored, Different, and SkippedByCutover.
// Otherwise all counts are zero.
type FileReport struct {
	File   string // file name without folder
	Status Status
	Batch  int64 // 0 if nothing was stored

	Inserted         int
	AlreadyStored    int
	Different        int // the stored row says something else; it was not changed
	SkippedByCutover int

	Transfers      []store.Transaction // inserted rows that kv marked as transfers
	OtherBalances  []int               // lines of balances where another file has another one
	NotConverted   int                 // inserted rows without a yen amount
	DifferentLines []int               // the lines of the Different rows, each line once
	Warnings       []string
	Reason         string // why the file was refused; it can name accounts
	PublicReason   string // the same without account names and days

	// Gaps are days after the cutover that no file covers, for the ME accounts in
	// this file. They are there with every import until all days are covered.
	Gaps []store.Gap
	// Unchecked are ME accounts in this file where no file says which days it
	// covers. For them, only the days before the first row can be a gap.
	Unchecked []string

	// FromPlugin is what the plugin itself wrote. It can have contents of the
	// file, so it is for a person only. All other texts have none.
	FromPlugin []string
}

const unreadable = "the file cannot be read"

// Files imports the given files. The files stay where they are. In a dry run,
// each file is compared with what is stored now, not with the other files.
func Files(s *store.Store, paths []string, o Options) ([]FileReport, error) {
	var reports []FileReport
	for _, path := range paths {
		f, err := read(path)
		if err != nil {
			reports = append(reports, FileReport{File: filepath.Base(path), Reason: unreadable, PublicReason: unreadable})
			continue
		}
		r, err := importFile(s, f, o)
		if err != nil {
			return reports, err
		}
		reports = append(reports, r)
	}
	return reports, nil
}

// file is a file as it was when kv read it. Everything is done with these bytes,
// because the file on the disk can change at any time.
type file struct {
	name string // without folder
	data []byte
	time time.Time
}

func (f file) sha256() string {
	sum := sha256.Sum256(f.data)
	return hex.EncodeToString(sum[:])
}

func read(path string) (file, error) {
	f, err := openFile(path)
	if err != nil {
		return file{}, err
	}
	defer f.Close()
	return readFrom(f)
}

func openFile(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a file")
	}
	return os.Open(path)
}

// readFrom takes the time and the contents from the open file. By its name, the
// two could come from different files.
func readFrom(f *os.File) (file, error) {
	info, err := f.Stat()
	if err != nil {
		return file{}, err
	}
	data, err := io.ReadAll(f)
	return file{filepath.Base(f.Name()), data, info.ModTime()}, err
}

var lineInError = regexp.MustCompile(`^line ([0-9]+):`)

// parseProblem says where a plugin stopped, without the words of the plugin.
func parseProblem(err error) string {
	if m := lineInError.FindStringSubmatch(err.Error()); m != nil {
		return "line " + m[1] + ": the plugin cannot read this line"
	}
	return "the plugin cannot read this file"
}

// importFile returns an error only if kv itself has a problem. A problem with the
// file is in the report.
func importFile(s *store.Store, f file, o Options) (FileReport, error) {
	report := FileReport{File: f.name}
	refused := func(reason string) (FileReport, error) {
		report.Reason, report.PublicReason = reason, reason
		return report, nil
	}
	p, err := choosePlugin(f, o)
	if err != nil {
		return refused(err.Error())
	}
	result, err := p.Parse(bytes.NewReader(f.data), f.name)
	if err != nil {
		report.FromPlugin = []string{err.Error()}
		return refused(parseProblem(err))
	}
	res, err := s.Import(store.ImportFile{
		PluginID: p.Info().ID, FromBank: p.Info().Kind == pluginkit.KindBank, Name: f.name, SHA256: f.sha256(), Time: f.time, Result: result,
		InInbox: InboxMEFile(s), DryRun: o.DryRun, Again: o.Again,
	}, func() error { return archive(s.Dir(), f) })
	if refusal := (store.Refusal{}); errors.As(err, &refusal) {
		report.Reason, report.PublicReason = refusal.Reason, cmp.Or(refusal.Public, refusal.Reason)
		return report, nil
	}
	if err != nil {
		return report, fmt.Errorf("%s: %w", f.name, err)
	}
	if res.AlreadyImported {
		report.Status = AlreadyImported
		return report, nil
	}
	report.Status = Imported
	report.Batch = res.Batch
	report.Inserted, report.AlreadyStored, report.Different = res.Inserted, res.AlreadyStored, res.Different
	report.SkippedByCutover, report.Gaps, report.Unchecked = res.Skipped, res.Gaps, res.Unchecked
	report.Transfers, report.OtherBalances = res.Transfers, res.OtherBalances
	report.NotConverted, report.DifferentLines = res.NotConverted, res.DifferentLines
	for _, w := range result.Warnings {
		report.Warnings = append(report.Warnings, fmt.Sprintf("line %d: the plugin has a remark", w.Line))
		report.FromPlugin = append(report.FromPlugin, fmt.Sprintf("line %d: %s", w.Line, w.Message))
	}
	return report, nil
}

// headSize is how much of a file a plugin gets to recognize it.
const headSize = 4096

func choosePlugin(f file, o Options) (pluginkit.Plugin, error) {
	var found []pluginkit.Plugin
	head := f.data[:min(len(f.data), headSize)]
	for _, p := range o.Plugins {
		if o.PluginID == p.Info().ID || o.PluginID == "" && p.Detect(f.name, head) {
			found = append(found, p)
		}
	}
	var ids []string
	for _, p := range found {
		ids = append(ids, p.Info().ID)
	}
	switch {
	case len(found) == 0 && o.PluginID != "":
		return nil, fmt.Errorf("there is no plugin %q", o.PluginID)
	case len(found) == 0:
		return nil, errors.New("no plugin can read this file")
	case len(found) > 1:
		return nil, fmt.Errorf("more than one plugin can read this file: %q; choose one with --plugin", ids)
	}
	return found[0], nil
}
