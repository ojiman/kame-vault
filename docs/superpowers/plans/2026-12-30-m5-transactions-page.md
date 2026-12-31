# M5: Transactions Page Plan

**Goal:** Once a week the owner opens a page and sees in a few minutes if there is spending
that they did not intend. Categories and totals can be corrected there.

**Spec:** `docs/superpowers/specs/2026-12-19-product-design.md` §6.9 (spending to check),
§10 (pages, changes, access), §6.5 (totals), §6.8 (categories). It decides; this plan only
says in what order and where.

**Done when:** the owner has gone through the spending to check of their trial data on the
page, on their own machine, and agrees with what is listed and what is not.

## Steps and pull requests

| PR | Contents | Owner reads |
|---|---|---|
| **A** (this one) | This plan and the design changes below. No code | description, design diff |
| **B** See | Tasks 1–3: `kv serve`, the key, the page with its filters. It changes nothing but log-ins | tests first, then schema and access |
| **C** Check and correct | Tasks 4–7: spending to check, the three changes | tests first, then rules and changes |

B and C each start with their acceptance tests and stubs as a draft PR. Work stops there
until the owner has approved the tests and locked them, as for M3 and M4. Two PRs, because
access and the rules for spending are both high risk, and each is easier to read alone.

## Design changes in this PR

1. **"To check only" shows rows of all periods** (§10.1). The page shows one period
   otherwise, and a late charge in an older one would not be seen.
2. **A category change can be undone** (§10.2). A wrong click also fills other rows of the
   shop, and the next correction leaves these as they are. That rule stays.
3. **Rows that are not in the final card file have a mark** and can be shown alone
   (§10.1). It is not a fourth reason to check.
4. **Exact rules** for cases that §6.9 left open: monthly payments with more than one row in
   a period, rows without a description, and rows left out of totals.
5. **Without `check.from` and without a cutover only `kv serve` refuses** (§6.9). Settings
   that work today go on working.
6. **A reset of the key ends all sessions at once** (§10.3), because each session knows the
   key it was made with. The design now also says what kv cannot prevent: a browser sends
   cookies to every port of a host.
7. **A search, a category, and an account are never in an address** (§10.1), because browsers
   keep addresses in their history and can send it to an account on the internet.
8. **Rows left out of totals are no history** (§6.9): they do not make a shop known, and
   are no monthly payment.
9. **Rows that were not added** because an equal row is stored are shown by
   `kv matched list` only, not by the page (§6.9).
10. **Other devices come with the home server in M8** (roadmap).

## Not in M5

| What | When | Why |
|---|---|---|
| Other devices: `web.public_url`, `--tls-cert`, `--tls-key` | M8 | The page is used on the computer that has the data first. Until then `kv serve` refuses every address that is not on the computer itself |
| Home page, charts | M7 | They need balances |
| Totals by category and by period | M8 | V1 and V2 |
| Changing the transfer mark | M6 | It comes with rules for bank files |
| Checking all rows with one click | not planned | It is the opposite of checking. For the first weeks `check.from` can be a later date |

## Constraints

- No new dependency. No script or style from elsewhere: all of it is in the binary.
- All constraints of M1 to M4 stay. `kv verify` passes before and after every change on
  the page.
- An import at the command line works while `kv serve` runs. The page shows its rows when
  it is loaded again.
- Locked tests check numbers, texts of rows, addresses, and status codes, not the layout. So
  the look can change later without the owner unlocking them.

## Packages

```go
// internal/config: new, optional
//   "check": {"from": "2026-12-25", "large_amount": 10000}
type Check struct {
    From        *pluginkit.Date // nil = the cutover date; without a cutover kv serve refuses
    LargeAmount int64           // yen, at least 1
}

// internal/store, schema v5: checked_rows, web_sessions, a counter of category
// changes, and indexes

// list.go
type Filter struct {
    Period   pluginkit.Period // not used with ToCheck and NotInFinal
    Show     Show             // All, ToCheck, NotInFinal
    Category string           // "食費" with its minor ones, "食費/外食", "食費/" = 中項目なし, "none" = 未分類
    Account, Text string
    NoYen    bool             // only rows without a yen amount
}
type List struct {
    Rows                []ListRow // newest first
    Out, In             int64     // yen, of Rows
    Unconverted         int       // of Rows
    ToCheck, NotInFinal int       // of everything, without the filter
}
type ListRow struct {
    Transaction
    Reasons    []Reason // Large, NewMerchant, Repeated; also of a checked row
    NotInFinal bool
}
func (s *Store) List(Filter) (List, error) // at one point in time
func (s *Store) Periods() ([]pluginkit.Period, error) // that have rows, newest first

// changes. SetIncludeInTotals exists; Categorize keeps its signature
func (s *Store) SetChecked(row int64, checked bool) error
func (s *Store) ChangeCategory(row int64, category string) (CategoryChange, error)
func (s *Store) UndoCategory(CategoryChange) error // refused after any later change, §10.2

// CategoryChange has the counter, and the shop before and after: the remembered category,
// and of each row its ID, category, and category_by. internal/web keeps the last one
// under a random number.

// internal/web
func New(s *store.Store, o Options) (http.Handler, error) // everything of §10.2 and §10.3
type Options struct {
    Addr string           // which Host headers are right
    Now  func() time.Time // for the end of a session
    Settings func() error // if kv.json is still the one kv started with; asked at every request
}
```

| Address | What |
|---|---|
| `GET /` | goes to `/transactions` |
| `GET /transactions?period=2026-12&show=check&yen=none&filter=…` | V6. `show` is `check` (to check only) or `not-in-final`, both of all periods. `filter` is a random number for category, account, and text. A value that does not exist is an error (400), not an empty list. A number that kv does not know any more is a page (404) that leads back to the list |
| `POST /filter` | keeps category, account, and text in memory, then to the list with their number. Changes no data |
| `POST /transactions/{id}/checked`, `/totals`, `/category` | one change, then back to the same list |
| `POST /undo` | takes one category change back, by its random number. Only the last one is known |
| `GET /login`, `POST /login`, `POST /logout` | |

`show`, the reasons, the marks, the number of rows to check, and every `POST` except log-in,
log-out, and filter come with C.

The key is in the file `web-key` in the data folder. `cli.Env` gets a `context.Context`, so
that Ctrl-C and the tests can stop `kv serve`.

## Tasks

### B: See

- [x] **Task 1: Acceptance tests and stubs.** `tests/acceptance/m5page/`. Owner review, then
  lock. The tests, one line each:
  - *Session*: without one, with a wrong one, after log-out, after 90 days, and after a
    reset of the key while kv runs, every address except the log-in page and its two files
    is refused and shows no data, also with no browser headers at all.
  - *Log-in*: the right key gives a cookie that is `HttpOnly` and `SameSite=Strict`; a wrong
    or empty key and a key in the URL do not. The database does not contain the key or the
    session. A log-in from another site is refused.
  - *Key*: made on the first start with mode `0600`, the same on the next start;
    `kv web-key show` and `reset` refuse without a terminal; `kv serve` never prints it.
  - *Address*: `127.0.0.1`, `localhost`, and `[::1]` start; `0.0.0.0`, an empty host, and an
    address of the network are refused before anything listens. A wrong `Host` is refused,
    with and without a session.
  - *Headers*: the policy of §10.2 and `no-store` on every answer with data, also
    errors, and on the refusal of a wrong `Host`.
  - *Rows*: all columns of V6 are right for ME and card rows: major and minor category,
    transfers, left out of totals. Newest first.
  - *Periods*: opens with the newest one that has rows; the first and last day of a period
    with a shifted start; a period without rows; an empty database.
  - *Filters*: each one alone, and all together. `その他` and `車/その他`; a major category
    with its minor ones; 中項目なし; 未分類 without transfers; text in full width, half
    width, and lower case; `%` and `_` are normal characters.
  - *Addresses*: the text, the category, and the account are in no `Location`, no link or
    form address on the page, and no page title, for each filter alone and all together. An
    unknown number, also after a new start, asks to choose the filters again.
  - *Totals above the list*: money out and in follow the filter, without transfers and rows
    left out; a row without a yen amount is not in it, and is counted. The link next to that
    number shows exactly these rows, together with the other filters.
  - *Text from files*: a description, a memo, and an account name with HTML are shown as
    text.
  - *Wrong values*: an unknown period, category, or account is a 400 without data.
  - *Changed `kv.json`*: after an edit of the file alone, with no other kv started, the page
    says to start kv again and shows no rows.
  - *At the same time*: an import while kv serves goes in, and its rows are on the page.
  - *Settings*: `check` with a wrong date, 0, or a negative amount is refused. Without
    `check.from` and without a cutover `kv serve` refuses and says why, `kv config check`
    tells it, and `kv import` works.
  - *Database from M4*: opens, and everything in it stays the same.
- [x] **Task 2: Key, sessions, and `kv serve`.** `internal/web/access.go`, schema v5, the
  commands. `/internal/web/` goes into `CODEOWNERS`. A test in `internal/cli` looks at the
  listener itself: its address is a loopback one for every address that is taken.
- [ ] **Task 3: The page.** The function that makes the number of a filter takes no
  argument, so the number cannot say anything about the filter. The filter is only in a map
  in memory. A test in `internal/web` checks both. `List`, `Periods`, the template, light and dark, readable on a
  phone. Section "Look at your transactions" in `docs/setup.md`. The owner looks at it with
  their trial data before the merge.

### C: Check and correct

- [ ] **Task 4: Acceptance tests and stubs.** `tests/acceptance/m5check/`. Owner review, then
  lock. The tests, one line each:
  - *Reasons*: every case in design §13, "Spending to check". Also: two rows of a monthly
    payment in the previous period, one of them within 10%; the first two purchases at a new
    shop on one day (both listed) and on two days (the first one); the same shop in two
    accounts; a row without a description; money in; a row left out of totals (stays). Earlier
    rows that are left out of totals, checked and not: the shop is still new; and a payment
    of 10,000 yen after two of 9,800 yen has the reason "large", also when the shop is known
    from a row that counts. The tests compare the reasons, not only if a row is listed.
  - *All periods*: "to check only" has a row of an older period, the number on the page is
    the same in every period, and other filters still work with it.
  - *Checked*: gone from the list, and back after undo; stays after another import and after
    `--again`; a third equal row is listed, the two checked ones are not.
  - *Totals*: leaving a row out and taking it back changes the sums, and nothing else. A
    transfer is refused.
  - *Category*: the same result as `kv categorize`, with the number of filled rows. A name
    that is not in the tree is refused.
  - *Undo of a category*: the row, the learned category, and the filled rows are as before,
    for a row that had no category, one from each source of §6.8, and one set by the user;
    with and without an earlier learned category. After it, a later import gets what it
    would have got without the change. Refused, and nothing changed: from an old
    tab after another change on the page, after `kv categorize` for the same row, for
    another row of the shop, and to another category and back again, after an import that
    adds a row to the shop, a second time. It works after an import for another shop, and
    after the same file again, which adds nothing.
  - *Not in the final file*: marked, shown alone, and gone after it is left out of totals;
    `kv import` then does not count it any more.
  - *Only `POST`*: `GET` on every address of a change changes nothing. A `POST` from another
    site, from another port of the same host, without a session, or for a row that does not
    exist is refused and changes nothing.
  - *Old sessions*: every change and undo, sent with the cookie of a session that was logged
    out, is over, or was made with the key before a reset, is refused and changes nothing.
  - *Changed `kv.json`*: after an edit of the file alone, with no other kv started, every
    change and undo is refused and changes nothing.
  - *Back to the same list*: with all filters, never to another site, and without the text,
    the category, or the account in the address.
  - *One change is one change*: after each, everything else in the database is the same, and
    `Verify` passes.
- [ ] **Task 5: Spending to check.** The rules in `internal/store/check.go`.
- [ ] **Task 6: The three changes and undo.** The store, the forms, the small script.
  `docs/setup.md` §6: what to do with rows that are not in the final file.
- [ ] **Task 7: The owner's trial.** With the trial data of M4. The same shop can be written
  differently in ME and in the card file, so the first list can be long (§6.9). The owner
  first looks at how many rows it has, and then chooses `check.from`. Agents see only
  numbers.

## What to look at closely in review

1. A way to see or change data without a session, or from another site. A number in an
   address that is not only random: a test from outside cannot prove that.
2. Spending that should be listed and is not. That is worse than one row too many.
3. Undo that leaves something behind, or changes what the user decided since.
4. Text from a file that a browser takes as HTML.
5. The key, a session, or data of the user in output, errors, addresses, or page titles.
