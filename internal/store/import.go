package store

import (
	"cmp"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"

	"github.com/ojiman/kame-vault/internal/money"
	"github.com/ojiman/kame-vault/pluginkit"
)

// ImportFile is one file that a plugin has read.
type ImportFile struct {
	PluginID string
	FromBank bool      // the plugin is for banks
	Name     string    // without folder
	SHA256   string    // of its bytes, in hex
	Time     time.Time // when the file was last changed
	Result   *pluginkit.Result

	InInbox FindMEFile // may be nil: then the inbox has no ME files

	DryRun bool // count only
	Again  bool // also if the same file was imported before
}

// ImportResult counts the rows of an imported file. Every row, and every asset
// total, is in exactly one of Inserted, AlreadyStored, Different, and Skipped.
type ImportResult struct {
	AlreadyImported bool  // the same file was imported before; nothing else is set
	Batch           int64 // 0 after a dry run

	Inserted, AlreadyStored, Different int

	Skipped int // by the cutover

	Transfers      []Transaction // inserted rows that kv marked, because it remembers them as transfers
	OtherBalances  []int         // lines of balances where another file has another one
	NotConverted   int           // inserted rows without a yen amount
	DifferentLines []int         // sorted, every line once

	Gaps      []Gap    // days after the cutover that no file covers
	Unchecked []string // accounts where no file says which days it covers
}

// Refusal is the reason why a file cannot be imported as it is. It may name
// lines and account refs, but no amounts or descriptions.
type Refusal struct {
	Reason string
	Public string // the same without account refs and days, if Reason has some
}

func (r Refusal) Error() string { return r.Reason }

func refuse(format string, args ...any) error { return Refusal{Reason: fmt.Sprintf(format, args...)} }

// row is one new row with everything that is calculated from it.
type row struct {
	pluginkit.Transaction
	account  string
	migrated bool   // the account has ME history
	identity string // equal for rows that look the same (design §6.4)
	content  string // identity and flags: what two files can disagree about
}

// balance is a balance of the file with its account.
type balance struct {
	pluginkit.Balance
	account string
}

// Import stores the new rows of a file, or nothing at all. It calls beforeCommit
// when everything is ready; if that fails, nothing is stored. A file that cannot
// be imported gives a Refusal.
func (s *Store) Import(f ImportFile, beforeCommit func() error) (ImportResult, error) {
	var res ImportResult
	errDryRun := errors.New("dry run")
	err := s.inTxWithSettings(func(tx *sql.Tx) error {
		if !f.Again {
			var n int
			if err := tx.QueryRow("SELECT count(*) FROM import_batches WHERE file_key = ?", fileKey(f)).Scan(&n); err != nil {
				return fmt.Errorf("database: %w", err)
			}
			if n > 0 {
				res.AlreadyImported = true
				return nil
			}
		}
		rows, balances, err := prepare(tx, f)
		if err != nil {
			return err
		}
		keep, cutover, err := s.applyCutover(tx, f, rows)
		if err != nil {
			return err
		}
		if err := takeFinalList(tx, f, keep); err != nil {
			return err
		}
		if res, err = s.insertFile(tx, f, rows, keep); err != nil {
			return err
		}
		if res.OtherBalances, err = storeBalances(tx, res.Batch, balances); err != nil {
			return err
		}
		if res.Transfers, err = markedRows(tx, res.Batch, 0); err != nil {
			return err
		}
		if _, err := updateCategories(tx, s.categories, "import_batch_id = ?", res.Batch); err != nil {
			return err
		}
		if cutover != nil {
			if _, err := tx.Exec("UPDATE cutover SET used = 1"); err != nil {
				return fmt.Errorf("database: %w", err)
			}
			if f.PluginID != migrationPlugin {
				if res.Gaps, res.Unchecked, err = findGaps(tx, cutover.Date, rows); err != nil {
					return err
				}
			}
		}
		if err := checkMigration(tx, s.migration); err != nil {
			return err
		}
		if f.DryRun {
			res.Batch = 0
			return errDryRun
		}
		return beforeCommit()
	})
	if err != nil && err != errDryRun {
		return ImportResult{}, err
	}
	return res, nil
}

// fileKey is equal for two files that are "the same" (design §6.4): the plugin,
// the bytes, and what the plugin took from the file name.
func fileKey(f ImportFile) string {
	parts := []string{f.PluginID, f.SHA256, "", ""}
	if p := f.Result.SourcePeriod; p != nil {
		parts[2] = p.String()
	}
	if s := f.Result.Statement; s != nil { // files from before this existed keep their key
		parts[2] += fmt.Sprintf(" statement %s %t", s.Month, s.Final)
	}
	if c := f.Result.Coverage; c != nil {
		parts[3] = c.From.String() + " " + c.To.String()
	}
	var refs []string
	for _, t := range f.Result.Transactions {
		refs = append(refs, t.AccountRef)
	}
	for _, b := range f.Result.Balances {
		refs = append(refs, b.AccountRef+" balance "+b.Date.String())
	}
	slices.Sort(refs)
	return hash(append(parts, slices.Compact(refs)...)...)
}

// hash is a key for a list of texts. JSON keeps ("a", "bc") and ("ab", "c") apart.
func hash(parts ...string) string {
	data, err := json.Marshal(parts)
	if err != nil {
		panic(err) // not possible for texts
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// prepare finds the accounts of all rows and checks everything that can be wrong
// with a file before anything is written.
func prepare(tx *sql.Tx, f ImportFile) ([]row, []balance, error) {
	if len(f.Result.Assets) > 0 && f.PluginID != migrationPlugin {
		return nil, nil, refuse("only the migration can have asset totals")
	}
	type account struct {
		id       string
		migrated bool // has history from the old app
	}
	accounts := map[string]account{}
	dbRows, err := tx.Query(`SELECT ref, account_id, EXISTS (
			SELECT 1 FROM account_refs m WHERE m.plugin_id = ? AND m.account_id = r.account_id)
		FROM account_refs r WHERE plugin_id = ?`, migrationPlugin, f.PluginID)
	if _, err := collect(dbRows, err, func(rows *sql.Rows) (ref string, err error) {
		var a account
		err = rows.Scan(&ref, &a.id, &a.migrated)
		accounts[ref] = a
		return ref, err
	}); err != nil {
		return nil, nil, err
	}

	var unknown []string
	for _, t := range f.Result.Transactions {
		if _, ok := accounts[t.AccountRef]; !ok && !slices.Contains(unknown, t.AccountRef) {
			unknown = append(unknown, t.AccountRef)
		}
	}
	for _, b := range f.Result.Balances {
		if _, ok := accounts[b.AccountRef]; !ok && !slices.Contains(unknown, b.AccountRef) {
			unknown = append(unknown, b.AccountRef)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return nil, nil, Refusal{
			Reason: fmt.Sprintf("these accounts are not in kv.json (account_refs, plugin %q): %q", f.PluginID, unknown),
			Public: fmt.Sprintf("%d accounts are not in kv.json (account_refs, plugin %q)", len(unknown), f.PluginID),
		}
	}

	if err := checkIDs(tx, f); err != nil {
		return nil, nil, err
	}

	for _, a := range f.Result.Assets {
		if a.Date != a.Date.AddDays(0) {
			return nil, nil, refuse("line %d: there is no such date", a.Line)
		}
	}
	rows := make([]row, 0, len(f.Result.Transactions))
	lines := map[int]bool{}
	ids := map[string]string{}
	for _, t := range f.Result.Transactions {
		a := accounts[t.AccountRef]
		if t.Line < 1 || lines[t.Line] {
			return nil, nil, refuse("line %d: the plugin gave this line number to two rows, or it is not a line", t.Line)
		}
		lines[t.Line] = true
		if t.Date != t.Date.AddDays(0) {
			return nil, nil, refuse("line %d: there is no such date", t.Line)
		}
		if _, err := money.MinorDigits(t.Amount.Currency); err != nil {
			return nil, nil, refuse("line %d: kv does not know this currency", t.Line)
		}
		r := row{Transaction: t, account: a.id, migrated: a.migrated}
		r.identity = hash(a.id, t.Date.String(), t.Amount.Currency, fmt.Sprint(t.Amount.Minor), normalize(t.Description))
		r.content = r.identity + flags(t.Hints.IsTransfer, t.Hints.IncludeInTotals)
		if t.ExternalID != "" {
			if c, ok := ids[t.ExternalID]; ok && c != r.content {
				return nil, nil, refuse("line %d: another line has the same ID, but other contents", t.Line)
			}
			ids[t.ExternalID] = r.content
		}
		rows = append(rows, r)
	}
	slices.SortFunc(rows, func(a, b row) int { return cmp.Compare(a.Line, b.Line) })
	var balances []balance
	for _, b := range f.Result.Balances {
		if b.Date != b.Date.AddDays(0) || b.Rows < 1 {
			return nil, nil, refuse("line %d: the plugin gave a balance without a day or without rows", b.Line)
		}
		balances = append(balances, balance{b, accounts[b.AccountRef].id})
	}
	return rows, balances, nil
}

// checkIDs is the rule that a plugin gives every row an ID, or no row. Rows with
// and without an ID are never compared, so a mix could store one purchase twice.
func checkIDs(tx *sql.Tx, f ImportFile) error {
	var with, without bool // stored, or in this file
	err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM transactions WHERE plugin_id = ?1 AND external_id IS NOT NULL),
		EXISTS (SELECT 1 FROM transactions WHERE plugin_id = ?1 AND external_id IS NULL)`, f.PluginID).Scan(&with, &without)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	for _, t := range f.Result.Transactions {
		with = with || t.ExternalID != ""
		without = without || t.ExternalID == ""
		if with && without {
			return refuse("line %d: some rows from the plugin %q have an ID and some do not, "+
				"so kv cannot see which of them are the same", t.Line, f.PluginID)
		}
	}
	return nil
}

// flags is equal for rows that the file counts in the same way. A file that does
// not say it means: no transfer, in totals.
func flags(transfer, inTotals *bool) string {
	return fmt.Sprintf(" %t %t", transfer != nil && *transfer, inTotals == nil || *inTotals)
}

// normalize removes what does not matter in a description: spaces, and the
// difference between full-width and half-width characters. Nothing else.
func normalize(s string) string {
	var out []rune
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		folded := []rune(width.Fold.String(string(r)))
		// A half-width voiced mark is a character of its own: ｶ + ﾞ is ガ.
		if (r == 'ﾞ' || r == 'ﾟ') && len(out) > 0 {
			if joined := []rune(norm.NFC.String(string(out[len(out)-1]) + string(folded))); len(joined) == 1 {
				out[len(out)-1] = joined[0]
				continue
			}
		}
		out = append(out, folded...)
	}
	return string(out)
}

// insertFile records the file and its new rows. Only the rows in keep count; the
// cutover skipped the others.
func (s *Store) insertFile(tx *sql.Tx, f ImportFile, rows, keep []row) (ImportResult, error) {
	res := ImportResult{Skipped: len(rows) - len(keep)}
	var add, matched []row
	noID := map[string][]row{}
	seen := map[string]bool{}
	for _, r := range keep {
		if r.ExternalID == "" {
			noID[r.identity] = append(noID[r.identity], r)
			continue
		}
		stored, err := storedRows(tx, "plugin_id = ? AND external_id = ?", f.PluginID, r.ExternalID)
		if err != nil {
			return res, err
		}
		switch {
		case len(stored) == 0 && !seen[r.ExternalID]:
			add = append(add, r)
		case len(stored) == 0 || stored[0].content == r.content:
			res.AlreadyStored++
		default:
			res.DifferentLines = append(res.DifferentLines, r.Line)
		}
		seen[r.ExternalID] = true
	}
	for identity, group := range noID {
		stored, err := storedRows(tx, "identity_key = ? AND external_id IS NULL AND statement_month IS ?",
			identity, statementMonth(f))
		if err != nil {
			return res, err
		}
		same, different, missing := pair(group, stored)
		res.AlreadyStored += len(same)
		for _, r := range different {
			res.DifferentLines = append(res.DifferentLines, r.Line)
		}
		add = append(add, missing...)
		matched = append(append(matched, same...), different...)
	}
	res.Different = len(res.DifferentLines)
	res.Inserted = len(add)
	assets, err := newAssets(tx, f.Result.Assets, &res)
	if err != nil {
		return res, err
	}
	slices.Sort(res.DifferentLines)
	res.DifferentLines = slices.Compact(res.DifferentLines)
	slices.SortFunc(add, func(a, b row) int { return cmp.Compare(a.Line, b.Line) })

	// Before this file has a batch: which of its lines did it store or list earlier?
	listed, err := knownLines(tx, f)
	if err != nil {
		return res, err
	}
	sourcePeriod := sql.NullString{}
	if p := f.Result.SourcePeriod; p != nil {
		sourcePeriod = sql.NullString{String: p.String(), Valid: true}
	}
	if res.Batch, err = insertBatch(tx, f, sourcePeriod, res); err != nil {
		return res, err
	}
	if f.FromBank {
		if _, err := tx.Exec("INSERT INTO bank_batches (batch_id) VALUES (?)", res.Batch); err != nil {
			return res, fmt.Errorf("database: %w", err)
		}
	}
	for _, r := range add {
		converted, err := s.insertTransaction(tx, f.PluginID, res.Batch, sourcePeriod, r)
		if err != nil {
			return res, err
		}
		if !converted {
			res.NotConverted++
		}
	}
	for _, a := range assets {
		if _, err := tx.Exec(`INSERT INTO asset_class_snapshots (date, asset_class, amount_jpy, import_batch_id, source_line)
			VALUES (?, ?, ?, ?, ?)`, a.Date.String(), a.Class, a.AmountJPY, res.Batch, a.Line); err != nil {
			return res, fmt.Errorf("database: %w", err)
		}
	}
	for _, r := range matched {
		if listed[knownLine{r.Line, r.identity}] {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO matched_rows (batch_id, line, account_id, date, amount, currency,
				description, memo, source_category, source_is_transfer, source_in_totals, source_period, identity_key)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			res.Batch, r.Line, r.account, r.Date.String(), r.Amount.Minor, r.Amount.Currency, r.Description, r.Memo,
			r.Hints.Category, r.Hints.IsTransfer, r.Hints.IncludeInTotals, sourcePeriod, r.identity); err != nil {
			return res, fmt.Errorf("database: %w", err)
		}
	}
	return res, insertBatchAccounts(tx, f.PluginID, res.Batch, rows)
}

// newAssets returns the totals that are not stored yet, and counts all of them.
// There is one total for each day and class, and the first one stays.
func newAssets(tx *sql.Tx, assets []pluginkit.AssetClassTotal, res *ImportResult) ([]pluginkit.AssetClassTotal, error) {
	type key struct{ date, class string }
	known := map[key]int64{}
	rows, err := tx.Query("SELECT date, asset_class, amount_jpy FROM asset_class_snapshots")
	if _, err := collect(rows, err, func(rows *sql.Rows) (k key, err error) {
		var yen int64
		err = rows.Scan(&k.date, &k.class, &yen)
		known[k] = yen
		return k, err
	}); err != nil {
		return nil, err
	}
	var add []pluginkit.AssetClassTotal
	for _, a := range assets {
		k := key{a.Date.String(), a.Class}
		yen, ok := known[k]
		switch {
		case !ok:
			known[k] = a.AmountJPY
			add = append(add, a)
			res.Inserted++
		case yen == a.AmountJPY:
			res.AlreadyStored++
		default:
			res.Different++
			res.DifferentLines = append(res.DifferentLines, a.Line)
		}
	}
	return add, nil
}

// storedRow is what an import has to know about a stored row. The contents are as
// imported, so a change by the user is never a difference between files.
type storedRow struct{ content string }

func storedRows(tx *sql.Tx, where string, args ...any) ([]storedRow, error) {
	rows, err := tx.Query(`SELECT identity_key, source_is_transfer, source_in_totals
		FROM transactions WHERE `+where+` ORDER BY id`, args...)
	return collect(rows, err, func(rows *sql.Rows) (storedRow, error) {
		var identity string
		var transfer, inTotals *bool
		err := rows.Scan(&identity, &transfer, &inTotals)
		return storedRow{identity + flags(transfer, inTotals)}, err
	})
}

// pair decides which new rows are stored already (design §6.4). All rows have the
// same identity; the new ones are in the order of their lines, the stored ones in
// the order they were stored. Rows with the same flags belong together. What is
// left is paired in order: these files disagree. The rest is missing.
func pair(group []row, stored []storedRow) (same, different, missing []row) {
	stored = slices.Clone(stored)
	var rest []row
	for _, r := range group {
		if i := slices.IndexFunc(stored, func(s storedRow) bool { return s.content == r.content }); i >= 0 {
			stored = slices.Delete(stored, i, i+1)
			same = append(same, r)
		} else {
			rest = append(rest, r)
		}
	}
	n := min(len(rest), len(stored))
	return same, rest[:n], rest[n:]
}

type knownLine struct {
	line     int
	identity string
}

// knownLines returns the rows that the same bytes brought in earlier, stored or
// listed. They are not offered to the user a second time, also if a fixed plugin
// now gives other flags: one line is one purchase, so adding it would count it
// twice. The report still says that such a row is different.
func knownLines(tx *sql.Tx, f ImportFile) (map[knownLine]bool, error) {
	known := map[knownLine]bool{}
	rows, err := tx.Query(`
		WITH earlier AS (SELECT id FROM import_batches WHERE plugin_id = ? AND file_sha256 = ?
			AND statement_month IS ?)
		SELECT source_line, identity_key FROM transactions WHERE import_batch_id IN earlier
		UNION SELECT line, identity_key FROM matched_rows WHERE batch_id IN earlier`, f.PluginID, f.SHA256, statementMonth(f))
	_, err = collect(rows, err, func(rows *sql.Rows) (k knownLine, err error) {
		err = rows.Scan(&k.line, &k.identity)
		known[k] = true
		return k, err
	})
	return known, err
}

func insertBatch(tx *sql.Tx, f ImportFile, sourcePeriod sql.NullString, res ImportResult) (int64, error) {
	var from, to sql.NullString
	if c := f.Result.Coverage; c != nil {
		from = sql.NullString{String: c.From.String(), Valid: true}
		to = sql.NullString{String: c.To.String(), Valid: true}
	}
	var final *bool
	if s := f.Result.Statement; s != nil {
		final = &s.Final
	}
	r, err := tx.Exec(`INSERT INTO import_batches (plugin_id, file_name, file_sha256, file_key, file_time,
			source_period, coverage_from, coverage_to, statement_month, statement_final, imported_at,
			inserted, already_stored, different, skipped)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.PluginID, f.Name, f.SHA256, fileKey(f), timeText(f.Time), sourcePeriod, from, to,
		statementMonth(f), final, timeText(time.Now()),
		res.Inserted, res.AlreadyStored, res.Different, res.Skipped)
	if err != nil {
		return 0, fmt.Errorf("database: %w", err)
	}
	return r.LastInsertId()
}

func timeText(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// insertTransaction reports whether the amount is known in yen.
func (s *Store) insertTransaction(tx *sql.Tx, plugin string, batch int64, sourcePeriod sql.NullString, r row) (converted bool, err error) {
	p, err := s.rule.Of(r.Date)
	if err != nil {
		return false, refuse("line %d: the date is outside the holiday calendar", r.Line)
	}
	var yen *int64
	if r.Amount.Currency == "JPY" { // exchange rates come with the first plugin that needs them
		yen = &r.Amount.Minor
	}
	transfer := r.Hints.IsTransfer != nil && *r.Hints.IsTransfer
	inTotals := r.Hints.IncludeInTotals == nil || *r.Hints.IncludeInTotals
	_, err = tx.Exec(`INSERT INTO transactions (account_id, date, amount, currency, amount_jpy, description, memo,
			source_category, is_transfer, include_in_totals, source_is_transfer, source_in_totals, period,
			source_period, plugin_id, external_id, identity_key, import_batch_id, source_line, shop, statement_month)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, nullif(?, ''), ?, id, ?, ?, statement_month
		FROM import_batches WHERE id = ?`,
		r.account, r.Date.String(), r.Amount.Minor, r.Amount.Currency, yen, r.Description, r.Memo,
		r.Hints.Category, transfer, inTotals, r.Hints.IsTransfer, r.Hints.IncludeInTotals, p.String(),
		sourcePeriod, plugin, r.ExternalID, r.identity, r.Line, normalize(r.Description), batch)
	if err != nil {
		return false, fmt.Errorf("database: %w", err)
	}
	// Before the category, because a transfer gets none (design §6.8).
	return yen != nil, markLearned(tx, batch, r.Line)
}

// insertBatchAccounts marks the account refs as used, and records the first and
// last day of each account in the file.
func insertBatchAccounts(tx *sql.Tx, plugin string, batch int64, rows []row) error {
	type days struct{ first, last string }
	accounts := map[string]days{}
	refs := map[string]bool{}
	for _, r := range rows {
		date := r.Date.String()
		d, ok := accounts[r.account]
		if !ok || date < d.first {
			d.first = date
		}
		d.last = max(d.last, date)
		accounts[r.account] = d
		refs[r.AccountRef] = true
	}
	for ref := range refs {
		if _, err := tx.Exec("UPDATE account_refs SET used = 1 WHERE plugin_id = ? AND ref = ?", plugin, ref); err != nil {
			return fmt.Errorf("database: %w", err)
		}
	}
	for id, d := range accounts {
		if _, err := tx.Exec("INSERT INTO batch_accounts (batch_id, account_id, first_date, last_date) VALUES (?, ?, ?, ?)",
			batch, id, d.first, d.last); err != nil {
			return fmt.Errorf("database: %w", err)
		}
	}
	return nil
}
