// Package smbccard reads the card statements of Sumitomo Mitsui Card. The format is
// described in docs/plugins/smbc_card.md.
package smbccard

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/ojiman/kame-vault/pluginkit"
)

// How many fields a line has says what it is.
const (
	earlyFields    = 13
	headingFields  = 3
	purchaseFields = 7 // the grand total too
	subtotalFields = 6
)

// accountRef is the same for every line: the files cannot tell cards apart.
const accountRef = "vpass"

// maxYen keeps every sum far from what an int64 can hold.
const maxYen = 1_000_000_000_000

var (
	fileName   = regexp.MustCompile(`^([0-9]{4})([0-9]{2})([^0-9].*)?\.csv$`)
	cardNumber = regexp.MustCompile(`^[0-9*-]*\*[0-9*-]*$`)
)

type plugin struct{}

// New returns the plugin.
func New() pluginkit.Plugin { return plugin{} }

func (plugin) Info() pluginkit.Info {
	return pluginkit.Info{
		ID:          "smbc_card",
		Name:        "三井住友カード",
		Kind:        pluginkit.KindCard,
		Description: "Card charges of one payment month, before and after they are final",
	}
}

// Detect looks only at the first line, so that Parse can say what is wrong with a name.
func (plugin) Detect(_ string, head []byte) bool {
	line, _, _ := bytes.Cut(head, []byte("\n"))
	text, err := pluginkit.DecodeCP932(line)
	if err != nil {
		return false
	}
	f := strings.Split(strings.TrimSuffix(text, "\r"), ",")
	switch len(f) {
	case earlyFields:
		return strings.HasPrefix(f[5], "'")
	case headingFields:
		return cardNumber.MatchString(f[1])
	}
	return false
}

func (plugin) Parse(r io.Reader, name string) (*pluginkit.Result, error) {
	m := fileName.FindStringSubmatch(name)
	if m == nil {
		return nil, errors.New("file name: it has to start with the payment month, like 202701.csv")
	}
	month, err := pluginkit.ParsePeriod(m[1] + "-" + m[2])
	if err != nil {
		return nil, errors.New("file name: there is no such month")
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, errors.New("the file cannot be read") // the error can have a path
	}
	text, err := pluginkit.DecodeCP932(data)
	if err != nil {
		return nil, err
	}
	if text == "" {
		return nil, errors.New("the file is empty")
	}
	var lines [][]string
	for line := range strings.SplitSeq(strings.TrimSuffix(text, "\n"), "\n") {
		lines = append(lines, strings.Split(strings.TrimSuffix(line, "\r"), ","))
	}
	res := &pluginkit.Result{Statement: &pluginkit.Statement{Month: month, Final: len(lines[0]) != earlyFields}}
	if res.Statement.Final {
		res.Transactions, err = final(lines)
	} else {
		res.Transactions, err = early(lines, month)
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

// early reads the file from before the charges are final.
func early(lines [][]string, month pluginkit.Period) ([]pluginkit.Transaction, error) {
	want := fmt.Sprintf("'%02d/%02d", month.Year%100, int(month.Month))
	var out []pluginkit.Transaction
	for i, f := range lines {
		fail := func(problem string) error { return fmt.Errorf("line %d: %s", i+1, problem) }
		if len(f) != earlyFields {
			return nil, fail("not a purchase with 13 fields")
		}
		foreign := f[9] != "" && f[10] != "" && f[11] != "" && f[12] != ""
		switch {
		case f[2] != "ご本人" && f[2] != "ご家族":
			return nil, fail("field 3: a user of the card that kv does not know")
		case f[3] != "1回払い":
			return nil, fail("field 4: a way of payment that kv does not know")
		case f[4] != "" || f[8] != "":
			return nil, fail("fields 5 and 9: have to be empty")
		case f[5] != want:
			return nil, fail("field 6: not the payment month in the file name")
		case !foreign && strings.Join(f[9:], "") != "":
			return nil, fail("fields 10 to 13: only some of them are filled")
		case !sameYen(f[6], f[7]) && !(foreign && f[7] == ""):
			return nil, fail("fields 7 and 8: not the same amount")
		}
		memo := f[2]
		if foreign {
			memo = strings.Join(append([]string{memo}, f[9:]...), " ")
		}
		t, err := purchase(i+1, f[0], "2006/1/2", f[1], f[6], memo)
		if err != nil {
			return nil, fail(err.Error())
		}
		out = append(out, t)
	}
	return out, nil
}

// final reads the final file, and checks its totals.
func final(lines [][]string) ([]pluginkit.Transaction, error) {
	var out []pluginkit.Transaction
	var holder string
	var block, total int64 // since the last subtotal; of all subtotals
	open := false          // there is a heading without a subtotal after it
	for i, f := range lines {
		fail := func(problem string) error { return fmt.Errorf("line %d: %s", i+1, problem) }
		sum := len(f) >= subtotalFields && strings.Join(f[:5], "") == ""
		switch {
		case len(f) == headingFields && strings.TrimSpace(f[0]) != "" &&
			cardNumber.MatchString(f[1]) && strings.TrimSpace(f[2]) != "":
			holder, open = f[0], true
		case len(f) == purchaseFields && !sum:
			switch {
			case !open:
				return nil, fail("a purchase without a heading above it")
			case f[3] != "１" || f[4] != "１":
				return nil, fail("fields 4 and 5: a way of payment that kv does not know")
			case !sameYen(f[2], f[5]):
				return nil, fail("fields 3 and 6: not the same amount")
			}
			t, err := purchase(i+1, f[0], "2006/01/02", f[1], f[5], strings.TrimSpace(holder+" "+f[6]))
			if err != nil {
				return nil, fail(err.Error())
			}
			block -= t.Amount.Minor
			out = append(out, t)
		case len(f) == subtotalFields && sum && open:
			yen, err := pluginkit.ParseYen(f[5])
			if err != nil || yen != block {
				return nil, fail("not the sum of the purchases above it")
			}
			total, block, open = total+block, 0, false
		case len(f) == purchaseFields && sum && f[6] == "" && !open:
			yen, err := pluginkit.ParseYen(f[5])
			switch {
			case err != nil || yen != total:
				return nil, fail("not the sum of all purchases")
			case i != len(lines)-1:
				return nil, fmt.Errorf("line %d: something after the grand total", i+2)
			case len(out) == 0:
				return nil, errors.New("there is no purchase in this file")
			}
			return out, nil
		default:
			return nil, fail("not a heading, a purchase, or a total, or not in its place")
		}
	}
	return nil, errors.New("there is no grand total at the end")
}

// sameYen reports whether two fields have the same amount, however it is written.
func sameYen(a, b string) bool {
	x, err1 := pluginkit.ParseYen(a)
	y, err2 := pluginkit.ParseYen(b)
	return err1 == nil && err2 == nil && x == y
}

// purchase makes a row. Its errors repeat no values.
func purchase(line int, date, layout, shop, amount, memo string) (pluginkit.Transaction, error) {
	d, err := pluginkit.ParseDate(date, layout)
	if err != nil {
		return pluginkit.Transaction{}, err
	}
	yen, err := pluginkit.ParseYen(amount)
	switch {
	case err != nil:
		return pluginkit.Transaction{}, err
	case yen < 0:
		return pluginkit.Transaction{}, errors.New("a refund; kv does not know yet how they look")
	case yen > maxYen:
		return pluginkit.Transaction{}, errors.New("the amount is too large")
	}
	return pluginkit.Transaction{Line: line, AccountRef: accountRef, Date: d, Description: shop, Memo: memo,
		Amount: pluginkit.Money{Minor: -yen, Currency: "JPY"}}, nil
}
