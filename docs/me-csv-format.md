# Money Forward ME Export Format

Status: Checked against the full export of 2026-11-28 (structure only).
All example values on this page are **dummy values**, not real data.

The real files are on the owner's Mac, outside this repository.
They must never be committed.

## 1. Common rules

| Item | Value |
|---|---|
| Encoding | Shift_JIS (**CP932**). No BOM. |
| Line ending | LF |
| Header | First line |
| Quoting | Every field is in double quotes. Comma separated. |
| Special values | 115 rows have commas, quotes, or line breaks **inside a value**. Use a real CSV parser. Do not split lines by hand. |
| Money | Integer yen |

Note: macOS `iconv -f CP932` fails on some rows. Python `cp932` reads all rows.
In Go, `golang.org/x/text/encoding/japanese.ShiftJIS` should be tested against
all files before we trust it. **[Open]**

## 2. Transactions: `mf_cf_YYYY-MM.csv`

- One file = one **closing month** (25th start, see spec 4.1).
- 148 files from `2014-09` to `2026-12`. 13,438 rows in total.
- Rows are sorted by date, **newest first**.
- `YYYY-MM` in the file name is the closing month label (the month in which the
  period ends). Example: `2026-10` = 2026-09-25 to 2026-10-22.
- **Use the file name as the source of truth for the closing month** during migration.
- Months with no data have only the header (`2016-04`, `2016-05`, `2016-09`).
- `2026-12` is not complete (it was exported in the middle of the month).

### 2.1 Columns

| # | Header (Japanese) | Meaning | Type / values |
|---|---|---|---|
| 1 | 計算対象 | Included in totals | `0` / `1` |
| 2 | 日付 | Date | `YYYY/MM/DD` |
| 3 | 内容 | Description (merchant, memo from bank) | Text, up to 263 chars. 3 rows are empty. |
| 4 | 金額（円） | Amount in yen | Integer. Spending is negative, income is positive. 23 rows are 0. |
| 5 | 保有金融機関 | Account (institution name in ME) | Text. 16 distinct values. |
| 6 | 大項目 | Major category | Text. 19 distinct values (see 2.3). |
| 7 | 中項目 | Minor category | Text. 91 distinct values. |
| 8 | メモ | User memo | Text, up to 20 chars. Mostly empty. |
| 9 | 振替 | Transfer | `0` / `1` |
| 10 | ID | ME transaction ID | Letters, digits, `-`, `_`. Length 22 or 43. **Unique in all files.** |

Note: the amount header uses a full-width parenthesis `（円）`.

Dummy example:

```csv
"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"
"1","2099/01/20","EXAMPLE STORE","-1234","Example Card","食費","食料品","","0","AbCdEfGhIjKlMnOpQrStUv"
```

### 2.2 Flags: included vs. transfer

| (計算対象, 振替) | Rows | Meaning |
|---|---|---|
| (1, 0) | 11,375 | Normal income or spending |
| (0, 1) | 2,026 | Transfer |
| (0, 0) | 37 | Excluded by the user (not a transfer) |
| (1, 1) | 0 | Does not appear |

**Important:** many transfers have **only one side** in the data
(1,474 outflow rows, 552 inflow rows). Do not assume that transfers come in pairs.

### 2.3 Major categories (most common first)

食費, 未分類, 収入, 現金・カード, 趣味・娯楽, 日用品, 教養・教育, 交通費, 自動車,
通信費, 交際費, 衣服・美容, 保険, 特別な支出, 住宅, 税・社会保障, 水道・光熱費,
その他, 健康・医療

These are the ME standard categories. `未分類` means "uncategorized".

## 3. Asset history: `mf_asset_history_2015-05_2026-11-28.csv`

- 166 rows, newest first.
- From 2026-11-01 to 2026-11-28: one row per day.
  Before that: **one row per month** (month end).
- No empty cells, no negative values. `合計` equals the sum of the other columns.

### 3.1 Columns (all integer yen)

| # | Header (Japanese) | Meaning |
|---|---|---|
| 1 | 日付 | Date |
| 2 | 合計（円） | Total |
| 3 | 預金・現金（円） | Deposits and cash |
| 4 | 株式(現物)（円） | Stocks (note: half-width `()` here, full-width `（円）`) |
| 5 | 投資信託（円） | Mutual funds |
| 6 | 暗号資産（円） | Crypto assets |
| 7 | 不動産（円） | Real estate |
| 8 | 年金（円） | Pension |
| 9 | ポイント（円） | Points |

### 3.2 Not included

- **Debts** (mortgage, card balance). There is no debt column.
- **NISA / taxable account** split.
- **Holdings by security** (number of shares, cost, gain/loss).
- **Budgets**.

**[Assumption]** USD deposits are included in `預金・現金` as JPY values.
**[Assumption]** `年金` is the defined contribution pension at Nomura.
