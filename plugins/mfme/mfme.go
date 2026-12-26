// Package mfme reads Money Forward ME exports. The format is described in
// docs/plugins/mf_me.md.
package mfme

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/ojiman/kame-vault/pluginkit"
)

const dateLayout = "2006/01/02"

var (
	cfName    = regexp.MustCompile(`^mf_cf_([0-9]{4}-[0-9]{2})\.csv$`)
	assetName = regexp.MustCompile(`^mf_asset_history_.*\.csv$`)

	cfHeader    = []string{"計算対象", "日付", "内容", "金額（円）", "保有金融機関", "大項目", "中項目", "メモ", "振替", "ID"}
	assetHeader = []string{"日付", "合計（円）", "預金・現金（円）", "株式(現物)（円）", "投資信託（円）", "暗号資産（円）", "不動産（円）", "年金（円）", "ポイント（円）"}

	assetClasses = []struct{ column, class string }{
		{"預金・現金（円）", "deposit_cash"},
		{"株式(現物)（円）", "stock"},
		{"投資信託（円）", "fund"},
		{"暗号資産（円）", "crypto"},
		{"不動産（円）", "real_estate"},
		{"年金（円）", "pension"},
		{"ポイント（円）", "points"},
	}
)

type plugin struct{}

// New returns the plugin.
func New() pluginkit.Plugin { return plugin{} }

func (plugin) Info() pluginkit.Info {
	return pluginkit.Info{
		ID:          "mf_me",
		Name:        "マネーフォワード ME",
		Kind:        pluginkit.KindMigration,
		Description: "Past transactions and asset history exported from Money Forward ME",
	}
}

func (plugin) Detect(fileName string, head []byte) bool {
	var want []string
	switch {
	case cfName.MatchString(fileName):
		want = cfHeader
	case assetName.MatchString(fileName):
		want = assetHeader
	default:
		return false
	}
	return slices.Equal(header(head), want)
}

// header reads the first line. It returns nil if that is not possible.
func header(head []byte) []string {
	line, _, _ := bytes.Cut(head, []byte("\n"))
	text, err := pluginkit.DecodeCP932(line)
	if err != nil {
		return nil
	}
	fields, err := csv.NewReader(strings.NewReader(text)).Read()
	if err != nil {
		return nil
	}
	return fields
}

// LooksLikeExport reports whether a file is probably meant to be an ME export, by
// its name or by its first line. Unlike Detect, it is also true for a broken or
// renamed one, so that kv can say so instead of passing it over.
func LooksLikeExport(fileName string, head []byte) bool {
	name := strings.ToLower(fileName)
	h := header(head)
	return strings.HasPrefix(name, "mf_cf_") || strings.HasPrefix(name, "mf_asset_history_") ||
		slices.Equal(h, cfHeader) || slices.Equal(h, assetHeader)
}

func (plugin) Parse(r io.Reader, fileName string) (*pluginkit.Result, error) {
	if m := cfName.FindStringSubmatch(fileName); m != nil {
		period, err := pluginkit.ParsePeriod(m[1])
		if err != nil {
			return nil, fmt.Errorf("file name: %w", err)
		}
		res := &pluginkit.Result{SourcePeriod: &period}
		err = eachRow(r, cfHeader, func(row row) error {
			tx, err := transaction(row)
			res.Transactions = append(res.Transactions, tx)
			return err
		})
		if err != nil {
			return nil, err
		}
		return res, nil
	}
	if assetName.MatchString(fileName) {
		res := &pluginkit.Result{}
		err := eachRow(r, assetHeader, func(row row) error {
			totals, err := assetTotals(row)
			res.Assets = append(res.Assets, totals...)
			return err
		})
		if err != nil {
			return nil, err
		}
		return res, nil
	}
	return nil, errors.New("file name is not a Money Forward ME export")
}

func transaction(row row) (pluginkit.Transaction, error) {
	var tx pluginkit.Transaction
	date, err := row.date("日付")
	if err != nil {
		return tx, err
	}
	yen, err := row.yen("金額（円）")
	if err != nil {
		return tx, err
	}
	include, err := row.flag("計算対象")
	if err != nil {
		return tx, err
	}
	transfer, err := row.flag("振替")
	if err != nil {
		return tx, err
	}
	// Without an ID, kv could not see if a row is missing or there twice.
	if row.get("ID") == "" {
		return tx, errors.New("ID: is empty")
	}
	return pluginkit.Transaction{
		Line:        row.line,
		AccountRef:  row.get("保有金融機関"),
		Date:        date,
		Amount:      pluginkit.Money{Minor: yen, Currency: "JPY"},
		Description: row.get("内容"),
		Memo:        row.get("メモ"),
		ExternalID:  row.get("ID"),
		Hints: pluginkit.Hints{
			Category:        row.get("大項目") + "/" + row.get("中項目"),
			IsTransfer:      &transfer,
			IncludeInTotals: &include,
		},
	}, nil
}

func assetTotals(row row) ([]pluginkit.AssetClassTotal, error) {
	date, err := row.date("日付")
	if err != nil {
		return nil, err
	}
	total, err := row.yen("合計（円）")
	if err != nil {
		return nil, err
	}
	var out []pluginkit.AssetClassTotal
	var sum int64
	for _, c := range assetClasses {
		yen, err := row.yen(c.column)
		if err != nil {
			return nil, err
		}
		if (yen > 0 && sum > math.MaxInt64-yen) || (yen < 0 && sum < math.MinInt64-yen) {
			return nil, errors.New("the asset classes add up to more than fits")
		}
		sum += yen
		out = append(out, pluginkit.AssetClassTotal{Line: row.line, Date: date, Class: c.class, AmountJPY: yen})
	}
	if sum != total {
		return nil, errors.New("合計（円） is not the sum of the other columns")
	}
	return out, nil
}

// row is one CSV record, read by column name. Its errors never repeat values.
type row struct {
	line    int
	columns map[string]int
	fields  []string
}

func (r row) get(column string) string { return r.fields[r.columns[column]] }

func (r row) date(column string) (pluginkit.Date, error) {
	d, err := pluginkit.ParseDate(r.get(column), dateLayout)
	if err != nil {
		return d, fmt.Errorf("%s: %w", column, err)
	}
	return d, nil
}

func (r row) yen(column string) (int64, error) {
	n, err := pluginkit.ParseYen(r.get(column))
	if err != nil {
		return 0, fmt.Errorf("%s: %w", column, err)
	}
	return n, nil
}

func (r row) flag(column string) (bool, error) {
	switch r.get(column) {
	case "0":
		return false, nil
	case "1":
		return true, nil
	}
	return false, fmt.Errorf("%s: want 0 or 1", column)
}

// eachRow decodes the file, checks that every wanted column is there, and
// calls fn for each record. Errors from fn get the line number.
func eachRow(r io.Reader, want []string, fn func(row) error) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return errors.New("cannot read the file") // err may hold the file's path
	}
	text, err := pluginkit.DecodeCP932(raw)
	if err != nil {
		return err
	}
	cr := csv.NewReader(strings.NewReader(text))
	header, err := cr.Read()
	if err == io.EOF {
		return errors.New("the file is empty")
	}
	if err != nil {
		return err
	}
	columns := map[string]int{}
	for i, name := range header {
		if _, ok := columns[name]; ok && slices.Contains(want, name) {
			return fmt.Errorf("column %s appears twice", name)
		}
		columns[name] = i
	}
	for _, name := range want {
		if _, ok := columns[name]; !ok {
			return fmt.Errorf("column %s is missing", name)
		}
	}
	for {
		fields, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err // names the line, not the content
		}
		line, _ := cr.FieldPos(0)
		if err := fn(row{line, columns, fields}); err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
	}
}
