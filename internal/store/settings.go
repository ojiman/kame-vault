package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/ojiman/kame-vault/internal/config"
)

// migrationPlugin is the plugin whose rows come from the old app (design §6.7).
const migrationPlugin = "mf_me"

// takeOver copies the accounts and account refs from kv.json into the database,
// and calculates periods again if the period settings changed.
func takeOver(tx *sql.Tx, cfg *config.Config) error {
	// Another kv may have taken over a newer file since this one was read. Now
	// that tx has the write lock, no other kv can do that until it commits.
	if err := cfg.CheckCurrent(); err != nil {
		return err
	}
	type key struct{ plugin, ref string }
	now := map[key]string{}
	for _, r := range cfg.AccountRefs {
		now[key{r.Plugin, r.Ref}] = r.Account
	}
	type usedRef struct {
		key
		account string
	}
	rows, err := tx.Query("SELECT plugin_id, ref, account_id FROM account_refs WHERE used = 1 ORDER BY 1, 2")
	used, err := collect(rows, err, func(rows *sql.Rows) (r usedRef, err error) {
		return r, rows.Scan(&r.plugin, &r.ref, &r.account)
	})
	if err != nil {
		return err
	}
	var errs []error
	for _, u := range used {
		if now[u.key] != u.account {
			errs = append(errs, fmt.Errorf("%s: the ref %q of %s must stay at the account %q, because imported rows use it",
				config.FileName, u.ref, u.plugin, u.account))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	// An account with rows has a used ref, so it is still in kv.json here. If
	// not, the foreign keys stop the deletion.
	if _, err := tx.Exec("DELETE FROM account_refs WHERE used = 0"); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	keep := map[string]bool{}
	for _, a := range cfg.Accounts {
		keep[a.ID] = true
		_, err := tx.Exec(`INSERT INTO accounts (id, name, institution, kind, currency, tax_wrapper,
				opened_at, closed_at, is_liability)
			VALUES (?, ?, ?, ?, ?, nullif(?, ''), nullif(?, ''), nullif(?, ''), ?)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, institution = excluded.institution,
				kind = excluded.kind, currency = excluded.currency, tax_wrapper = excluded.tax_wrapper,
				opened_at = excluded.opened_at, closed_at = excluded.closed_at,
				is_liability = excluded.is_liability`,
			a.ID, a.Name, a.Institution, a.Kind, a.Currency, a.TaxWrapper, a.OpenedAt, a.ClosedAt, a.IsLiability)
		if err != nil {
			return fmt.Errorf("database: %w", err)
		}
	}
	for _, r := range cfg.AccountRefs {
		if _, err := tx.Exec("INSERT INTO account_refs (plugin_id, ref, account_id) VALUES (?, ?, ?) ON CONFLICT DO NOTHING",
			r.Plugin, r.Ref, r.Account); err != nil {
			return fmt.Errorf("database: %w", err)
		}
	}
	rows, err = tx.Query("SELECT id FROM accounts")
	ids, err := collect(rows, err, func(rows *sql.Rows) (id string, err error) { return id, rows.Scan(&id) })
	if err != nil {
		return err
	}
	for _, id := range ids {
		if keep[id] {
			continue
		}
		if _, err := tx.Exec("DELETE FROM accounts WHERE id = ?", id); err != nil {
			return fmt.Errorf("the account %q is not in %s any more, but has data: %w", id, config.FileName, err)
		}
	}
	if err := checkMigration(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO settings (id, fingerprint) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET fingerprint = excluded.fingerprint`, cfg.Fingerprint); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return updatePeriods(tx, cfg)
}

// checkMigration is the rule that always holds (design §6.7), as long as there is
// no cutover: an account with Money Forward ME history has rows from there only.
func checkMigration(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT DISTINCT account_id FROM transactions WHERE plugin_id <> ?1
		AND account_id IN (SELECT account_id FROM account_refs WHERE plugin_id = ?1) ORDER BY 1`, migrationPlugin)
	accounts, err := collect(rows, err, func(rows *sql.Rows) (id string, err error) { return id, rows.Scan(&id) })
	if err != nil {
		return err
	}
	if len(accounts) > 0 {
		return fmt.Errorf("the accounts %q have a %s ref and rows from another source, but no cutover is set: "+
			"the same purchases could come in twice", accounts, migrationPlugin)
	}
	return nil
}

func updatePeriods(tx *sql.Tx, cfg *config.Config) error {
	type day struct{ date, period string }
	rows, err := tx.Query("SELECT DISTINCT date, period FROM transactions")
	days, err := collect(rows, err, func(rows *sql.Rows) (d day, err error) { return d, rows.Scan(&d.date, &d.period) })
	if err != nil {
		return err
	}
	for _, d := range days {
		date, err := parseDate(d.date)
		if err != nil {
			return fmt.Errorf("database: %w", err)
		}
		p, err := cfg.Period.Of(date)
		if err != nil {
			return errors.New("a stored row is outside the holiday calendar")
		}
		if p.String() == d.period {
			continue
		}
		if _, err := tx.Exec("UPDATE transactions SET period = ? WHERE date = ?", p.String(), d.date); err != nil {
			return fmt.Errorf("database: %w", err)
		}
	}
	return nil
}
