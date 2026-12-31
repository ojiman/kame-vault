# `sony_bank`: Sony Bank statement

The transactions of the ordinary account in yen. All examples here are made up.

The file is CP932 (Shift_JIS) with CRLF line ends. Every field is in quotes. The name that
the site gives is `FutsuRireki.csv`; the plugin goes by the column headings and not by the
name. Other line ends, or fields without quotes, change nothing in the file, so the plugin
reads them too.

```
"取引日","摘要","参考情報","通貨","預入額","引出額","差引残高"
"2099年1月10日","EXAMPLE CARD","","JPY","","1500.000000","8500.000000"
"2099年1月5日","EXAMPLE SALARY","","JPY","10000.000000","","10000.000000"
```

| # | Heading | Becomes |
|---|---|---|
| 1 | 取引日, `YYYY年M月D日` | `Date` |
| 2 | 摘要 | `Description`. Must not be empty |
| 3 | 参考情報, often empty | `Memo` |
| 4 | 通貨 | must be `JPY` |
| 5 | 預入額 | `Amount`, as money in |
| 6 | 引出額 | `Amount`, as money out |
| 7 | 差引残高 | the balance after the row |

- Exactly one of 5 and 6 is filled, and it is more than 0.
- Amounts have no comma and six decimals. All six must be 0.
- The rows are sorted by date, newest first.
- **Each balance must fit:** it is the balance of the row below, plus the money in, minus the
  money out. If a row were missing inside the file, or the order were another one, this
  would not be true.

## Balances

For each day, the balance of its uppermost row, and how many rows the day has (design §6.6).
The oldest day in the file gives none, because its first rows can be missing.

The file does not say which days it covers, so there is no `Coverage`. A file with only the
heading line is fine and has no rows.

## Account

The file does not name the account. Every row has the account ref `ordinary`.

## When the plugin stops

It refuses the whole file, naming the line but no values, when the headings are others, or
when something above is not true.

## Not read yet

- Time deposits (`TeikiRireki.csv`) have other columns. They can be in a foreign currency, and
  come with the exchange rates.
- An ordinary account in a foreign currency. It is not known what its file looks like.
