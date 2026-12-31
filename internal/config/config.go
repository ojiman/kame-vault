// Package config reads kv.json from the data folder (design §9). It never
// writes it.
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/ojiman/kame-vault/internal/money"
	"github.com/ojiman/kame-vault/internal/period"
	"github.com/ojiman/kame-vault/pluginkit"
)

// FileName is the name of the settings file in the data folder.
const FileName = "kv.json"

// Config is a valid kv.json.
type Config struct {
	Accounts    []Account
	AccountRefs []AccountRef
	Period      period.Rule
	Migration   Migration
	Categories  Categories
	Check       Check
	Fingerprint string // changes with every change of the file

	path string // empty if it was not read from a file
}

// Account is one account of the user.
type Account struct {
	ID          string `json:"id"` // chosen by the user, never shown to an AI
	Name        string `json:"name"`
	Institution string `json:"institution"`
	Kind        string `json:"kind"`
	Currency    string `json:"currency"`
	TaxWrapper  string `json:"tax_wrapper"` // empty if none
	OpenedAt    string `json:"opened_at"`   // YYYY-MM-DD, or empty if not known
	ClosedAt    string `json:"closed_at"`   // YYYY-MM-DD, or empty if open
	IsLiability bool   `json:"is_liability"`
}

// Migration is about the move from Money Forward ME (design §6.7).
type Migration struct {
	MEPeriod *period.Rule // the period rule that the user had in ME; nil if not set
	StartDay int          // MEPeriod as it is in kv.json
	Shift    string
	Cutover  *pluginkit.Period // the last ME period that is used; nil if not set
}

// CutoverDate is the first day of the new sources: the start of the next ME period.
func (m Migration) CutoverDate() (pluginkit.Date, error) {
	return m.MEPeriod.Start(m.Cutover.Next())
}

// Check says which spending the user wants to check (design §6.9).
type Check struct {
	From        *pluginkit.Date // nil = the cutover date, if there is one
	LargeAmount int64           // yen
}

// HasCheckDate says if it is known from when on the user wants to check spending.
func (c *Config) HasCheckDate() bool { return c.Check.From != nil || c.Migration.Cutover != nil }

// AccountRef says which account a plugin means by a name in its files.
type AccountRef struct {
	Plugin  string `json:"plugin"`
	Ref     string `json:"ref"`
	Account string `json:"account"`
}

var (
	kinds = []string{"bank", "card", "securities", "pension", "crypto",
		"points", "emoney", "cash", "real_estate", "loan"}
	taxWrappers = []string{"", "nisa_growth", "nisa_tsumitate", "tokutei", "ippan", "dc"}
	shifts      = map[string]period.Shift{
		"none":                  period.ShiftNone,
		"previous_business_day": period.ShiftPreviousBusinessDay,
		"next_business_day":     period.ShiftNextBusinessDay,
	}
)

// Load reads and checks kv.json in dataDir. Unknown keys are an error, so that
// a typing mistake is not ignored. The error lists every problem that was found.
func Load(dataDir string) (*Config, error) {
	path := filepath.Join(dataDir, FileName)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the settings: %w", err)
	}
	cfg, err := parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", FileName, err)
	}
	cfg.path = path
	return cfg, nil
}

// CheckCurrent fails if the file has changed since Load.
func (c *Config) CheckCurrent() error {
	if c.path == "" {
		return nil
	}
	data, err := os.ReadFile(c.path)
	if err != nil {
		return fmt.Errorf("cannot read the settings: %w", err)
	}
	if fingerprint(data) != c.Fingerprint {
		return fmt.Errorf("%s was changed just now; nothing was stored, please start kv again", FileName)
	}
	return nil
}

func fingerprint(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func parse(data []byte) (*Config, error) {
	var file struct {
		Accounts    []Account    `json:"accounts"`
		AccountRefs []AccountRef `json:"account_refs"`
		Period      struct {
			StartDay int    `json:"start_day"`
			Shift    string `json:"shift"`
		} `json:"period"`
		Migration struct {
			MEPeriod *struct {
				StartDay int    `json:"start_day"`
				Shift    string `json:"shift"`
			} `json:"me_period"`
			Cutover string `json:"cutover"`
		} `json:"migration"`
		Categories       []majorCategory              `json:"categories"`
		SourceCategories map[string]map[string]string `json:"source_categories"`
		CategoryChanges  map[string]string            `json:"category_changes"`
		Check            struct {
			From        *string `json:"from"`
			LargeAmount *int64  `json:"large_amount"`
		} `json:"check"`
	}
	file.Period.StartDay, file.Period.Shift = 1, "none"

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("there is more text after the end of the settings")
	}

	var errs []error
	problem := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	ids := map[string]bool{}
	for i, a := range file.Accounts {
		where := fmt.Sprintf("account %d (%q)", i+1, a.ID)
		switch {
		case a.ID == "":
			problem("%s: id is missing", where)
		case ids[a.ID]:
			problem("%s: another account has the same id", where)
		}
		ids[a.ID] = true
		if a.Name == "" {
			problem("%s: name is missing", where)
		}
		if !slices.Contains(kinds, a.Kind) {
			problem("%s: unknown kind %q", where, a.Kind)
		}
		if _, err := money.MinorDigits(a.Currency); err != nil {
			problem("%s: %w", where, err)
		}
		if !slices.Contains(taxWrappers, a.TaxWrapper) {
			problem("%s: unknown tax_wrapper %q", where, a.TaxWrapper)
		}
		for key, date := range map[string]string{"opened_at": a.OpenedAt, "closed_at": a.ClosedAt} {
			if _, err := pluginkit.ParseDate(date, "2006-01-02"); date != "" && err != nil {
				problem("%s: %s is not a date in the form YYYY-MM-DD", where, key)
			}
		}
		if a.OpenedAt != "" && a.ClosedAt != "" && a.ClosedAt < a.OpenedAt {
			problem("%s: closed_at is before opened_at", where)
		}
	}

	refs := map[[2]string]bool{}
	for i, r := range file.AccountRefs {
		where := fmt.Sprintf("account ref %d (%q)", i+1, r.Ref)
		if r.Plugin == "" || r.Ref == "" {
			problem("%s: plugin or ref is missing", where)
		}
		if !ids[r.Account] {
			problem("%s: there is no account %q", where, r.Account)
		}
		if refs[[2]string{r.Plugin, r.Ref}] {
			problem("%s: the same ref is there twice", where)
		}
		refs[[2]string{r.Plugin, r.Ref}] = true
	}

	shift, ok := shifts[file.Period.Shift]
	if !ok {
		problem("period: unknown shift %q", file.Period.Shift)
	}
	rule, err := period.NewRule(file.Period.StartDay, shift, period.DefaultCalendar())
	if err != nil {
		problem("period: %w", err)
	}
	var migration Migration
	if me := file.Migration.MEPeriod; me != nil {
		shift, ok := shifts[me.Shift]
		if !ok {
			problem("migration.me_period: unknown shift %q", me.Shift)
		}
		rule, err := period.NewRule(me.StartDay, shift, period.DefaultCalendar())
		if err != nil {
			problem("migration.me_period: %w", err)
		}
		migration = Migration{MEPeriod: &rule, StartDay: me.StartDay, Shift: me.Shift}
	}
	if file.Migration.Cutover != "" {
		label, err := pluginkit.ParsePeriod(file.Migration.Cutover)
		switch {
		case err != nil:
			problem("migration.cutover: not a period in the form YYYY-MM")
		case migration.MEPeriod == nil:
			problem("migration.cutover needs migration.me_period")
		default:
			migration.Cutover = &label
		}
	}
	if len(errs) == 0 && migration.Cutover != nil {
		if _, err := migration.CutoverDate(); err != nil {
			problem("migration.cutover: %w", err)
		}
	}
	check := Check{LargeAmount: 10000}
	if from := file.Check.From; from != nil {
		date, err := pluginkit.ParseDate(*from, "2006-01-02")
		if err != nil {
			problem("check.from is not a date in the form YYYY-MM-DD")
		}
		check.From = &date
	}
	if n := file.Check.LargeAmount; n != nil {
		if *n < 1 {
			problem("check.large_amount must be 1 or more")
		}
		check.LargeAmount = *n
	}
	categories, err := newCategories(file.Categories, file.SourceCategories, file.CategoryChanges)
	if err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return &Config{Accounts: file.Accounts, AccountRefs: file.AccountRefs, Period: rule,
		Migration: migration, Categories: categories, Check: check, Fingerprint: fingerprint(data)}, nil
}
