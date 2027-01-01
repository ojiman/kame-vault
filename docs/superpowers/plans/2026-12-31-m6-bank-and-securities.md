# M6: Bank and Securities Plan

**Goal:** Bank transactions come in from files, money between the user's own accounts is not
counted as spending, and kv knows the balance of the bank account and the value of the
securities account.

**Spec:** `docs/superpowers/specs/2026-12-19-product-design.md` §5 (plugins), §6.4
(duplicates), §6.6 (balances and holdings), §6.7 (cutover), §6.8 (transfer mark). The format
of the bank file is in [`docs/plugins/sony_bank.md`](../../plugins/sony_bank.md). They decide;
this plan only says in what order and where.

**Done when:** the owner has imported a real bank file and a real list of holdings into a
trial folder, the balances fit the rows, no card payment is counted twice, and the value of
each account is the one that the bank and the securities company show.

## Steps and pull requests

| PR | Contents | What the owner decides or does |
|---|---|---|
| **A** (this one) | This plan, the format of the bank file, and the design changes below. No code | the decisions below (done) |
| **B** Bank | Tasks 1–5: `sony_bank`, balances, transfer mark | the examples of the tests, then the lock; a trial with a real file |
| **C** Holdings | Tasks 6–9: `nomura`, only the list of holdings | first the shape of the parts of the file that are not known yet; then as for B |
| **D** Foreign money | Tasks 10–11: exchange rates, time deposits | the open questions below |
| later | One PR for each other bank and pension account, when its format is known | |

Each of B to D starts with its acceptance tests as a draft PR (skill `acceptance-tests`).
M7 can start after C. Until D is done, a time deposit is an account without a value, and the
page says so (design §6.6).

## Design changes in this PR

The owner decided 2, 3, and 4, the order of the pull requests, and the date of a list of holdings
(Task 8).

1. **The balances check the rows** (§6.6). Between two balances of a bank account, the stored
   rows must add up to the difference. This finds a missing row, a row that is there twice,
   and most downloads that were left out. It does not depend on the plugin being right.
2. **A transfer is marked once, with an example** (§6.8): `kv transfer <row>`. kv remembers it
   for the account and the description, as it does with categories. Because spending can have the
   same description, kv shows the rows before it marks them, can mark one row alone
   (`--only`), and lists after every import which rows got the mark. Rules with patterns,
   which the design had for this, wait until there is a use for them.
3. **The payment of a card is a transfer only if kv has the files of that card** (§6.8).
   Otherwise the payment is all that kv sees of this spending, and it stays spending.
4. **Holdings before the history of trades** (§5.5). The value of the account comes only from the
   list of holdings. The history adds dividends, and nothing uses them before M8.
5. The sentence about transfers in §10.2 says now what was meant.

## Not in M6

| What | When | Why |
|---|---|---|
| History of trades (`nomura`) | M8 | See above. The files can be downloaded now and imported later. The site gives only a limited time back, so the owner downloads them before that is over |
| Pages with balances and holdings | M7 | M6 shows them only with `kv import` and in a trial |
| Rules with patterns, for transfers or categories | when needed | An example is enough for descriptions that stay the same |
| Finding transfers by itself | not planned | kv would hide spending when it guesses wrong |

## Constraints

- No new dependency. All constraints of M1 to M5 stay. No outbound call, also not for rates.
- Test data is made up. Nothing from a real file is in this repository.
- Files that are already imported stay "the same file" after the update.

## Packages

```go
// pluginkit: new in Result
Balances []Balance      // banks
Holdings []HoldingList  // securities (PR C)
type Balance struct {
    Line       int
    AccountRef string
    Date       Date
    Amount     Money // at the end of the day, as far as the file knows
    Rows       int   // rows of the account on that day in this file
}

// plugins/sonybank: New(), ID "sony_bank", KindBank, account ref "ordinary"

// internal/store, schema v6:
//   balance_snapshots: account, date, amount, currency, rows of that day, disputed, batch
//   learned_transfers: account, shop
//   transfer_marks: transaction, who set it (for all rows like it, or with --only)
//   bank_batches: which files a bank plugin read
//   All in tables of their own: the locked tests of M4 check that the old ones stay the same.
func (s *Store) TransferRows(row int64, transfer, only bool) ([]Transaction, error) // what would change
func (s *Store) MarkTransfer(row int64, transfer, only bool, shown []Transaction) error // fails if it would change others
func (s *Store) Transfers() ([]LearnedTransfer, error)    // what kv remembers
func (s *Store) Balances() ([]Balance, error)
func (s *Store) CheckBalances() ([]BalanceCheck, error)   // for each account: the checked days, and where rows and balances do not fit
```

After an import, kv says "bank: 1 place where the rows do not fit the balances". At a terminal
it also names the two dates and the difference, and which days are checked.

## Tasks

- [x] **Task 1: Acceptance tests and stubs.** `tests/acceptance/m6bank/`. The owner sees them as
  a list of examples, then locks them. One line each:
  - *File*: a made-up file gives the right rows: date with one and two digits, money in and
    out, memo. Only a heading line is fine.
  - *Unexpected*: every "must" of the format document, one by one: refused as a whole, with
    the line and without a value. Also a balance that does not fit, oldest row first, and
    decimals that are not 0.
  - *Detect*: takes the bank file under any name, and no ME or card file; the others do not
    take it. A time deposit file is refused with a clear message.
  - *Once*: files that overlap, in every order: the same rows. Two equal rows on one day in one
    file: both. One in the first download of a day and two in the second: two.
  - *Balance of a day*: the cases in design §13, "One value for each account and date", that
    are about bank files.
  - *Balances check the rows*: all fits; a download left out in between; it is imported
    later (fits again); a row that the bank wrote differently in two downloads (stored
    twice, found); an equal row added with `kv matched add` (found); the second one left
    out of totals (fits again), and a real row left out (fits). A file that ends in the middle of a day, and one that starts there: nothing is
    reported, in both orders. Two files that disagree on the balance of a day: the same. Rows outside the checked days: said to be not checked.
    Missing rows that add up to zero: not found, and the guide says so.
  - *After ME*: rows before the cutover are skipped, balances are not. Bank, card, and ME
    files together in the inbox in every order: the same. The balances are checked from the
    cutover on, whether ME has rows on the days before it or not; in an account without ME,
    from the first balance on.
  - *Transfer*: marks the row and the others with the same account and description, also
    those that come later; not those of another account, and none from ME. A row
    of a card file is refused, also if `kv.json` calls its account a bank. Taken back: they count again.
  - *Spending with the same description*: both rows are listed before the mark. "No" changes
    nothing. A row that is imported before the answer: nothing changes. `--only` marks one, also with `--off`; the next import marks none, and the row
    stays as it is when the others change. The import, and `kv matched add`, list what got the
    mark from what kv remembers.
  - *Transfers elsewhere*: totals, `kv review`, and spending to check leave them out. A learned
    category and one from history go away with the mark. Without it, the row gets what a new
    row would get, so the learned one comes before history; one that the user set stays. The same after `kv matched add`. `kv verify` still passes.
  - *Card payment*: one purchase in the card file and its payment in the bank file, marked: the
    purchase counts once.
  - *Without a terminal*: only numbers. `kv transfer` needs a person.
  - *Database from M5*: opens, everything in it stays the same.
- [x] **Task 2: Plugin.** `plugins/sonybank`, with test data and golden files.
- [x] **Task 3: Balances.** `Balance`, schema v6, one value for each day, the check of the rows.
- [x] **Task 4: Transfer mark.** `kv transfer <row>` with `--only` and `--off`, and `kv transfer`
  alone, which lists what kv remembers. The mark is decided before the category, at import and
  in `kv matched add`. `updateCategories` now skips rows that have a learned category, so it has
  to take the category from a row that becomes a transfer.
- [ ] **Task 5: Setup guide and trial.** What to download, the account ref, which payments to
  mark and which not. The owner tries it in a copy. Agents see only counts.
- [ ] **Task 6: The format of the holdings file.** `docs/plugins/nomura.md`. Not known yet: the
  labels in the summary at the top, whether cash is only there, and whether the summary adds
  up to the lines. A small script answers this with labels and yes or no. The owner runs it.
- [ ] **Task 7: Acceptance tests and stubs.** `tests/acceptance/m6holdings/`.
- [ ] **Task 8: Holdings.** Plugin, complete lists with cash, tax wrapper for each line. The date
  of a list is the newest 基準日 in it, because the file has no date of its own.
- [ ] **Task 9: Setup guide and trial**, as for the bank.
- [ ] **Task 10: Exchange rates.** From the holdings file, if it has the currency. Nobody types
  them.
- [ ] **Task 11: Time deposits.** Rows, balances in the foreign currency, only the interest as
  income.

## Open for D

- Is the balance in a time deposit file for one deposit, or for the whole account?
- What does the file say when a deposit ends?
- ME can have the interest of a time deposit under the ordinary account. If kv has them as two
  accounts, the cutover does not reach the second one (§6.7), and older interest would be there
  twice. This needs a rule before the plugin.

## What to look at closely in review

1. Spending that disappears: a transfer mark that reaches a row which is not a transfer.
2. A row twice or not at all, and whether the check of the balances finds it.
3. The balance of a day when files of the same day come in another order.
4. Errors and messages without a terminal have no description, amount, or date.
