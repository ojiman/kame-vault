// Package pluginkit is the contract between kame-vault and its import plugins.
// A plugin reads one statement file and returns what it found. It never
// touches the database, the network, or other files.
package pluginkit

import (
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
func (d Date) AddDays(n int) Date { return Date{} }

// Weekday returns the day of the week.
func (d Date) Weekday() time.Weekday { return 0 }

// Before reports whether d is earlier than e.
func (d Date) Before(e Date) bool { return false }

// String formats the date as "2006-01-02".
func (d Date) String() string { return "" }

// Period is a closing-period label such as 2026-12.
type Period struct {
	Year  int
	Month time.Month
}

// ParsePeriod parses "YYYY-MM".
func ParsePeriod(s string) (Period, error) { return Period{}, errNotImplemented }

// String formats the label as "YYYY-MM".
func (p Period) String() string { return "" }

// Next returns the following label.
func (p Period) Next() Period { return Period{} }

// Prev returns the preceding label.
func (p Period) Prev() Period { return Period{} }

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
	Line        int // line in the file where the row starts, from 1
	AccountRef  string
	Date        Date
	Amount      Money
	Description string
	Memo        string
	ExternalID  string
	Hints       Hints
}

// AssetClassTotal is a total for one asset class on one day, in yen.
type AssetClassTotal struct {
	Line      int
	Date      Date
	Class     string
	AmountJPY int64
}

// Warning is something the plugin noticed but could still read.
type Warning struct {
	Line    int
	Message string
}

// DateRange is an inclusive range of dates.
type DateRange struct{ From, To Date }

// Result is everything a plugin read from one file.
// Balances and Holdings (design §5.2) are added when a plugin needs them.
type Result struct {
	Transactions []Transaction
	Assets       []AssetClassTotal
	SourcePeriod *Period
	Coverage     *DateRange
	Warnings     []Warning
}

// Plugin reads one kind of statement file.
type Plugin interface {
	Info() Info
	Detect(fileName string, head []byte) bool
	Parse(r io.Reader, fileName string) (*Result, error)
}
