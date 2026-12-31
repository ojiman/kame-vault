package m5page

import (
	"database/sql"
	"strconv"
	"strings"
	"time"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

var settingsTime = time.Date(2026, 12, 31, 3, 0, 0, 0, time.UTC)

// oldSettings is the kv.json that testdata/m4.sql was made with.
func oldSettings() object {
	return object{
		"accounts": []object{{"id": "card", "name": "Example Card", "kind": "card", "currency": "JPY"}},
		"account_refs": []object{{"plugin": "smbc_card", "ref": "vpass", "account": "card"},
			{"plugin": "mf_me", "ref": "Example Card", "account": "card"}},
		"period":            object{"start_day": 25, "shift": "previous_business_day"},
		"source_categories": object{"mf_me": object{"食費/カフェ": "食費/外食"}},
		"migration":         object{"cutover": "2026-11", "me_period": object{"start_day": 25, "shift": "previous_business_day"}},
	}
}

type table struct{ columns, rows []string }

// tables returns the rows of every table. With an earlier result, only its columns.
func (w *world) tables(before map[string]table) map[string]table {
	w.t.Helper()
	list := func(db *sql.DB, query string) (out []string, err error) {
		rows, err := db.Query(query)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, rows.Err()
	}
	all := map[string]table{}
	w.database(func(db *sql.DB) error {
		names, err := list(db, "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
		if err != nil {
			return err
		}
		for _, name := range names {
			x := table{columns: before[name].columns}
			if x.columns == nil {
				if x.columns, err = list(db, "SELECT name FROM pragma_table_info('"+name+"')"); err != nil {
					return err
				}
			}
			if x.rows, err = list(db, "SELECT json_array("+strings.Join(x.columns, ", ")+") FROM "+name+" ORDER BY 1"); err != nil {
				return err
			}
			all[name] = x
		}
		return nil
	})
	return all
}
