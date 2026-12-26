package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/period"
	"github.com/ojiman/kame-vault/pluginkit"
)

// The new sources start on 2026-11-25 here.
func migrationConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := testConfig(t, refA, config.AccountRef{Plugin: "mf_me", Ref: "ME A", Account: "a"})
	rule, err := period.NewRule(25, period.ShiftPreviousBusinessDay, period.DefaultCalendar())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Migration = config.Migration{MEPeriod: &rule, StartDay: 25, Shift: "previous_business_day",
		Cutover: &pluginkit.Period{Year: 2026, Month: 11}}
	return cfg
}

func on(line, month, day int) pluginkit.Transaction {
	b := buy(line, fmt.Sprint("SHOP ", line))
	b.Date = pluginkit.Date{Year: 2026, Month: time.Month(month), Day: day}
	return b
}

// inInbox is an inbox with the ME file of every period.
func inInbox(at time.Time, rows ...pluginkit.Transaction) FindMEFile {
	return func(p pluginkit.Period) (*MEFile, error) {
		return &MEFile{Name: "me.csv", SHA256: "me", Time: at, Result: &pluginkit.Result{Transactions: rows}}, nil
	}
}

var december = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func confirm(t *testing.T, s *Store) {
	t.Helper()
	if _, _, err := s.ConfirmCutover(inInbox(december), nil); err != nil {
		t.Fatal(err)
	}
}

func loadCard(s *Store, sha string, coverage *pluginkit.DateRange, rows ...pluginkit.Transaction) (ImportResult, error) {
	return s.Import(ImportFile{PluginID: "test", Name: sha, SHA256: sha, Time: time.Now(), InInbox: inInbox(december),
		Result: &pluginkit.Result{Transactions: rows, Coverage: coverage}}, func() error { return nil })
}

// A new holiday calendar could give another cutover date. Once it is used, the
// stored one stays, and kv still starts. Before that, the user confirms again.
func TestNewCalendarDoesNotMoveTheCutover(t *testing.T) {
	for _, used := range []bool{true, false} {
		dir := t.TempDir()
		s := open(t, dir, migrationConfig(t))
		confirm(t, s)
		if used {
			if _, err := loadCard(s, "1", nil, on(2, 11, 26)); err != nil {
				t.Fatal(err)
			}
		}
		// As if the old calendar had given the day before.
		if _, err := s.db.Exec("UPDATE cutover SET date = '2026-11-24'"); err != nil {
			t.Fatal(err)
		}
		s.Close()
		s = open(t, dir, migrationConfig(t))
		res, err := loadCard(s, "2", nil, on(2, 11, 23), on(3, 11, 24))
		if used && (err != nil || res.Inserted != 1 || res.Skipped != 1) {
			t.Errorf("used: %+v, %v", res, err)
		}
		if !used && !errors.As(err, &Refusal{}) {
			t.Errorf("not used: %+v, %v", res, err)
		}
		c, _, err := s.ConfirmCutover(inInbox(december), nil)
		if want := map[bool]int{true: 24, false: 25}[used]; err != nil || c.Date.Day != want {
			t.Errorf("confirmed again: %+v, %v, want day %d", c, err, want)
		}
	}
}

// Dates in ME are Japanese dates. The file was made in the first minute of the
// 25th, or in the last one of the 24th.
func TestFileTimeIsJapaneseTime(t *testing.T) {
	midnight := time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)
	s := open(t, t.TempDir(), migrationConfig(t))
	if _, _, err := s.ConfirmCutover(inInbox(midnight.Add(-time.Second)), nil); err == nil {
		t.Error("confirmed with a file from the 24th")
	}
	if _, _, err := s.ConfirmCutover(inInbox(midnight), nil); err != nil {
		t.Error(err)
	}
}

// A wrong ME period rule must be noticed before a card file locks the cutover.
func TestConfirmChecksTheRowsOfTheFile(t *testing.T) {
	s := open(t, t.TempDir(), migrationConfig(t))
	_, _, err := s.ConfirmCutover(inInbox(december, on(2, 10, 23), on(3, 10, 22), on(4, 11, 25)), nil)
	if err == nil || !strings.Contains(err.Error(), "2 rows") {
		t.Errorf("%v", err)
	}
	if n := count(t, s, "cutover"); n != 0 {
		t.Error("something is confirmed")
	}
}

func TestFilesThatDoNotFitTheMigration(t *testing.T) {
	s := open(t, t.TempDir(), migrationConfig(t))
	confirm(t, s)
	assets := []pluginkit.AssetClassTotal{{Line: 2, Date: pluginkit.Date{Year: 2026, Month: 11, Day: 30}, Class: "fund", AmountJPY: 1}}
	noDate := []pluginkit.AssetClassTotal{{Line: 2, Class: "fund", AmountJPY: 1}}
	fromME := on(2, 11, 10)
	fromME.AccountRef = "ME A"
	broken := func(pluginkit.Period) (*MEFile, error) { return nil, errors.New("broken") }
	for name, f := range map[string]ImportFile{
		"asset totals from a card":  {PluginID: "test", Result: &pluginkit.Result{Assets: assets}},
		"asset totals without date": {PluginID: "mf_me", Result: &pluginkit.Result{Assets: noDate}},
		"ME rows without a period":  {PluginID: "mf_me", Result: &pluginkit.Result{Transactions: []pluginkit.Transaction{fromME}}},
		"broken file in the inbox":  {PluginID: "test", InInbox: broken, Result: &pluginkit.Result{Transactions: []pluginkit.Transaction{on(2, 11, 26)}}},
		"no ME file any more":       {PluginID: "test", Result: &pluginkit.Result{Transactions: []pluginkit.Transaction{on(2, 11, 26)}}},
	} {
		f.Name, f.SHA256 = name, name
		if _, err := s.Import(f, func() error { return nil }); !errors.As(err, &Refusal{}) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := count(t, s, "import_batches"); n != 0 {
		t.Errorf("%d files are recorded", n)
	}
}

// Files that overlap, or one inside another, make no gap.
func TestOverlappingCoverage(t *testing.T) {
	s := open(t, t.TempDir(), migrationConfig(t))
	confirm(t, s)
	days := func(from, to int) *pluginkit.DateRange {
		start := pluginkit.Date{Year: 2026, Month: 11, Day: 1}
		return &pluginkit.DateRange{From: start.AddDays(from - 1), To: start.AddDays(to - 1)}
	}
	for i, c := range []struct {
		covered *pluginkit.DateRange
		gaps    string
	}{
		{days(20, 40), "[]"}, {days(26, 27), "[]"}, {days(38, 45), "[]"}, {days(47, 48), "[{a {2026-12-16 2026-12-16}}]"},
	} {
		res, err := loadCard(s, fmt.Sprint(i), c.covered, on(2+i, 11, 27))
		if got := fmt.Sprint(res.Gaps); err != nil || got != c.gaps || len(res.Unchecked) != 0 {
			t.Errorf("file %d: %s, unchecked %q, %v, want %s", i, got, res.Unchecked, err, c.gaps)
		}
	}
}

// Also after the confirmation, every ME file is checked against the ME periods.
func TestMEPeriodIsCheckedAfterTheConfirmation(t *testing.T) {
	s := open(t, t.TempDir(), migrationConfig(t))
	confirm(t, s)
	outside := on(2, 10, 23) // the first day of 2026-11
	outside.AccountRef = "ME A"
	_, err := s.Import(ImportFile{PluginID: "mf_me", Name: "october", SHA256: "october", InInbox: inInbox(december),
		Result: &pluginkit.Result{Transactions: []pluginkit.Transaction{outside}, SourcePeriod: &pluginkit.Period{Year: 2026, Month: 10}},
	}, func() error { return nil })
	if !errors.As(err, &Refusal{}) || !strings.Contains(err.Error(), "1 rows") {
		t.Errorf("%v", err)
	}
}

// Rows that the cutover skips still show which days a file has.
func TestSkippedRowsCountForGaps(t *testing.T) {
	covered := &pluginkit.DateRange{From: pluginkit.Date{Year: 2026, Month: 11, Day: 20}, To: pluginkit.Date{Year: 2026, Month: 11, Day: 27}}
	for name, c := range map[string]struct {
		covered *pluginkit.DateRange
		rows    []pluginkit.Transaction
	}{
		"no row after the cutover":     {covered, []pluginkit.Transaction{on(2, 11, 21)}},
		"does not say, starts earlier": {nil, []pluginkit.Transaction{on(2, 11, 23), on(3, 11, 28)}},
	} {
		s := open(t, t.TempDir(), migrationConfig(t))
		confirm(t, s)
		if _, err := loadCard(s, "1", c.covered, c.rows...); err != nil {
			t.Fatal(err)
		}
		next := &pluginkit.DateRange{From: pluginkit.Date{Year: 2026, Month: 11, Day: 28}, To: pluginkit.Date{Year: 2026, Month: 11, Day: 30}}
		if c.covered == nil {
			next = nil
		}
		res, err := loadCard(s, "2", next, on(2, 11, 29))
		if err != nil || len(res.Gaps) != 0 {
			t.Errorf("%s: %v, %v", name, res.Gaps, err)
		}
	}
}

// The stored cutover date is the border between the ME periods on both sides, also
// if the holiday calendar of a newer kv has another one.
func TestNewCalendarAndRowsAtTheBorder(t *testing.T) {
	november, december11 := pluginkit.Period{Year: 2026, Month: 11}, pluginkit.Period{Year: 2026, Month: 12}
	for _, c := range []struct {
		border, day int
		label       pluginkit.Period
	}{{24, 23, november}, {24, 24, december11}, {25, 24, november}, {25, 25, december11}, {26, 25, november}, {26, 26, december11}} {
		cutover := &Cutover{Label: november, Date: pluginkit.Date{Year: 2026, Month: 11, Day: c.border}}
		for _, p := range []pluginkit.Period{november, december11} {
			in, err := inMEPeriod(migrationConfig(t).Migration, cutover, p, pluginkit.Date{Year: 2026, Month: 11, Day: c.day})
			if err != nil || in != (p == c.label) {
				t.Errorf("border %d, day %d, period %s: %t, %v", c.border, c.day, p, in, err)
			}
		}
	}
}
