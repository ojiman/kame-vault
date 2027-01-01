// Package pluginkit is the contract between kame-vault and its import plugins.
// A plugin reads one statement file and returns what it found. It never
// touches the database, the network, or other files.
package pluginkit

import (
	"fmt"
	"io"
	"time"
)

// Date is a calendar date with no time zone.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// AddDays returns the date n days later (n may be negative).
func (d Date) AddDays(n int) Date { return dateOf(d.time().AddDate(0, 0, n)) }

// Weekday returns the day of the week.
func (d Date) Weekday() time.Weekday { return d.time().Weekday() }

// Before reports whether d is earlier than e.
func (d Date) Before(e Date) bool { return d.time().Before(e.time()) }

// String formats the date as "2006-01-02".
func (d Date) String() string { return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day) }

func (d Date) time() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

func dateOf(t time.Time) Date { return Date{t.Year(), t.Month(), t.Day()} }

// Period is a closing-period label such as 2026-12.
type Period struct {
	Year  int
	Month time.Month
}

// ParsePeriod parses "YYYY-MM".
func ParsePeriod(s string) (Period, error) {
	t, err := time.ParseInLocation("2006-01", s, time.UTC)
	if err != nil {
		return Period{}, fmt.Errorf("not a period label in the form YYYY-MM")
	}
	return Period{t.Year(), t.Month()}, nil
}

// String formats the label as "YYYY-MM".
func (p Period) String() string { return fmt.Sprintf("%04d-%02d", p.Year, p.Month) }

// Next returns the following label.
func (p Period) Next() Period { return p.add(1) }

// Before reports whether p is earlier than q.
func (p Period) Before(q Period) bool {
	return p.Year < q.Year || p.Year == q.Year && p.Month < q.Month
}

// Prev returns the preceding label.
func (p Period) Prev() Period { return p.add(-1) }

func (p Period) add(months int) Period {
	t := time.Date(p.Year, p.Month+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	return Period{t.Year(), t.Month()}
}

// Money is an amount in the currency's minor unit (yen for JPY, cents for USD).
type Money struct {
	Minor    int64
	Currency string // ISO 4217 code
}

// Kind says what sort of institution a plugin reads.
type Kind int

const (
	KindBank Kind = iota
	KindCard
	KindSecurities
	KindMigration
)

// Info describes a plugin.
type Info struct {
	ID          string
	Name        string
	Kind        Kind
	Description string
}

// Hints are optional suggestions from the file. The app may ignore them.
type Hints struct {
	Category        string
	IsTransfer      *bool
	IncludeInTotals *bool
}

// Transaction is one row of a statement.
type Transaction struct {
	Line        int // line in the file where the row starts, from 1; different for every row
	AccountRef  string
	Date        Date
	Amount      Money
	Description string
	Memo        string
	ExternalID  string // a stable ID from the file; a plugin gives one to every row, or to none
	Hints       Hints
}

// AssetClassTotal is a total for one asset class on one day, in yen.
type AssetClassTotal struct {
	Line      int
	Date      Date
	Class     string
	AmountJPY int64
}

// Balance is what a bank account had after the last row of a day in the file. The day
// has to start at its first row (design §6.6).
type Balance struct {
	Line       int // of the row that the balance is from
	AccountRef string
	Date       Date
	Amount     Money
	Rows       int // how many rows the account has on that day in this file
}

// Warning is something the plugin noticed but could still read.
type Warning struct {
	Line    int
	Message string
}

// DateRange is an inclusive range of dates.
type DateRange struct{ From, To Date }

// Statement says which charges are in a card file (design §6.4).
type Statement struct {
	Month Period // the payment month
	Final bool   // the charges cannot change any more
}

// Result is everything a plugin read from one file.
// Holdings (design §5.2) are added when a plugin needs them.
type Result struct {
	Transactions []Transaction
	Balances     []Balance // banks: at most one for each account and day
	Assets       []AssetClassTotal
	SourcePeriod *Period
	Coverage     *DateRange
	Statement    *Statement // cards only
	Warnings     []Warning
}

// Plugin reads one kind of statement file.
type Plugin interface {
	Info() Info
	Detect(fileName string, head []byte) bool
	Parse(r io.Reader, fileName string) (*Result, error)
}
