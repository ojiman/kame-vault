# `mf_me`: Money Forward ME export

A migration plugin: it brings past data into kame-vault. All examples here are
made up.

Both files are CP932 (Shift_JIS) with LF line ends. Every field is quoted, so
a value may contain commas, doubled quotes (`""`), and line breaks. Amounts are
whole yen; negative means money out.

## Transactions: `mf_cf_YYYY-MM.csv`

`YYYY-MM` is the ME period label, which depends on the period start day set in
ME. It becomes `SourcePeriod`. Rows are newest first. A file with only the
header is a period without transactions.

```
"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"
"1","2099/01/20","EXAMPLE STORE","-1234","Example Card","食費","食料品","","0","AbCdEfGhIjKlMnOpQrStUv"
```

| Column | Meaning | Becomes |
|---|---|---|
| 計算対象 | `1` = counted in ME totals, `0` = not | `Hints.IncludeInTotals` |
| 日付 | date, `YYYY/MM/DD` | `Date` |
| 内容 | description, may be empty | `Description` |
| 金額（円） | amount, may be 0 | `Amount` (JPY) |
| 保有金融機関 | account name in ME | `AccountRef` |
| 大項目, 中項目 | category, two levels | `Hints.Category` as `大項目/中項目` |
| メモ | the user's note, may be empty | `Memo` |
| 振替 | `1` = transfer between accounts | `Hints.IsTransfer` |
| ID | ME's row ID; the length varies (22 or 43 characters) | `ExternalID` |

A transfer may appear with only one of its two sides.

## Asset history: `mf_asset_history_*.csv`

One row per date, with a total for each asset class.

```
"日付","合計（円）","預金・現金（円）","株式(現物)（円）","投資信託（円）","暗号資産（円）","不動産（円）","年金（円）","ポイント（円）"
"2099/03/31","2800","1000","500","400","300","0","500","100"
```

| Column | Class |
|---|---|
| 預金・現金 | `deposit_cash` |
| 株式(現物) | `stock` |
| 投資信託 | `fund` |
| 暗号資産 | `crypto` |
| 不動産 | `real_estate` |
| 年金 | `pension` |
| ポイント | `points` |

合計 is only used as a check: it must equal the sum of the other columns.

## When the plugin stops

It refuses the whole file, naming the line but no values, when: a byte is not
CP932, a column is missing or appears twice, a date, amount or 0/1 flag cannot be read, an ID is
empty, or 合計 does not match. It never skips or repairs a row.
