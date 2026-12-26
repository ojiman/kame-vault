package m2migrate

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/migrate"
)

// The whole move: ME up to 24 November, the card company from 25 November. The
// order of the files does not matter, and no purchase is counted twice.
func TestMigrationInAnyOrder(t *testing.T) {
	files := []file{october, november, december, newCard}
	for _, order := range orders(len(files)) {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, with("2026-11"))
			w.putInInbox(november) // Confirm looks for it here
			w.confirm()
			for _, i := range order {
				w.mustLoad(files[i])
			}
			w.wantRows(migrated...)
			w.wantSources()
		})
	}
}

// The same with everything in the inbox at once. Files go in by name, so the card
// file has a name before or after the ME files.
func TestMigrationFromTheInbox(t *testing.T) {
	for _, name := range []string{"a_card.csv", "z_card.csv"} {
		w := newWorld(t, with("2026-11"))
		files := []file{october, november, december, {name, newCard.text}}
		w.putInInbox(files...)
		w.confirm()
		for _, r := range w.inbox(files...) {
			switch r.File {
			case october.name:
				want(t, r, 1, 0, 0, 0)
			case november.name:
				want(t, r, 3, 0, 0, 0)
			case december.name:
				want(t, r, 0, 0, 0, 2)
			case name:
				want(t, r, 2, 0, 0, 1)
			}
		}
		w.wantRows(migrated...)
		w.wantSources()
	}
}

// Confirm says what the user has just confirmed.
func TestConfirm(t *testing.T) {
	w := newWorld(t, with("2026-11"))
	if _, err := migrate.Confirm(w.store); err == nil {
		t.Error("confirmed without an ME file")
	}
	w.putInInbox(october)
	if _, err := migrate.Confirm(w.store); err == nil {
		t.Error("confirmed with the file of another period")
	}
	w.putInInbox(november)
	c, err := migrate.Confirm(w.store)
	if err != nil || c.Cutover.String() != "2026-11" || c.Date != day("2026-11-25") || c.File != november.name {
		t.Errorf("confirmed: %+v, %v", c, err)
	}

	w = newWorld(t, with(""))
	w.putInInbox(november)
	if _, err := migrate.Confirm(w.store); err == nil {
		t.Error("confirmed without a cutover in kv.json")
	}
}

// The user exported November twice. The first file lacks the last purchase. Both
// have the same name, so only the import shows which one was confirmed. The time of
// the files does not matter, because copying a file changes it.
func TestConfirmWhichFile(t *testing.T) {
	first := meFile("2026-11", novemberRows()[0], novemberRows()[2])
	for name, c := range map[string]struct {
		imported         []file
		inInbox          []file
		confirmed, other file
	}{
		"the last import":                       {[]file{first, november}, nil, november, first},
		"the last import, not the longest file": {[]file{november, first}, nil, first, november},
		"the inbox before an import":            {[]file{first}, []file{november}, november, first},
		"the inbox, not the longest file":       {[]file{november}, []file{first}, first, november},
	} {
		for age, otherTime := range map[string]time.Time{
			"older": exported.Add(24 * time.Hour), "newer": exported.Add(-24 * time.Hour),
		} {
			t.Run(name+", "+age+" than the other", func(t *testing.T) {
				at := func(f file) time.Time {
					if f == c.other {
						return otherTime
					}
					return exported
				}
				w := newWorld(t, with(""))
				for _, f := range c.imported {
					if r := w.loadAt(f, at(f)); r.Status != importer.Imported {
						t.Fatalf("status %d, reason %q", r.Status, r.Reason)
					}
				}
				w.mustReopen(with("2026-11"))
				for _, f := range c.inInbox {
					w.writeAt(filepath.Join(w.dir, "inbox"), f, at(f))
				}
				w.confirm()
				w.options.Again = true // some of them are imported already
				wantRefused(t, w.loadAt(c.other, at(c.other)), "kv migrate confirm")
				if r := w.load(c.confirmed); r.Status != importer.Imported {
					t.Errorf("the confirmed file: status %d, reason %q", r.Status, r.Reason)
				}
				w.mustLoad(newCard)
				w.wantRows(migrated[0], migrated[2], migrated[3], migrated[4], migrated[5])
				w.wantSources()
			})
		}
	}
}

// The cutover month may have no rows. Then its file is equal to that of any other
// empty month, but only the right one counts.
func TestConfirmAnEmptyMonth(t *testing.T) {
	empty := func(period string) file { return meFile(period) }
	w := newWorld(t, with(""))
	w.mustLoad(empty("2026-10"))
	w.mustReopen(with("2026-11"))
	if _, err := migrate.Confirm(w.store); err == nil {
		t.Error("the empty file of October was taken for November")
	}
	w.mustReopen(with(""))
	w.mustLoad(empty("2026-11"), empty("2026-09"))
	w.mustReopen(with("2026-11"))
	w.confirm()
	want(t, w.load(newCard), 2, 0, 0, 1)
}

// The file of the cutover month was exported before the month was over: its last
// days would be in no source.
func TestExportedTooEarly(t *testing.T) {
	early := time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC)
	w := newWorld(t, with("2026-11"))
	inbox := filepath.Join(w.dir, "inbox")
	w.writeAt(inbox, november, early)
	if _, err := migrate.Confirm(w.store); err == nil {
		t.Error("confirmed with a file from 20 November")
	}
	wantRefused(t, w.load(newCard), "kv migrate confirm")
	w.wantRows()

	w.writeAt(inbox, november, exported)
	w.confirm()
	want(t, w.load(newCard), 2, 0, 0, 1)

	// The same if the early file is already imported.
	w = newWorld(t, with(""))
	w.writeAt(filepath.Join(w.dir, "inbox"), november, early)
	w.inbox(november)
	w.mustReopen(with("2026-11"))
	if _, err := migrate.Confirm(w.store); err == nil {
		t.Error("confirmed with an imported file from 20 November")
	}
}

// Without a confirmed cutover, kv takes no file that would need one. Nothing is
// lost: after the confirmation, the very same files go in.
func TestCutoverWithoutConfirmation(t *testing.T) {
	w := newWorld(t, with("2026-11"))
	w.putInInbox(october, november, newCard)
	for _, r := range w.inbox(october, november, newCard) {
		wantRefused(t, r, "kv migrate confirm")
	}
	w.wantRows()
	want(t, w.load(cardFile("card_b.csv", "", "CARD-B,2026-11-01,-700,OTHER CARD")), 1, 0, 0, 0) // not in ME

	w.confirm()
	w.inbox(october, november, newCard)
	w.wantRows(append(migrated[:len(migrated):len(migrated)], "card_b 2026-11-01 -700 OTHER CARD")...)
	w.wantSources()
}

// While no cutover is set, ME files go in as they are, for a first look. A card
// file with one row for an ME account waits as a whole.
func TestNoCutoverYet(t *testing.T) {
	w := newWorld(t, with(""))
	w.mustLoad(october, november, december)
	before := w.rows()
	if len(before) != 6 {
		t.Errorf("%d rows, want 6", len(before))
	}
	mixed := cardFile("card.csv", "", "CARD-B,2026-11-01,-700,OTHER CARD", "CARD-A,2026-11-28,-5000,DEC BOOKS")
	wantRefused(t, w.load(mixed), "cutover")
	w.wantRows(before...)

	// The refused file is not remembered: it goes in once the cutover is confirmed.
	w = newWorld(t, with(""))
	w.mustLoad(november)
	wantRefused(t, w.load(mixed), "cutover")
	w.mustReopen(with("2026-11"))
	w.confirm()
	want(t, w.load(mixed), 2, 0, 0, 0)
	w.wantRows("bank 2026-11-10 9000 NOV SALARY", "card_a 2026-10-23 -2000 NOV FIRST", "card_a 2026-11-24 -3000 NOV LAST",
		"card_a 2026-11-28 -5000 DEC BOOKS", "card_b 2026-11-01 -700 OTHER CARD")
}

// What the user confirmed has changed: kv asks again.
func TestConfirmationIsNoLongerValid(t *testing.T) {
	other := with("2026-11")
	other.shift = "none" // the same cutover date, but other ME periods
	later := meFile("2026-11", append(novemberRows(), meRow{date: "2026-11-20", yen: -10, text: "FORGOTTEN", id: "n4"})...)
	for name, change := range map[string]func(*world){
		"other cutover":        func(w *world) { w.mustReopen(with("2026-10")) },
		"other ME period rule": func(w *world) { w.mustReopen(other) },
		"other file":           func(w *world) { w.putInInbox(later) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, with("2026-11"))
			w.putInInbox(october, november)
			w.confirm()
			change(w)
			wantRefused(t, w.load(newCard), "kv migrate confirm")
			for _, r := range w.inbox(october, november) { // the other file has the same name
				wantRefused(t, r, "kv migrate confirm")
			}
			w.wantRows()
		})
	}
}

// Once a file went in with the cutover, the cutover stays. Rows that are stored
// were chosen by the old day, so another day could count purchases twice.
// One file is enough, from either side, also if the cutover skipped all its rows.
func TestCutoverIsLockedAfterUse(t *testing.T) {
	otherRule := with("2026-11")
	otherRule.startDay = 20
	for name, first := range map[string]file{
		"an ME file": november, "an earlier ME file": october, "an ME file after the cutover": december, "a card file": newCard,
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, with("2026-11"))
			w.putInInbox(november)
			w.confirm()
			w.mustLoad(first)
			before := w.rows()
			for name, o := range map[string]settings{
				"earlier": with("2026-10"), "later": with("2026-12"), "none": with(""), "other ME period rule": otherRule,
			} {
				if err := w.reopen(o); err == nil {
					t.Errorf("%s: kv started with a changed cutover", name)
				}
				w.mustReopen(with("2026-11"))
				w.wantRows(before...)
			}
		})
	}
}

// The user edited a row in ME and exported the cutover month again. That is
// another file, so kv asks again, but the cutover itself is the same.
func TestCutoverMonthExportedAgain(t *testing.T) {
	w := newWorld(t, with("2026-11"))
	w.putInInbox(november)
	w.confirm()
	w.mustLoad(november, newCard)
	before := w.rows()
	rows := novemberRows()
	rows[0].yen = -2222
	again := meFile("2026-11", rows...)
	wantRefused(t, w.load(again), "kv migrate confirm")
	w.putInInbox(again)
	w.confirm()
	want(t, w.load(again), 0, 2, 1, 0)
	w.wantRows(before...)
}

// ME rows that are stored already do not fit the new cutover, or the ME periods
// that it is calculated from. The card file could bring the same purchases again,
// so kv refuses to confirm it.
func TestCutoverBeforeStoredRows(t *testing.T) {
	startsOn20 := with("2026-11")
	startsOn20.startDay, startsOn20.shift = 20, "none" // 2026-11 now ends on 19 November
	noShift := with("2026-11")
	noShift.shift = "none" // 2026-11 starts on 25 October, after a stored row; the cutover date is the same
	// Its only row fits all these rules, so the stored rows have to be checked.
	fits := meFile("2026-11", novemberRows()[2])
	for name, c := range map[string]struct {
		o       settings
		inInbox []file
	}{
		"a later period is stored":     {with("2026-10"), nil},
		"other ME rule, row too late":  {startsOn20, []file{fits}},
		"other ME rule, row too early": {noShift, []file{fits}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, with(""))
			w.mustLoad(october, november)
			w.putInInbox(c.inInbox...)
			before := w.rows()
			w.mustReopen(c.o)
			if _, err := migrate.Confirm(w.store); err == nil {
				t.Error("confirmed")
			}
			wantRefused(t, w.load(newCard), "kv migrate confirm")
			w.wantRows(before...)

			// The same files are fine with the right settings.
			w.mustReopen(with("2026-11"))
			w.confirm()
			w.mustLoad(newCard)
			w.wantRows(migrated...)
			w.wantSources()
		})
	}
}

// An account that has rows from the card company gets ME history as well.
func TestAccountBecomesMEAccount(t *testing.T) {
	cardB := func(date string) file {
		return cardFile("card_b.csv", "", "CARD-B,"+date+",-700,OTHER CARD")
	}
	both := with("2026-11")
	both.cardBIsME = true

	// One of its rows is before the cutover, so ME may have it too.
	w := newWorld(t, with("2026-11"))
	w.putInInbox(november)
	w.confirm()
	w.mustLoad(cardB("2026-11-24"))
	if err := w.reopen(both); err == nil {
		t.Error("kv started although the same purchase could come in twice")
	}
	w.mustReopen(with("2026-11")) // the new ref was not stored
	want(t, w.load(cardFile("card_b2.csv", "", "CARD-B,2026-11-23,-800,OTHER CARD")), 1, 0, 0, 0)

	// All of its rows are after the cutover: nothing can come in twice.
	w = newWorld(t, with("2026-11"))
	w.putInInbox(november)
	w.confirm()
	w.mustLoad(cardB("2026-11-25"))
	w.mustReopen(both)
	want(t, w.load(cardFile("card_b2.csv", "", "CARD-B,2026-11-23,-800,OTHER CARD")), 0, 0, 0, 1)
	w.wantRows("card_b 2026-11-25 -700 OTHER CARD")
}

// Equal purchases after the cutover work as for every other account.
func TestMatchedRowInMEAccount(t *testing.T) {
	w := newWorld(t, with("2026-11"))
	w.putInInbox(november)
	w.confirm()
	coffee := "CARD-A,2026-11-26,-400,EXAMPLE CAFE"
	w.mustLoad(cardFile("card_1.csv", "", coffee))
	r := w.load(cardFile("card_2.csv", "", coffee, "CARD-A,2026-11-24,-3000,NOV LAST"))
	want(t, r, 0, 1, 0, 1)
	if m, err := w.store.Matched(); err != nil || len(m) != 1 { // not the skipped one
		t.Errorf("matched rows: %+v, %v", m, err)
	}
	if err := w.store.AddMatched(r.Batch, 2); err != nil {
		t.Errorf("add: %v", err)
	}
	w.wantRows("card_a 2026-11-26 -400 EXAMPLE CAFE", "card_a 2026-11-26 -400 EXAMPLE CAFE")
}

// The ME period rule in kv.json is not the one that the user had in ME.
func TestRowOutsideItsMEPeriod(t *testing.T) {
	w := newWorld(t, with(""))
	rows := append(novemberRows(),
		meRow{date: "2026-10-22", yen: -98765, text: "SECRET SHOP", id: "x1"},
		meRow{date: "2026-11-25", yen: -98765, text: "SECRET SHOP", id: "x2"})
	r := w.load(meFile("2026-11", rows...))
	wantRefused(t, r, "2 rows")
	if strings.Contains(r.Reason, "98765") || strings.Contains(r.Reason, "SECRET") {
		t.Errorf("the reason shows contents: %s", r.Reason)
	}
	w.wantRows()

	// Without a rule kv cannot check it, and does not guess.
	unknown := with("")
	unknown.noPeriod = true
	w.mustReopen(unknown)
	wantRefused(t, w.load(november), "me_period")
	w.wantRows()
	w.mustReopen(with(""))
	want(t, w.load(november), 3, 0, 0, 0)
}

// The label from ME stays, whatever the user does with the periods in kv.
func TestSourcePeriodStays(t *testing.T) {
	w := newWorld(t, with(""))
	w.mustLoad(november)
	labels := func() string {
		txs, err := w.store.Transactions()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, tx := range txs {
			out = append(out, fmt.Sprintf("%s %s/%s", tx.Date, tx.SourcePeriod, tx.Period))
		}
		return strings.Join(out, ", ")
	}
	if got := labels(); got != "2026-10-23 2026-11/2026-10, 2026-11-24 2026-11/2026-11, 2026-11-10 2026-11/2026-11" {
		t.Errorf("months from the 1st: %s", got)
	}
	o := with("")
	o.appStart = 20
	w.mustReopen(o)
	if got := labels(); got != "2026-10-23 2026-11/2026-11, 2026-11-24 2026-11/2026-12, 2026-11-10 2026-11/2026-11" {
		t.Errorf("months from the 20th: %s", got)
	}
}

// Nothing is confirmed, locked, or stored by a dry run.
func TestDryRunBeforeTheCutoverIsUsed(t *testing.T) {
	w := newWorld(t, with("2026-11"))
	w.putInInbox(october, november)
	w.confirm()
	w.options.DryRun = true
	want(t, w.load(newCard), 2, 0, 0, 1)
	w.wantRows()
	if err := w.reopen(with("2026-10")); err != nil {
		t.Errorf("the dry run locked the cutover: %v", err)
	}
	if r := w.load(newCard); r.Status != importer.Refused {
		t.Error("another cutover works without a confirmation")
	}
}
