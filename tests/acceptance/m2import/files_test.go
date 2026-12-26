package m2import

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/pluginkit"
)

// Months without purchases are equal files. They are still two files.
func TestMonthsWithoutRows(t *testing.T) {
	for _, names := range [][2]string{
		{"card_2026-10.csv", "card_2026-11.csv"},
		{"card_2026-11.csv", "card_2026-10.csv"},
	} {
		w := newWorld(t)
		for _, name := range names {
			want(t, w.load(name), importer.Imported, 0, 0, 0)
			if !exists(w.archivePath(name)) {
				t.Errorf("%s is not in the archive", name)
			}
		}
		for _, name := range names {
			want(t, w.load(name), importer.AlreadyImported, 0, 0, 0)
		}
		// Downloaded again, the browser gives it another name for the same month.
		want(t, w.load("card_2026-11 (1).csv"), importer.AlreadyImported, 0, 0, 0)
	}
}

// One bad row: nothing from the file is stored, and the reason names the line
// but no contents. After the fix, the same file name goes in.
func TestOneBadRowStoresNothing(t *testing.T) {
	w := newWorld(t)
	w.putInInbox("card_1.csv", buy(1, 500, "EXAMPLE STORE"), "SECRET SHOP,98765")
	w.putInInbox("card_2.csv", buy(2, 800, "EXAMPLE CAFE"))
	reports := w.inbox()
	if len(reports) != 2 {
		t.Fatalf("%d reports, want 2", len(reports))
	}
	bad := reportFor(t, reports, "card_1.csv")
	want(t, bad, importer.Refused, 0, 0, 0)
	want(t, reportFor(t, reports, "card_2.csv"), importer.Imported, 1, 0, 0)
	if r := bad.Reason; !strings.Contains(r, "line 3") || strings.Contains(r, "SECRET") || strings.Contains(r, "98765") {
		t.Errorf("reason %q: want the line and no contents", r)
	}
	if !exists(w.inboxPath("card_1.csv")) {
		t.Error("the refused file is gone from the inbox")
	}
	w.wantRows("card_a 2026-11-02 -800 JPY EXAMPLE CAFE")

	w.putInInbox("card_1.csv", buy(1, 500, "EXAMPLE STORE"), buy(3, 900, "EXAMPLE BOOKS"))
	want(t, w.inboxOne(), importer.Imported, 2, 0, 0)
}

// The plugin could not read a row. After the plugin is fixed, the very same file
// goes in: a refused file does not count as imported.
func TestRefusedFileAfterPluginFix(t *testing.T) {
	w := newWorld(t)
	lines := []string{buy(1, 500, "EXAMPLE STORE"), buy(2, 800, "EXAMPLE CAFE")}
	fixed := w.options.Plugins
	w.options.Plugins = []pluginkit.Plugin{card{id: "test_card", failLine: 3}}
	want(t, w.load("card.csv", lines...), importer.Refused, 0, 0, 0)
	w.wantRows()
	w.options.Plugins = fixed
	want(t, w.load("card.csv", lines...), importer.Imported, 2, 0, 0)
}

// Accounts that are not in kv.json: all are named at once. After they are added,
// the very same file goes in.
func TestUnknownAccounts(t *testing.T) {
	w := newWorld(t)
	lines := []string{
		buy(1, 500, "EXAMPLE STORE"),
		"CARD-X,2026-11-02,-600,JPY,EXAMPLE STORE,,",
		"CARD-Y,2026-11-03,-700,JPY,EXAMPLE STORE,,",
	}
	r := w.load("card.csv", lines...)
	want(t, r, importer.Refused, 0, 0, 0)
	if !strings.Contains(r.Reason, "CARD-X") || !strings.Contains(r.Reason, "CARD-Y") {
		t.Errorf("reason %q does not name both accounts", r.Reason)
	}
	w.wantRows()

	more := strings.Replace(defaultConfig, `"account_refs": [`, `"account_refs": [
    {"plugin": "test_card", "ref": "CARD-X", "account": "card_b"},
    {"plugin": "test_card", "ref": "CARD-Y", "account": "card_b"},`, 1)
	if err := w.reopen(more); err != nil {
		t.Fatal(err)
	}
	want(t, w.load("card.csv", lines...), importer.Imported, 3, 0, 0)
}

func TestWhichPlugin(t *testing.T) {
	w := newWorld(t)
	want(t, w.load("unknown.csv", buy(1, 500, "EXAMPLE STORE")), importer.Refused, 0, 0, 0)

	// Each of two plugins could import the file alone. kv does not pick one,
	// whatever their order.
	refs := strings.Replace(defaultConfig, `"account_refs": [`, `"account_refs": [
    {"plugin": "other_card", "ref": "CARD-A", "account": "card_a"},`, 1)
	if err := w.reopen(refs); err != nil {
		t.Fatal(err)
	}
	one, two := card{id: "test_card"}, card{id: "other_card"}
	w.options.DryRun = true
	for _, alone := range []card{one, two} {
		w.options.Plugins = []pluginkit.Plugin{alone}
		want(t, w.load("card.csv", buy(1, 500, "EXAMPLE STORE")), importer.Imported, 1, 0, 0)
	}
	w.options.DryRun = false
	for _, plugins := range [][]pluginkit.Plugin{{one, two}, {two, one}} {
		w.options.Plugins = plugins
		want(t, w.load("card.csv", buy(1, 500, "EXAMPLE STORE")), importer.Refused, 0, 0, 0)
	}
	w.wantRows()

	w.options.PluginID = "test_card"
	want(t, w.load("card.csv", buy(1, 500, "EXAMPLE STORE")), importer.Imported, 1, 0, 0)
	w.options.Plugins = []pluginkit.Plugin{one} // it could read the file
	w.options.PluginID = "no_such_plugin"
	want(t, w.load("card_2.csv", buy(2, 800, "EXAMPLE CAFE")), importer.Refused, 0, 0, 0)
}

// A dry run gives the same numbers and changes nothing.
func TestDryRun(t *testing.T) {
	w := newWorld(t)
	w.load("card_1.csv", buy(1, 500, "EXAMPLE STORE"))
	next := []string{buy(1, 500, "EXAMPLE STORE"), buy(2, 800, "EXAMPLE CAFE")}
	w.putInInbox("card_2.csv", next...)
	w.options.DryRun = true
	want(t, w.inboxOne(), importer.Imported, 1, 1, 0)
	w.wantRows("card_a 2026-11-01 -500 JPY EXAMPLE STORE")
	if len(w.matched()) != 0 {
		t.Error("the dry run stored matched rows")
	}
	if !exists(w.inboxPath("card_2.csv")) || exists(w.archivePath("card_2.csv", next...)) {
		t.Error("the dry run moved or archived the file")
	}
	w.options.DryRun = false
	want(t, w.inboxOne(), importer.Imported, 1, 1, 0)
}

// An imported file moves from the inbox to the archive, byte for byte. A file
// outside the data folder stays where it is.
func TestInboxAndArchive(t *testing.T) {
	w := newWorld(t)
	lines := []string{buy(1, 500, "EXAMPLE STORE")}
	w.putInInbox("card.csv", lines...)
	want(t, w.inboxOne(), importer.Imported, 1, 0, 0)
	if exists(w.inboxPath("card.csv")) {
		t.Error("the file is still in the inbox")
	}
	if got, err := os.ReadFile(w.archivePath("card.csv", lines...)); err != nil || string(got) != content(lines...) {
		t.Errorf("archive: %v, %d bytes", err, len(got))
	}
	if n := len(w.inbox()); n != 0 {
		t.Errorf("%d reports for an empty inbox", n)
	}

	w.load("card_2.csv", buy(2, 800, "EXAMPLE CAFE"))
	if !exists(filepath.Join(w.downloads, "card_2.csv")) {
		t.Error("kv removed a file outside its data folder")
	}
}

// kv stopped halfway. Whatever was left behind, the next run finishes the job
// and counts nothing twice.
func TestInterruptedImport(t *testing.T) {
	lines := []string{buy(1, 500, "EXAMPLE STORE")}
	row := "card_a 2026-11-01 -500 JPY EXAMPLE STORE"
	aside := func(w *world, n string) string { return filepath.Join(w.dir, "aside", n, "card.csv") }

	t.Run("archived, but not stored", func(t *testing.T) {
		w := newWorld(t)
		w.write(w.archivePath("card.csv", lines...), content(lines...))
		w.putInInbox("card.csv", lines...)
		want(t, w.inboxOne(), importer.Imported, 1, 0, 0)
		w.wantRows(row)
	})
	t.Run("stored, but still in the inbox", func(t *testing.T) {
		w := newWorld(t)
		w.load("card.csv", lines...)
		w.putInInbox("card.csv", lines...)
		want(t, w.inboxOne(), importer.AlreadyImported, 0, 0, 0)
		if exists(w.inboxPath("card.csv")) {
			t.Error("the file is still in the inbox")
		}
		w.wantRows(row)
	})
	t.Run("stored and moved aside", func(t *testing.T) {
		w := newWorld(t)
		w.load("card.csv", lines...)
		w.write(aside(w, "1"), content(lines...))
		w.inbox()
		if exists(aside(w, "1")) {
			t.Error("the file is still aside")
		}
		w.wantRows(row)
	})
	// The file aside was never imported, and its name is taken in the inbox.
	t.Run("two files with one name", func(t *testing.T) {
		w := newWorld(t)
		w.write(aside(w, "1"), content(lines...))
		w.putInInbox("card.csv", buy(2, 800, "EXAMPLE CAFE"))
		reports := w.inbox()
		if len(reports) != 2 {
			t.Fatalf("%d reports, want 2", len(reports))
		}
		for _, r := range reports {
			want(t, r, importer.Imported, 1, 0, 0)
			if r.File != "card.csv" {
				t.Errorf("file name %q, want card.csv", r.File)
			}
		}
		if exists(aside(w, "1")) || exists(w.inboxPath("card.csv")) {
			t.Error("an imported file was left behind")
		}
		w.wantRows(row, "card_a 2026-11-02 -800 JPY EXAMPLE CAFE")
	})
}

// Another file with the same name arrives while kv reads the first one.
func TestFileReplacedDuringImport(t *testing.T) {
	w := newWorld(t)
	first := []string{buy(1, 500, "EXAMPLE STORE")}
	second := []string{buy(2, 800, "EXAMPLE CAFE")}
	w.putInInbox("card.csv", first...)
	normal := w.options.Plugins
	w.options.Plugins = []pluginkit.Plugin{card{id: "test_card", whileRead: func() {
		w.putInInbox("card.csv", second...)
	}}}
	want(t, w.inboxOne(), importer.Imported, 1, 0, 0)
	w.wantRows("card_a 2026-11-01 -500 JPY EXAMPLE STORE")
	if got, err := os.ReadFile(w.archivePath("card.csv", first...)); err != nil || string(got) != content(first...) {
		t.Errorf("the archive does not have the file that was imported: %v", err)
	}
	if got, err := os.ReadFile(w.inboxPath("card.csv")); err != nil || string(got) != content(second...) {
		t.Fatalf("the new file is not in the inbox: %v", err)
	}

	w.options.Plugins = normal
	want(t, w.inboxOne(), importer.Imported, 1, 0, 0)
	w.wantRows("card_a 2026-11-01 -500 JPY EXAMPLE STORE", "card_a 2026-11-02 -800 JPY EXAMPLE CAFE")
}

// Two kv processes import at the same time. Timing decides how much they overlap,
// so this is tried several times and only looks at the result. A test in
// internal/store checks the critical moment itself.
func TestTwoImportsAtOnce(t *testing.T) {
	shared := []string{buy(1, 500, "EXAMPLE STORE"), buy(2, 800, "EXAMPLE CAFE")}
	for name, files := range map[string][2][]string{
		"the same file":     {shared, shared},
		"overlapping files": {shared, append([]string{buy(3, 900, "EXAMPLE BOOKS")}, shared...)},
	} {
		for try := range 10 {
			t.Run(fmt.Sprint(name, " ", try), func(t *testing.T) {
				w := newWorld(t)
				paths := [2]string{w.download("card_1.csv", files[0]...), w.download("card_2.csv", files[1]...)}
				start := make(chan struct{})
				var wg sync.WaitGroup
				for _, path := range paths {
					s := w.open() // its own connection, like another process
					wg.Add(1)
					go func() {
						defer wg.Done()
						<-start
						reports, err := importer.Files(s, []string{path}, w.options)
						if err != nil {
							t.Errorf("import: %v", err)
							return
						}
						if len(reports) != 1 || reports[0].Status == importer.Refused {
							t.Errorf("reports: %+v", reports)
						}
					}()
				}
				close(start)
				wg.Wait()
				rows := []string{"card_a 2026-11-01 -500 JPY EXAMPLE STORE", "card_a 2026-11-02 -800 JPY EXAMPLE CAFE"}
				if name == "overlapping files" {
					rows = append(rows, "card_a 2026-11-03 -900 JPY EXAMPLE BOOKS")
				}
				w.wantRows(rows...)
			})
		}
	}
}

// Everything kv writes is readable by the owner only.
func TestFilesArePrivate(t *testing.T) {
	w := newWorld(t)
	w.load("card.csv", buy(1, 500, "EXAMPLE STORE"))
	files := 0
	err := filepath.WalkDir(w.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if path == w.dir || d.Name() == "kv.json" {
			return nil // made by the user
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s has mode %v", d.Name(), info.Mode())
		}
		if !d.IsDir() {
			files++
		}
		return nil
	})
	if err != nil || files < 2 {
		t.Errorf("found %d files (want the database and the archive): %v", files, err)
	}
}
