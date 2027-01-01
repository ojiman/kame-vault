package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/pluginkit"
)

// migrationPlugin is the plugin whose rows come from the old app (design §6.7).
const migrationPlugin = "mf_me"

// mustConfirm is the reason to refuse a file that needs the cutover.
const mustConfirm = "the migration cutover is not confirmed, or something changed since then: " +
	"run kv migrate confirm, then import this file again"

// MEFile is one Money Forward ME file with the transactions of one period.
type MEFile struct {
	Name   string // without folder
	SHA256 string
	Time   time.Time // when it was last changed

	Result *pluginkit.Result // nil if only the database knows the file
}

// FindMEFile looks for the file of a period in the inbox. It returns nil if there
// is none.
type FindMEFile func(pluginkit.Period) (*MEFile, error)

// ReadMEFile reads a file from the archive.
type ReadMEFile func(MEFile) (*pluginkit.Result, error)

// Cutover is the confirmed change from ME to the new sources.
type Cutover struct {
	Label pluginkit.Period // the last ME period that is used
	Date  pluginkit.Date   // the first day of the new sources

	sha256 string // of the ME file of that period
	used   bool   // an import has applied it, so it is locked
}

// confirmedCutover returns what the user confirmed, or nil if there is nothing or
// kv.json says something else now. A locked cutover cannot be changed in kv.json.
func confirmedCutover(tx *sql.Tx, m config.Migration) (*Cutover, error) {
	var c Cutover
	var label, shift, date string
	var startDay int
	err := tx.QueryRow("SELECT label, start_day, shift, date, file_sha256, used FROM cutover").
		Scan(&label, &startDay, &shift, &date, &c.sha256, &c.used)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if c.Label, err = pluginkit.ParsePeriod(label); err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if c.Date, err = parseDate(date); err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	same := m.Cutover != nil && *m.Cutover == c.Label && m.StartDay == startDay && m.Shift == shift
	if c.used {
		if !same {
			return nil, fmt.Errorf("%s: the migration must stay at cutover %q, me_period start_day %d, shift %q, "+
				"because imported files were filtered with it; to change it, start again with an empty data folder",
				config.FileName, label, startDay, shift)
		}
		return &c, nil // also if a newer holiday calendar would give another day
	}
	if !same {
		return nil, nil
	}
	now, err := m.CutoverDate()
	if err != nil {
		return nil, err
	}
	if now != c.Date {
		return nil, nil
	}
	return &c, nil
}

// checkMigration is the rule that always holds (design §6.7): an account with ME
// history has rows from ME before the cutover, and from other sources after it.
// Without a confirmed cutover it has rows from ME only.
func checkMigration(tx *sql.Tx, m config.Migration) error {
	c, err := confirmedCutover(tx, m)
	if err != nil {
		return err
	}
	date := "9999-99-99" // later than every date
	if c != nil {
		date = c.Date.String()
	}
	rows, err := tx.Query(`SELECT DISTINCT account_id FROM transactions
		WHERE account_id IN (SELECT account_id FROM account_refs WHERE plugin_id = ?1)
		AND (plugin_id = ?1) <> (date < ?2) ORDER BY 1`, migrationPlugin, date)
	accounts, err := collect(rows, err, func(rows *sql.Rows) (id string, err error) { return id, rows.Scan(&id) })
	if err != nil {
		return err
	}
	switch {
	case len(accounts) == 0:
		return nil
	case c == nil:
		return fmt.Errorf("the accounts %q have a %s ref and rows from another source, but no confirmed cutover: "+
			"the same purchases could come in twice; set and confirm the cutover before you add the ref", accounts, migrationPlugin)
	}
	return fmt.Errorf("the accounts %q have rows from %s on or after %s, or rows from another source before it: "+
		"the same purchases could come in twice", accounts, migrationPlugin, date)
}

// applyCutover checks if a file can come in now, and returns the rows that count.
// The cutover is nil if the file does not need one.
func (s *Store) applyCutover(tx *sql.Tx, f ImportFile, rows []row) ([]row, *Cutover, error) {
	period := f.Result.SourcePeriod
	fromME := f.PluginID == migrationPlugin
	if fromME && period == nil {
		if len(rows) > 0 {
			return nil, nil, refuse("the file does not say which ME period it is")
		}
		return rows, nil, nil // asset totals belong to no account
	}
	first := slices.IndexFunc(rows, func(r row) bool { return r.migrated })
	if !fromME && first < 0 {
		return rows, nil, nil
	}
	if s.migration.Cutover == nil {
		if fromME {
			return rows, nil, checkMEPeriod(s.migration, nil, *period, rows)
		}
		return nil, nil, refuse("line %d: this account has a %s ref, but no cutover is set: "+
			"the same purchases could come in twice", rows[first].Line, migrationPlugin)
	}

	c, err := confirmedCutover(tx, s.migration)
	if err != nil {
		return nil, nil, err
	}
	if c == nil {
		return nil, nil, refuse(mustConfirm)
	}
	file, err := findMEFile(tx, c.Label, f.InInbox)
	if err != nil {
		return nil, nil, err
	}
	if file == nil || file.SHA256 != c.sha256 || fromME && *period == c.Label && f.SHA256 != c.sha256 {
		return nil, nil, refuse(mustConfirm)
	}
	// The time of an imported file does not count: the same bytes may have been
	// exported again later, and that is what the user confirmed.
	if file.Result != nil && tooEarly(file.Time, c.Date) || fromME && *period == c.Label && tooEarly(f.Time, c.Date) {
		return nil, nil, Refusal{
			Reason: fmt.Sprintf(exportedTooEarly, file.Name, c.Date),
			Public: fmt.Sprintf(exportedTooEarly, "the ME file of the cutover period", "the cutover date"),
		}
	}
	if fromME {
		if err := checkMEPeriod(s.migration, c, *period, rows); err != nil {
			return nil, nil, err
		}
	}
	keep := make([]row, 0, len(rows))
	for _, r := range rows {
		switch {
		case fromME && c.Label.Before(*period):
		case !fromME && r.migrated && r.Date.Before(c.Date):
		default:
			keep = append(keep, r)
		}
	}
	return keep, c, nil
}

// checkMEPeriod checks that the rows are inside the ME period of their file. If
// not, the ME period rule in kv.json is not the one from ME.
func checkMEPeriod(m config.Migration, c *Cutover, p pluginkit.Period, rows []row) error {
	if m.MEPeriod == nil {
		return refuse("set migration.me_period in %s first: the period settings that you had in ME", config.FileName)
	}
	outside := 0
	for _, r := range rows {
		in, err := inMEPeriod(m, c, p, r.Date)
		if err != nil {
			return refuse("line %d: the date is outside the holiday calendar", r.Line)
		}
		if !in {
			outside++
		}
	}
	if outside > 0 {
		return refuse("%d rows are outside the ME period %s; is migration.me_period in %s the same as in ME?",
			outside, p, config.FileName)
	}
	return nil
}

// inMEPeriod reports whether a date is in an ME period. The date of a cutover is
// the border between two periods, also if a newer holiday calendar would move it.
func inMEPeriod(m config.Migration, c *Cutover, p pluginkit.Period, d pluginkit.Date) (bool, error) {
	got, err := m.MEPeriod.Of(d)
	if err != nil {
		return false, err
	}
	if c != nil && d.Before(c.Date) && c.Label.Before(got) {
		got = c.Label
	}
	if c != nil && !d.Before(c.Date) && !c.Label.Before(got) {
		got = c.Label.Next()
	}
	return got == p, nil
}

// The name of the file and the cutover date.
const exportedTooEarly = "%s is from before %v, so its last days are missing: export it from ME again and put it in the inbox"

// tooEarly reports whether a file is older than the first day of the new sources.
// Dates in ME are Japanese dates.
func tooEarly(t time.Time, cutover pluginkit.Date) bool {
	return t.Before(time.Date(cutover.Year, cutover.Month, cutover.Day, 0, 0, 0, 0, japan))
}

// findMEFile returns the file in the inbox, or else the one imported last for the
// period, or nil.
func findMEFile(tx *sql.Tx, p pluginkit.Period, inInbox FindMEFile) (*MEFile, error) {
	if inInbox != nil {
		f, err := inInbox(p)
		if err != nil {
			return nil, Refusal{Reason: err.Error(), Public: "kv cannot read an ME file in the inbox; it could be the one of the cutover period"}
		}
		if f != nil {
			return f, nil
		}
	}
	var f MEFile
	var changed string
	err := tx.QueryRow(`SELECT file_name, file_sha256, file_time FROM import_batches
		WHERE plugin_id = ? AND source_period = ? ORDER BY id DESC LIMIT 1`, migrationPlugin, p.String()).
		Scan(&f.Name, &f.SHA256, &changed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err == nil {
		f.Time, err = time.Parse(time.RFC3339, changed)
	}
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	return &f, nil
}

var japan = time.FixedZone("JST", 9*60*60)

// ConfirmCutover records that the ME file of the cutover period is complete, and
// returns the cutover and the name of the file.
func (s *Store) ConfirmCutover(inInbox FindMEFile, archived ReadMEFile) (Cutover, string, error) {
	var c Cutover
	var file *MEFile
	err := s.inTxWithSettings(func(tx *sql.Tx) error {
		m := s.migration
		if m.Cutover == nil {
			return fmt.Errorf("set migration.cutover in %s first", config.FileName)
		}
		old, err := confirmedCutover(tx, m)
		if err != nil {
			return err
		}
		c = Cutover{Label: *m.Cutover}
		if old != nil {
			c.Date = old.Date
		} else if c.Date, err = m.CutoverDate(); err != nil {
			return err
		}
		if file, err = findMEFile(tx, c.Label, inInbox); err != nil {
			return err
		}
		if file == nil {
			return fmt.Errorf("there is no ME file for %s: put it in the inbox first", c.Label)
		}
		if tooEarly(file.Time, c.Date) {
			return fmt.Errorf(exportedTooEarly, file.Name, c.Date)
		}
		// The rows of an imported file can differ from the stored ones, so read it too.
		if file.Result == nil {
			if file.Result, err = archived(*file); err != nil {
				return err
			}
		}
		outside := 0
		for _, t := range file.Result.Transactions {
			if in, err := inMEPeriod(m, &c, c.Label, t.Date); err != nil || !in {
				outside++
			}
		}
		if outside > 0 {
			return fmt.Errorf("%d rows of %s are outside the ME period %s; is migration.me_period in %s the same as in ME?",
				outside, file.Name, c.Label, config.FileName)
		}
		if old == nil || !old.used { // else the rows were checked when they came in
			if err := checkStoredME(tx, m); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO cutover (id, label, start_day, shift, date, file_sha256, confirmed_at)
			VALUES (1, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET label = excluded.label, start_day = excluded.start_day,
				shift = excluded.shift, date = excluded.date, file_sha256 = excluded.file_sha256,
				confirmed_at = excluded.confirmed_at`,
			c.Label.String(), m.StartDay, m.Shift, c.Date.String(), file.SHA256, timeText(time.Now())); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		return checkMigration(tx, m)
	})
	if err != nil {
		return Cutover{}, "", err
	}
	return c, file.Name, nil
}

// checkStoredME checks that all stored ME rows fit the settings. They came in
// before there was a cutover, and maybe with another ME period rule.
func checkStoredME(tx *sql.Tx, m config.Migration) error {
	type day struct{ date, period string }
	rows, err := tx.Query("SELECT date, source_period FROM transactions WHERE plugin_id = ?", migrationPlugin)
	days, err := collect(rows, err, func(rows *sql.Rows) (d day, err error) { return d, rows.Scan(&d.date, &d.period) })
	if err != nil {
		return err
	}
	var late, outside int
	for _, d := range days {
		date, err1 := parseDate(d.date)
		p, err2 := pluginkit.ParsePeriod(d.period)
		if err := errors.Join(err1, err2); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		if m.Cutover.Before(p) {
			late++
		} else if got, err := m.MEPeriod.Of(date); err != nil || got != p {
			outside++
		}
	}
	if late+outside > 0 {
		return fmt.Errorf("%d stored ME rows are from periods after %s, and %d are outside their ME period: "+
			"correct the migration settings in %s, or start again with an empty data folder",
			late, m.Cutover, outside, config.FileName)
	}
	return nil
}

// Gap is a range of days without data.
type Gap struct {
	Account string // account ID
	Days    pluginkit.DateRange
}

// findGaps looks for days after the cutover that no file covers, in the ME accounts
// of these rows. For the unchecked accounts, no file says which days it covers.
func findGaps(tx *sql.Tx, cutover pluginkit.Date, rows []row) (gaps []Gap, unchecked []string, err error) {
	var accounts []string
	for _, r := range rows {
		if r.migrated {
			accounts = append(accounts, r.account)
		}
	}
	slices.Sort(accounts)
	for _, account := range slices.Compact(accounts) {
		type span struct {
			pluginkit.DateRange
			covered bool // the file says so; if not, only its first and last row are known
		}
		// In the order of the first day, so one pass finds every gap.
		dbRows, err := tx.Query(`SELECT coalesce(b.coverage_from, a.first_date) AS first,
				coalesce(b.coverage_to, a.last_date), b.coverage_from IS NOT NULL
			FROM batch_accounts a JOIN import_batches b ON b.id = a.batch_id
			WHERE a.account_id = ? AND b.plugin_id <> ? ORDER BY first`, account, migrationPlugin)
		spans, err := collect(dbRows, err, func(rows *sql.Rows) (s span, err error) {
			var from, to string
			if err := rows.Scan(&from, &to, &s.covered); err != nil {
				return s, err
			}
			var err1, err2 error
			s.From, err1 = parseDate(from)
			s.To, err2 = parseDate(to)
			return s, errors.Join(err1, err2)
		})
		if err != nil {
			return nil, nil, err
		}
		checked := slices.ContainsFunc(spans, func(s span) bool { return s.covered })
		if !checked {
			unchecked = append(unchecked, account)
		}
		next := cutover // the first day that is not covered yet
		for _, s := range spans {
			if s.covered != checked || s.To.Before(next) {
				continue
			}
			if next.Before(s.From) {
				gaps = append(gaps, Gap{account, pluginkit.DateRange{From: next, To: s.From.AddDays(-1)}})
			}
			if !checked {
				break // what is missing after the first file is not known
			}
			next = s.To.AddDays(1)
		}
	}
	return gaps, unchecked, nil
}
