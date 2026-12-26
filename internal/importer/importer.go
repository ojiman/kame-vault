// Package importer brings statement files into the store (design §6.4). Each
// file is one database transaction: all of it is stored, or nothing.
package importer

import (
	"errors"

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

	NotConverted   int   // inserted rows without a yen amount
	DifferentLines []int // where the Different rows are in the file
	Warnings       []string
	Reason         string // why the file was refused
}

// Files imports the given files. The files stay where they are.
func Files(s *store.Store, paths []string, o Options) ([]FileReport, error) {
	return nil, errors.New("not implemented")
}

// Inbox imports every file in the inbox folder of the data folder, and removes
// those that are imported and archived. Files left over from an interrupted run
// come first.
func Inbox(s *store.Store, o Options) ([]FileReport, error) {
	return nil, errors.New("not implemented")
}
