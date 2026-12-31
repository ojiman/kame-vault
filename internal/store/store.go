// Package store keeps everything in one SQLite database in the data folder
// (design §6). It is the only package that contains SQL.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // the "sqlite" driver

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/period"
	"github.com/ojiman/kame-vault/pluginkit"
)

// FileName is the name of the database in the data folder.
const FileName = "kv.sqlite"

// Why a change of the user is refused.
var (
	ErrNoRow    = errors.New("there is no such transaction")
	ErrTransfer = errors.New("a transfer is in no total")
	ErrTooLate  = errors.New("something was changed since, so this cannot be taken back")
)

// Transaction is one stored transaction.
type Transaction struct {
	ID          int64
	Account     string // account ID from kv.json
	Date        pluginkit.Date
	Amount      pluginkit.Money
	AmountJPY   *int64 // nil when there is no exchange rate
	Description string
	Memo        string
	Period      pluginkit.Period

	// The current values, used by all totals.
	IsTransfer, IncludeInTotals bool
	// The same two as the file gave them; nil when the file does not say.
	SourceIsTransfer, SourceInTotals *bool

	Category   string // full name (design §6.10); empty if uncategorized
	CategoryBy string // "user", "source", "rule", "history", or empty (design §6.8)

	SourceCategory string
	SourcePeriod   string // the period label from the source, for ME rows only
	StatementMonth string // the payment month, for card rows only
	PluginID       string
	ExternalID     string
	Batch          int64
	Line           int
}

// Store is an open database.
type Store struct {
	dir  string
	db   *sql.DB
	rule period.Rule

	accounts    []config.Account
	migration   config.Migration
	check       config.Check
	categories  config.Categories
	fingerprint string // of the kv.json that the settings above come from
}

// Open opens the database in dataDir, or creates it, and takes over changed
// settings from cfg. It refuses settings that do not fit the stored rows.
func Open(dataDir string, cfg *config.Config) (*Store, error) {
	dir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, FileName)
	// SQLite gives its extra files the mode of the database, so set that first.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("cannot open the database: %w", err)
	}
	if err := errors.Join(f.Chmod(0o600), f.Close()); err != nil {
		return nil, fmt.Errorf("cannot open the database: %w", err)
	}

	// Every transaction takes the write lock when it begins. So what an import
	// has counted cannot change before it commits, also not by another process.
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: url.Values{
		"_txlock": {"immediate"},
		"_pragma": {"busy_timeout(10000)", "foreign_keys(1)", "journal_mode(WAL)", "synchronous(FULL)"},
	}.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("cannot open the database: %w", err)
	}
	db.SetMaxOpenConns(1)

	s := &Store{dir: dir, db: db, rule: cfg.Period, accounts: cfg.Accounts,
		migration: cfg.Migration, check: cfg.Check, categories: cfg.Categories, fingerprint: cfg.Fingerprint}
	err = s.inTx(func(tx *sql.Tx) error {
		if err := migrate(tx); err != nil {
			return err
		}
		return takeOver(tx, cfg)
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Dir returns the data folder.
func (s *Store) Dir() string { return s.dir }

// Accounts returns the accounts of the user in the order of kv.json.
func (s *Store) Accounts() []config.Account { return s.accounts }

// CategoryTree returns all categories, each major one before its minor ones.
func (s *Store) CategoryTree() []string { return s.categories.Tree }

// LargeAmount is from how many yen on spending is to check (design §6.9).
func (s *Store) LargeAmount() int64 { return s.check.LargeAmount }

// inTx runs f in one database transaction and commits it if f returns nil.
func (s *Store) inTx(f func(tx *sql.Tx) error) error { return s.inTxWith(nil, f) }

// read runs f at one point in time. It does not wait for another kv that writes.
func (s *Store) read(f func(tx *sql.Tx) error) error {
	return s.inTxWith(&sql.TxOptions{ReadOnly: true}, f)
}

func (s *Store) inTxWith(o *sql.TxOptions, f func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(context.Background(), o)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer tx.Rollback() // does nothing after a commit
	if err := f(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}

// inTxWithSettings is inTx for changes that depend on kv.json. Another kv can take
// over a changed file while this one runs.
func (s *Store) inTxWithSettings(f func(tx *sql.Tx) error) error {
	return s.inTx(func(tx *sql.Tx) error {
		var now string
		if err := tx.QueryRow("SELECT fingerprint FROM settings").Scan(&now); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		if now != s.fingerprint {
			return errors.New("kv.json was changed while kv was running; nothing was stored, please start kv again")
		}
		return f(tx)
	})
}

//go:embed schema/*.sql
var schemaFiles embed.FS

// migrate brings the database to the newest schema. File number n leads to
// user_version n.
func migrate(tx *sql.Tx) error {
	files, err := fs.Glob(schemaFiles, "schema/*.sql") // sorted by name
	if err != nil {
		return err
	}
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if version > len(files) {
		return errors.New("the database was made by a newer version of kv; use that version")
	}
	for i, name := range files[version:] {
		text, err := schemaFiles.ReadFile(name)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(text)); err != nil {
			return fmt.Errorf("database schema %s: %w", name, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", version+i+1)); err != nil {
			return fmt.Errorf("database: %w", err)
		}
	}
	return nil
}

// Transactions returns every stored transaction in the order it was stored.
func (s *Store) Transactions() ([]Transaction, error) { return transactions(s.db, "") }

// querier is a database or a transaction.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func transactions(db querier, where string, args ...any) ([]Transaction, error) {
	rows, err := db.Query(`SELECT id, account_id, date, amount, currency, amount_jpy,
		description, memo, period, is_transfer, include_in_totals, source_is_transfer,
		source_in_totals, source_category, coalesce(source_period, ''), plugin_id, coalesce(external_id, ''),
		import_batch_id, source_line, coalesce(category, ''), coalesce(category_by, ''), coalesce(statement_month, '') FROM transactions `+where+` ORDER BY id`, args...)
	return collect(rows, err, func(rows *sql.Rows) (t Transaction, err error) {
		var date, period string
		err = rows.Scan(&t.ID, &t.Account, &date, &t.Amount.Minor, &t.Amount.Currency, &t.AmountJPY,
			&t.Description, &t.Memo, &period, &t.IsTransfer, &t.IncludeInTotals, &t.SourceIsTransfer,
			&t.SourceInTotals, &t.SourceCategory, &t.SourcePeriod, &t.PluginID, &t.ExternalID, &t.Batch, &t.Line,
			&t.Category, &t.CategoryBy, &t.StatementMonth)
		if err != nil {
			return t, err
		}
		if t.Date, err = parseDate(date); err != nil {
			return t, err
		}
		t.Period, err = pluginkit.ParsePeriod(period)
		return t, err
	})
}

// AssetTotal is the total of one asset class on one day, from the migration.
type AssetTotal struct {
	Date      pluginkit.Date
	Class     string
	AmountJPY int64
}

// AssetTotals returns all stored asset totals by date and class.
func (s *Store) AssetTotals() ([]AssetTotal, error) { return assetTotals(s.db) }

func assetTotals(db querier) ([]AssetTotal, error) {
	rows, err := db.Query("SELECT date, asset_class, amount_jpy FROM asset_class_snapshots ORDER BY date, asset_class")
	return collect(rows, err, func(rows *sql.Rows) (a AssetTotal, err error) {
		var date string
		if err := rows.Scan(&date, &a.Class, &a.AmountJPY); err != nil {
			return a, err
		}
		a.Date, err = parseDate(date)
		return a, err
	})
}

// MEData is everything that came from ME.
type MEData struct {
	Cutover      *pluginkit.Period // the last ME period that is used, by kv.json; nil if not set
	Accounts     map[string]string // account ID by the account name in ME
	Transactions []Transaction
	Assets       []AssetTotal
}

// MEData reads all of it at one point in time, also while another kv imports.
func (s *Store) MEData() (MEData, error) {
	d := MEData{Cutover: s.migration.Cutover, Accounts: map[string]string{}}
	err := s.inTxWithSettings(func(tx *sql.Tx) error {
		rows, err := tx.Query("SELECT ref, account_id FROM account_refs WHERE plugin_id = ?", migrationPlugin)
		if _, err := collect(rows, err, func(rows *sql.Rows) (ref string, err error) {
			var account string
			err = rows.Scan(&ref, &account)
			d.Accounts[ref] = account
			return ref, err
		}); err != nil {
			return err
		}
		if d.Transactions, err = transactions(tx, "WHERE plugin_id = ?", migrationPlugin); err != nil {
			return err
		}
		d.Assets, err = assetTotals(tx)
		return err
	})
	return d, err
}

// SetIncludeInTotals is the user's decision to count a transaction or not. A transfer is in
// no total.
func (s *Store) SetIncludeInTotals(id int64, include bool) error {
	return s.inTxWithSettings(func(tx *sql.Tx) error {
		t, err := oneRow(tx, id)
		if err != nil {
			return err
		}
		if t.IsTransfer {
			return ErrTransfer
		}
		if _, err := tx.Exec("UPDATE transactions SET include_in_totals = ? WHERE id = ?", include, id); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		return nil
	})
}

func parseDate(s string) (pluginkit.Date, error) { return pluginkit.ParseDate(s, "2006-01-02") }

// collect reads all rows of a query. It takes the error of the query too.
func collect[T any](rows *sql.Rows, err error, scan func(*sql.Rows) (T, error)) ([]T, error) {
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("database: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	return out, nil
}
