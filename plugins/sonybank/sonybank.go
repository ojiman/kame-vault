// Package sonybank reads the statements of Sony Bank. The format is described in
// docs/plugins/sony_bank.md.
package sonybank

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/ojiman/kame-vault/pluginkit"
)

// accountRef is the same for every row: the file does not name the account.
const accountRef = "ordinary"

// maxYen keeps every sum far from what an int64 can hold.
const maxYen = 1_000_000_000_000

var (
	headings    = []string{"取引日", "摘要", "参考情報", "通貨", "預入額", "引出額", "差引残高"}
	timeDeposit = []string{"日付", "預金商品名", "契約番号", "明細番号", "通貨", "期間", "摘要内容", "お預かり額", "お支払額", "税引後利息額", "取引後残高"}
)

type plugin struct{}

// New returns the plugin.
func New() pluginkit.Plugin { return plugin{} }

func (plugin) Info() pluginkit.Info {
	return pluginkit.Info{
		ID:          "sony_bank",
		Name:        "ソニー銀行",
		Kind:        pluginkit.KindBank,
		Description: "Transactions and balances of the ordinary account in yen",
	}
}

// Detect takes time deposits too, so that Parse can say why it does not read them.
func (plugin) Detect(_ string, head []byte) bool {
	line, _, _ := bytes.Cut(head, []byte("\n"))
	text, err := pluginkit.DecodeCP932(line)
	if err != nil {
		return false
	}
	f, err := csv.NewReader(strings.NewReader(text)).Read()
	return err == nil && (slices.Equal(f, headings) || slices.Equal(f, timeDeposit))
}

func (plugin) Parse(r io.Reader, _ string) (*pluginkit.Result, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, errors.New("the file cannot be read") // the error can have a path
	}
	text, err := pluginkit.DecodeCP932(data)
	if err != nil {
		return nil, err
	}
	rows := csv.NewReader(strings.NewReader(text))
	rows.FieldsPerRecord = -1
	head, err := rows.Read()
	switch {
	case err == nil && slices.Equal(head, timeDeposit):
		return nil, errors.New("line 1: this is the file of the time deposits; kv does not read it yet")
	case err != nil || !slices.Equal(head, headings):
		return nil, errors.New("line 1: not the column headings of the ordinary account")
	}
	res := &pluginkit.Result{}
	var balances []int64 // after each row
	for {
		f, err := rows.Read()
		if err == io.EOF {
			break
		}
		if bad := (*csv.ParseError)(nil); errors.As(err, &bad) {
			return nil, fmt.Errorf("line %d: the quotes are wrong", bad.StartLine)
		}
		line, _ := rows.FieldPos(0)
		t, balance, err := transaction(f)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		t.Line = line
		// The newest row is first, so this one comes before the one above it.
		if n := len(balances); n > 0 {
			above := res.Transactions[n-1]
			switch {
			case above.Date.Before(t.Date):
				return nil, fmt.Errorf("line %d: newer than the row above it", line)
			case balances[n-1] != balance+above.Amount.Minor:
				return nil, fmt.Errorf("line %d: the balance does not fit the row above it", line)
			}
		}
		res.Transactions = append(res.Transactions, t)
		balances = append(balances, balance)
	}
	res.Balances = endOfDay(res.Transactions, balances)
	return res, nil
}

// endOfDay returns the balance of the uppermost row of each day. The first rows of the
// oldest day can be missing, so it gives none.
func endOfDay(rows []pluginkit.Transaction, balances []int64) []pluginkit.Balance {
	var out []pluginkit.Balance
	for i, t := range rows {
		if t.Date == rows[len(rows)-1].Date {
			break
		}
		if i == 0 || t.Date != rows[i-1].Date {
			out = append(out, pluginkit.Balance{Line: t.Line, AccountRef: accountRef, Date: t.Date,
				Amount: pluginkit.Money{Minor: balances[i], Currency: "JPY"}})
		}
		out[len(out)-1].Rows++
	}
	return out
}

// transaction reads a row and the balance after it. Its errors repeat no values.
func transaction(f []string) (t pluginkit.Transaction, balance int64, err error) {
	if len(f) != len(headings) {
		return t, 0, fmt.Errorf("not a row with %d fields", len(headings))
	}
	if t.Date, err = pluginkit.ParseDate(f[0], "2006年1月2日"); err != nil {
		return t, 0, err
	}
	in, out := f[4], f[5]
	switch {
	case strings.TrimSpace(f[1]) == "":
		return t, 0, errors.New("field 2: there is no description")
	case f[3] != "JPY":
		return t, 0, errors.New("field 4: kv reads only yen from this bank")
	case (in == "") == (out == ""):
		return t, 0, errors.New("fields 5 and 6: exactly one of them has to be filled")
	}
	amount, err := yen(in + out)
	if err != nil {
		return t, 0, err
	}
	if amount <= 0 {
		return t, 0, errors.New("fields 5 and 6: the amount has to be more than 0")
	}
	if out != "" {
		amount = -amount
	}
	if balance, err = yen(f[6]); err != nil {
		return t, 0, err
	}
	t.AccountRef, t.Description, t.Memo = accountRef, f[1], f[2]
	t.Amount = pluginkit.Money{Minor: amount, Currency: "JPY"}
	return t, balance, nil
}

// yen reads an amount with six decimals that are all zero.
func yen(s string) (int64, error) {
	whole, ok := strings.CutSuffix(s, ".000000")
	if !ok || strings.Trim(whole, "-0123456789") != "" { // ParseYen takes commas and wide digits too
		return 0, errors.New("not an amount in whole yen with six decimals")
	}
	n, err := pluginkit.ParseYen(whole)
	if err == nil && (n > maxYen || n < -maxYen) {
		err = errors.New("the amount is too large")
	}
	return n, err
}
