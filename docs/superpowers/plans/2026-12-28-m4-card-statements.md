# M4: Card Statements Plan

**Goal:** New card charges come in every week from the files of the card company, each
one once, and the owner has made the real move from Money Forward ME.

**Spec:** `docs/superpowers/specs/2026-12-19-product-design.md` §5 (plugins), §6.4
(duplicates, charges before and after they are final), §6.7 (cutover). The format is in
[`docs/plugins/smbc_card.md`](../../plugins/smbc_card.md). They decide; this plan only
says in what order and where.

**Done when:** the owner's real data folder has the ME history and the card files after
the cutover, `kv verify` passes, and the owner agrees with the rows.

## Steps and pull requests

| PR | Contents | Owner reads |
|---|---|---|
| **A** (this one) | This plan, the format, and the design changes below. No code | description, design diff |
| **B** `smbc_card` | Tasks 1–5 | tests first, then the plugin and the check of final files |
| later | One PR for each other card, when its format is known. They do not hold up M5 | |

B starts with its acceptance tests and stubs as a draft PR. Work stops there until the
owner has approved the tests and locked them, as for M3.

## Design changes in this PR

1. **Both kinds of file are imported,** before and after the charges are final (§6.4).
   Decided by the owner.
2. **Rows are compared only inside one payment month** (§6.4). Two equal purchases that are
   charged in different months are both stored. The price: a purchase that moves to the
   next month is stored twice, until the user leaves one out. kv says so.
3. **A final file is used as a check** of the rows that came earlier (§6.4). kv counts what
   is not in it, and changes nothing. A month has one final list: another one is refused.
4. **All cards of one login are one account.** The file before the charges are final does
   not say which card it is. Decided by the owner.
5. **Everything unexpected stops the file.** Decided by the owner. So a month with a refund
   or an instalment cannot be imported until the plugin knows how these look.

## Not in M4

| What | When | Why |
|---|---|---|
| Leaving a row out of totals | M5 | It is one of the three actions of the page. Until then kv only shows the rows that are not in the final file |
| The card payment in the bank file | M6 | It is a transfer, and there is no bank file yet |
| Exchange rates | M6 | The card files have the amount in yen |

## Constraints

- No new dependency. All constraints of M1 to M3 stay.
- Test data is made up. Nothing from a real file is in this repository, also no shop name,
  number of rows, or card number.
- Files that are already imported stay "the same file" after the update.

## Packages

```go
// pluginkit: new in Result
Statement *Statement // cards only
type Statement struct {
    Month Period // the payment month
    Final bool   // the charges cannot change any more
}

// plugins/smbccard: New(), ID "smbc_card", KindCard, account ref "vpass"

// internal/store, schema v4:
//   import_batches and transactions get statement_month; import_batches gets statement_final
//   final_rows: plugin, month, identity key, how often it is in the final file
//   final_statements: which file the final list of a month was made from
func (s *Store) NotInFinal() ([]Transaction, error) // of all months
```

After an import, kv says "2027-01: 3 stored card rows are not in the final file". At a
terminal it lists them, with their number, date, amount, and description.

## Tasks

- [x] **Task 1: Acceptance tests and stubs.** `tests/acceptance/m4card/`. Owner review,
  then lock. The tests, one line each:
  - *Both kinds*: a made-up file of each kind gives the right rows: date, yen amount as
    money out, shop, memo, payment month, final or not. Dates with one and two digits.
  - *Foreign purchase* before it is final: the yen amount counts, the rest is in the memo.
  - *File name*: `202701.csv` and `202701 (1).csv` are taken; a month that does not exist,
    and a month other than the one in the lines, are refused.
  - *Totals*: a wrong subtotal, a wrong grand total, no grand total, a line after it, and a
    subtotal for two blocks (right).
  - *Unexpected*: every "must" of the format document, one by one: the file is refused as a
    whole, with the line and without a value. Also a negative amount, an
    empty file, and a final file with only a grand total of 0.
  - *Detect*: takes both kinds, and no ME file; the ME plugin takes neither.
  - *Once*: every case in design §13, "Card charges before and after they are final".
  - *Matched rows*: `kv matched add` for a card row keeps its payment month. With equal
    rows in two months, `kv matched list` says how many are stored in the month of the
    line. Two final files with the same bytes and other months in their names: the lines of
    both are listed.
  - *Weekly*: three files of one month, each with more rows, in every order: the same rows.
  - *After ME*: with a cutover, card rows before it are skipped and ME rows after it too.
    Together in the inbox in every order: the same rows.
  - *Categories*: a card row gets the category of the ME history of its shop, and a
    learned one.
  - *Without a terminal*: only numbers.
  - *Database from M3*: opens, everything in it stays the same, and a file that it
    imported is still "the same file".
- [x] **Task 2: Plugin.** `plugins/smbccard`, with test data and golden files.
- [x] **Task 3: Payment months.** `Statement`, schema v4, rows compared inside one month,
  the check of final files, and the message.
- [x] **Task 4: Setup guide.** §6 of `docs/setup.md`: the account ref, what to download
  each week, and what to do with rows that are not in the final file.
- [ ] **Task 5: The real move.** The owner follows the setup guide with the real data: ME
  files up to the last complete period, then the card files after it. First in a copy.
  Agents see only counts. The copy is done and was fine. The real folder waits until the
  owner has looked at what their other accounts can still download (setup guide, §5).

When the charges of a month that was imported early are final, the owner imports the final
file. If kv then finds many rows that are not in it, the two kinds of file write the same
purchase in different ways, and §6.4 needs another rule. This can be weeks after the
merge, and does not hold up M5.

## What to look at closely in review

1. A purchase that comes in twice, or not at all: the rules of §6.4 with both kinds of file.
2. The result for files in any order, also the count of rows that are not in the final file.
3. A line that the plugin does not know must never be skipped.
4. Errors and messages without a terminal have no shop, amount, or date.
