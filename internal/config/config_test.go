package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/pluginkit"
)

const account = `{"id": "a", "name": "Example Bank", "kind": "bank", "currency": "JPY"}`

func TestDefaults(t *testing.T) {
	cfg, err := parse([]byte(`{"accounts": [` + account + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	// Without period settings, a period is a calendar month.
	p, err := cfg.Period.Of(pluginkit.Date{Year: 2026, Month: 11, Day: 30})
	if err != nil || p.String() != "2026-11" {
		t.Errorf("period %v, %v", p, err)
	}
}

func TestProblems(t *testing.T) {
	with := func(more string) string {
		return `{"accounts": [` + strings.Replace(account, "}", ", "+more+"}", 1) + `]}`
	}
	for name, c := range map[string]struct{ text, want string }{
		"text after the end": {`{} {}`, "after the end"},
		"no name":            {`{"accounts": [{"id": "a", "kind": "bank", "currency": "JPY"}]}`, "name is missing"},
		"no currency":        {`{"accounts": [{"id": "a", "name": "A", "kind": "bank"}]}`, "currency"},
		"tax wrapper":        {with(`"tax_wrapper": "isa"`), "tax_wrapper"},
		"not a date":         {with(`"opened_at": "2026/11/01"`), "opened_at"},
		"closed too early":   {with(`"opened_at": "2026-11-02", "closed_at": "2026-11-01"`), "before opened_at"},
		"ref without plugin": {`{"accounts": [` + account + `], "account_refs": [{"ref": "R", "account": "a"}]}`, "plugin or ref"},
		"start day 0":        {`{"period": {"start_day": 0}}`, "start day"},
		"ME start day":       {`{"migration": {"me_period": {"shift": "none"}}}`, "start day"},
		"ME shift":           {`{"migration": {"me_period": {"start_day": 25}}}`, "shift"},
		"cutover alone":      {`{"migration": {"cutover": "2026-11"}}`, "me_period"},
		"cutover is a day":   {`{"migration": {"me_period": {"start_day": 25, "shift": "none"}, "cutover": "2026-11-25"}}`, "YYYY-MM"},
		"cutover too late":   {`{"migration": {"me_period": {"start_day": 25, "shift": "none"}, "cutover": "2099-11"}}`, "calendar"},
	} {
		if _, err := parse([]byte(c.text)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// All problems are shown at once, so the user fixes the file in one go.
func TestAllProblemsAtOnce(t *testing.T) {
	dir := t.TempDir()
	text := `{"accounts": [{"id": "a", "name": "A", "kind": "boat", "currency": "JPY"}],
		"account_refs": [{"plugin": "p", "ref": "R", "account": "b"}]}`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), "boat") || !strings.Contains(err.Error(), `no account "b"`) {
		t.Errorf("%v", err)
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("a folder without kv.json was accepted")
	}
}
