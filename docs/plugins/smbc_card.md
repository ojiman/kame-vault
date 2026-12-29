# `smbc_card`: Sumitomo Mitsui Card statement (Vpass)

The charges of one payment month. All examples here are made up.

The site gives two different kinds of file with the same name, `YYYYMM.csv`. `YYYYMM` is
the payment month. Both are CP932 (Shift_JIS) with CRLF line ends, without quotes, and
without column headings.

| | Before the charges are final | Final |
|---|---|---|
| Fields in a purchase line | 13 | 7 |
| Who used the card | `ご本人` or `ご家族` in every line | a heading line above each block |
| Totals | none | subtotals and a grand total |
| Payment month in the lines | yes | no, only in the file name |

A browser can change the name of a second download, so the plugin accepts any text
between the six digits and `.csv`, if it does not start with a digit: `202701 (1).csv`.

## Before the charges are final

```
2099/1/5,EXAMPLE STORE,ご本人,1回払い,,'99/02,1234,1234,,,,,
2099/1/4,EXAMPLE SHOP,ご家族,1回払い,,'99/02,1500,,,10.00,USD,150.0000,01/05
```

| # | Meaning | Becomes |
|---|---|---|
| 1 | date of use, `YYYY/M/D`. Month and day have one or two digits | `Date` |
| 2 | shop | `Description` |
| 3 | who used the card | `Memo`, first. Must be `ご本人` or `ご家族` |
| 4 | way of payment | must be `1回払い` |
| 5 | not known, always empty | must be empty |
| 6 | payment month, `'YY/MM` | must be the month in the file name |
| 7 | amount in yen | `Amount`, as money out |
| 8 | the same amount, or empty in a foreign purchase | must be equal to 7, or empty if 10 to 13 are filled |
| 9 | not known, always empty | must be empty |
| 10 to 13 | foreign purchase: amount, currency, rate, date. All four or none | `Memo`, after 3 |

The parts of a memo are joined with a space: `ご家族 10.00 USD 150.0000 01/05`.

## Final

```
EXAMPLE TARO,1234-56**-****-****,EXAMPLE CARD
2099/01/05,EXAMPLE STORE,1234,１,１,1234,
2099/01/04,EXAMPLE SHOP,1500,１,１,1500,EXAMPLE REMARK
,,,,,2734
EXAMPLE HANAKO,1234-56**-****-****,EXAMPLE CARD
2099/01/06,EXAMPLE CAFE,500,１,１,500,
,,,,,500
,,,,,3234,
```

| Line | Fields | Contents |
|---|---|---|
| Heading | 3 | holder, masked card number, card name. None of them is empty |
| Purchase | 7 | see below |
| Subtotal | 6 | five empty fields, then the amount. It can be for more than one block |
| Grand total | 7 | five empty fields, the amount, one empty field. The last line |

| # | Meaning of a purchase field | Becomes |
|---|---|---|
| 1 | date of use, `YYYY/MM/DD` | `Date` |
| 2 | shop | `Description` |
| 3 | amount used | must be equal to 6 |
| 4, 5 | way of payment and number of the payment, full-width digits | must be `１` |
| 6 | amount to pay in yen | `Amount`, as money out |
| 7 | remark, often empty | `Memo`, after the holder of the block |

Every subtotal must be the sum of the purchases since the one before it, and the grand
total the sum of all. There must be at least one purchase.

## One account

Every line has the account ref `vpass`. The two kinds of file name the user of a card in
different ways, and the first one does not name the card at all. So the plugin cannot
keep cards apart, and does not pretend to: one login is one account. Who used the card is
in the memo.

## When the plugin stops

It refuses the whole file, naming the line but no values, when a line is not one of those
above, or a "must" in the tables is not true. So it stops at everything that nobody has
seen yet: refunds (a negative amount), instalments, revolving payments, a foreign
purchase in a final file that is written in another way, and a month without a purchase (only a
grand total of 0).
It never skips or guesses a line.

Not known yet: whether the date, shop, or amount of a purchase changes when the charges
become final. kv checks this with every final file (design §6.4).
