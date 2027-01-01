# kame-vault product design

Status: Draft for owner approval
Date: 2026-12-19

This is the design that the first version is planned from. It replaces the
earlier single-user drafts. Those drafts are not in this repository; the parts
that still apply are repeated here.

Marks: **[Decided]** the owner agreed. **[Builder]** a call made while writing
this design; the builder may change it with a reason. **[Assumption]** not
checked yet.

---

## 1. Intent

kame-vault is a self-hosted app for household accounts and asset tracking,
for people in Japan. You download the official CSV files from your bank, card,
and securities company every week or every month, and import them. Everything
stays on your own machine.

It starts as one person's replacement for a commercial account-aggregation
service, and is built so that other people can use it too. **[Decided]**

The repository is also a public portfolio: it shows how one person builds a
real product together with AI coding agents. Requirements, ADRs, and reviews
are made in public pull requests. **[Decided]**

### 1.1 Why

1. **Security.** Do not give financial data or login data to outside services.
   The one exception is section 8: descriptions of uncategorized rows, shown to
   an AI only when the user agrees, for that run.
2. **Cost.** No monthly fee.
3. **Portfolio.** Show the product and the AI-assisted way it was built.

When two designs are both possible, choose the one that keeps data on the
user's machine and needs fewer outside services and dependencies.

## 2. Goals, non-goals, anti-goals

### Goals

- G1. Import CSV files from Japanese banks, cards, and securities companies,
  through one plugin per institution. **[Decided]**
- G2. A short routine, whenever the user likes (about once a week), that takes a
  few minutes: import, review the rows the rules could not categorize, check the
  views.
- G3. A web page, opened about once a week on a computer, that answers two
  questions first: is there any spending I did not intend, and how did my total
  assets change? From there the user drills down. Other views by closing
  period: income and spending, spending by category, asset history, asset
  breakdown (NISA and taxable accounts separately). **[Decided]**
- G4. A migration plugin for the Money Forward ME export, so users can bring
  their history.
- G5. Anyone can add an institution by sending a pull request with a new
  plugin. **[Decided]**
- G6. Runs as one binary on a Mac, or in Docker on a small home server.

### Non-goals

- Users outside Japan, other languages, other tax systems. **[Decided]**
- Real-time sync, bank APIs, screen scraping, automatic login.
- More than one user per installation. Family sharing.
- Plugins installed at runtime without rebuilding (see 5.1). **[Decided]**
- Receipt OCR, tax returns.
- Automating the CSV download. Users (or their own AI tools) download the files.
- Budgets, in the first release. They may come later. **[Decided]**
- Replacing the card company's own alerts. kv sees a charge only after the user
  imports it, so it is a second check, not the first warning.

### Anti-goals (a failure even if it works)

- The app makes any outbound network call at runtime.
- The app stores bank, card, or securities login data.
- A plugin can read or send anything except the file it was given.
- Personal data (real statements, amounts, account lists) ends up in this
  repository.
- Statement data is sent to an AI service without the user's action, or with
  more fields than the user allowed (see 8).

## 3. Constraints

- Language and libraries: Go, one binary for CLI and web. SQLite via
  `modernc.org/sqlite` (pure Go). `golang.org/x/text` for Shift_JIS. One small
  chart library, vendored, served from the binary. **[Decided]** (ADR 0001)
  Any other library needs owner approval.
- No CDN, no telemetry, no outbound calls. Web server listens on `127.0.0.1` by
  default.
- All user data in one data folder outside the repository, set by
  `KV_DATA_DIR`. Files are created with mode `0600`.
- Encryption at rest is left to disk encryption (FileVault on macOS, LUKS or
  similar on Linux). The app does not encrypt the database in v1: that would
  need a new library and would not fit pure-Go SQLite. The docs tell users to
  keep the data folder on an encrypted disk, and to encrypt any backup copied
  elsewhere. **[Builder]**
- Money is never a float.
- Test data is made-up. Real CSV files are never committed.
- Repository text is in plain English.

## 4. Architecture

```
            ┌──────────── kv (one Go binary) ─────────────┐
 CSV file → │ import pipeline ─→ plugin.Parse ─→ Result   │
            │        │                                     │
            │        ├─ dedupe, classify, report, commit ─→ SQLite
            │ kv serve (web UI, read-mostly)               │
            │ kv review / kv status / kv verify (CLI)      │
            └─────────────────────────────────────────────┘
 skills/  : SKILL.md files that let an AI agent drive the CLI
```

Package layout **[Builder]**:

```
cmd/kv/              CLI entry point
internal/period/     closing period function + holiday calendar
internal/config/     reads kv.json
internal/store/      SQLite schema, migrations (embedded SQL), queries, duplicate rules
internal/importer/   pipeline: choose plugin, parse, archive, store, report; the inbox
internal/cli/        commands and their output
internal/web/        kv serve, html/template, embedded assets
pluginkit/           the plugin contract and helpers (public API for plugins)
plugins/<id>/        one package per institution
plugins/registry.go  list of all plugins
skills/              SKILL.md files
docs/                spec, data model, plugin guide, ADRs
```

## 5. Plugins

### 5.1 Model **[Decided]**

Plugins are Go packages inside this repository, under `plugins/<id>/`.
New institutions come as pull requests. They are compiled into the binary.
There is no runtime plugin loading.

### 5.2 Contract

A plugin reads one file and returns structured rows. It does nothing else.

```go
package pluginkit

type Plugin interface {
    Info() Info
    // Detect reports whether this plugin can read the file.
    // head is the first bytes of the file (raw, not decoded).
    Detect(fileName string, head []byte) bool
    // Parse reads the whole file. It must not keep state between calls.
    Parse(r io.Reader, fileName string) (*Result, error)
}

type Info struct {
    ID          string // "smbc_card", "mf_me", ...; stable, used as source
    Name        string // display name
    Kind        Kind   // Bank, Card, Securities, Migration
    Description string
}

type Result struct {
    Transactions []Transaction
    Balances     []Balance      // balance of one account at the end of one date (6.6)
    Holdings     []HoldingList  // everything one account holds on one date; can be empty (6.6)
    Assets       []AssetClassTotal // migration only: totals by asset class
    Coverage     *DateRange     // dates the file covers, if the file says so
    Statement    *Statement     // cards: the payment month, and if its charges are final (6.4)
    Warnings     []Warning      // rows skipped on purpose, with line numbers
}

type Transaction struct {
    Line        int       // line number in the source file, different for every row
    AccountRef  string    // how the file names the account (see 5.4)
    Date        civil.Date
    Amount      Money     // minor units + currency; negative = money out
    Description string
    ExternalID  string    // stable ID from the source; every row has one, or none has
    Hints       Hints     // optional: category, transfer, include flags from the source
}
```

`Money`, `civil.Date`, and the other types are defined in `pluginkit`; the
exact fields of `Balance`, `HoldingList`, and `Hints` are **[Builder]**.

`pluginkit` also gives helpers, so plugins stay small: Shift_JIS (CP932)
decoding that fails on bad bytes, a CSV reader that keeps line numbers, date
and yen amount parsers that accept full-width digits and commas.

### 5.3 Safety rules (checked by CI) **[Builder]**

A test in the repository fails when a package under `plugins/`:

- directly imports anything outside an allowlist: `pluginkit`, and standard
  packages for text and numbers (`bytes`, `strings`, `strconv`, `unicode/...`,
  `errors`, `fmt`, `io`, `regexp`, `sort`, `slices`, `maps`, `math`,
  `encoding/csv`). Not `time`: it reads the computer's time zone, so plugins
  parse dates with `pluginkit`;
- uses the parts of those packages that reach outside the given file:
  `fmt.Print*`, `fmt.Scan*`, the builtin `print` and `println`; or uses a dot
  import, which would hide them;
- uses `unsafe`, cgo, `//go:linkname`, or `//go:embed` outside `testdata`;
- has no `testdata/` with at least one dummy CSV and its golden output;
- is not listed in `plugins/registry.go`.

The check is written with the standard `go/parser` package (no new library).
Review is still needed; the CI check makes the review small.

### 5.4 Accounts

A file names its account in its own way (an institution name in the ME
export, the last four digits of a card, a branch and account number).
The plugin returns that string as `AccountRef`. The user's config maps each
`(plugin ID, AccountRef)` to an account. Unmapped refs stop the import and are
listed, so the user can add them. Real account refs live only in the user's
config, never in this repository.

### 5.5 First plugins

1. `mf_me`: Money Forward ME export (transactions and asset history). Its
   format was already written down from a real export (structure only; kept in
   the owner's private notes). `docs/plugins/mf_me.md` is made from those notes,
   without any counts or values from the real export, with dummy examples.
2. `smbc_card` (Sumitomo Mitsui Card), `sony_bank` (Sony Bank), `nomura`
   (Nomura Securities), in this order. **[Decided]** (the owner's own
   institutions) `nomura` reads the list of holdings first. The history of trades adds
   only dividends to it, and comes when a page needs them. **[Decided]**
   For each, the owner downloads a real CSV and runs
   `scripts/csv-shape.py` on it on their own machine. The script prints the
   structure (encoding, field kinds and lengths) and no values. The owner
   checks the output and gives it to the builder, who writes
   `docs/plugins/<id>.md` and made-up test data from it, before the parser is
   written. **Agents never open real files**: whatever an agent reads goes to
   its model provider. **[Decided]** Real files are never committed. Formats
   are never guessed: if no shape output is available yet, the plugin waits.
3. Other cards, banks, and pension accounts (`dc`), each in its own pull request, in the
   same way. **[Decided]** How to read an institution that has no file to download is
   decided when its turn comes. Until then its account is not followed (6.6).

## 6. Data model

The earlier data model stays, with these changes.

### 6.1 Principles

1. Keep the source: every row points to its import batch and source line, and
   the raw file is archived. This is for tracing and checking, not for
   rebuilding: v1 has **no rebuild command**. User judgments (categories,
   added matched rows) live only in the database, so the database is what gets
   backed up. **[Builder]**
2. Import is idempotent.
3. Money is integer. Native amount in minor units with its currency, and a
   JPY amount for all totals.
4. Facts and judgments are separate. Category and transfer are judgments, with
   who made them: `user`, `source`, `rule`, `history`, `ai` (6.8).
5. The closing period is calculated, never typed.

### 6.2 Tables (summary)

| Table | Notes |
|---|---|
| `accounts` | name, institution, `opened_at`, `closed_at`, kind (`bank`, `card`, `securities`, `pension`, `crypto`, `points`, `emoney`, `cash`, `real_estate`, `loan`), currency, `tax_wrapper` (`nisa_growth`, `nisa_tsumitate`, `tokutei`, `ippan`, `dc`, NULL), `is_liability` |
| `account_refs` | `(plugin_id, ref) → account_id` (mirrors the config) |
| `transactions` | see 6.3 |
| `learned_categories` | account, normalized description → category (6.8) |
| `learned_transfers` | account, normalized description: rows that are transfers (6.8) |
| `transfer_marks` | rows whose transfer mark is not from the file: by what kv remembers, or by the user for this row alone (6.8) |
| `bank_batches` | the files that a bank plugin read. Only their rows can be marked (6.8) |
| `category_rules` | rules that the user writes: priority, optional account, match type (`exact`, `prefix`, `contains`, `regex`), pattern, optional amount range, category, optional transfer flag. Built when there is a use for them (6.8) |
| `balance_snapshots` | account, date, native amount, `amount_jpy`, number of the account's rows on that date in the file, and if another file disagrees (6.6) |
| `holding_lists` | account, date. One complete list, also when it is empty (6.6) |
| `securities`, `holdings` | holdings: list, security, `tax_wrapper`, quantity (fixed scale integer), cost and value in yen. Cash in the account is a line too |
| `asset_class_snapshots` | migration data: date, asset class, yen. No account link. |
| `fx_rates` | date, currency, `rate_micro` (see 6.5). Where rates come from is decided with the first plugin that needs one; the aim is that nobody types them. |
| `import_batches` | plugin ID, file name, `file_sha256` (one batch per file, one more for each `--again`), file time, coverage, counts, for cards the payment month and if it is final. The archive path follows from the hash and the name |
| `final_statements` | the payment months that have a final file (6.4): plugin, month, and the SHA-256 of the file that the list was made from |
| `final_rows` | how often each `identity_key` is in the final file of a payment month (6.4) |
| `batch_accounts` | the first and last date of each account in each file, for the gap warning (6.7) |
| `cutover` | what `kv migrate confirm` stored (6.7): the ME period, the ME period rule, the date, the SHA-256 of the ME file, and if it is locked |
| `checked_rows` | the rows that the user marked as checked (6.9), and when. Only the user changes it |
| `web_sessions` | who is logged in to the page (10.3): hash of the session, hash of the key it was made with, end |
| `share_runs`, `share_items` | approved share runs (8): run ID, created, state; item ID → original description |
| `matched_rows` | rows not added because an equal row is stored (6.4): batch, line, parsed values, `added_at` when the user added it anyway |

### 6.3 `transactions`

| Column | Notes |
|---|---|
| `account_id` | |
| `date` | date of use, when the source has both use and posting dates |
| `amount` | minor units of `currency`. Negative = money out |
| `currency` | `JPY`, `USD`, ... |
| `amount_jpy` | integer yen. Equal to `amount` for JPY. For other currencies, see 6.5. NULL when no rate exists |
| `description`, `memo` | |
| `category`, `category_by` | the full name of the category (6.10), and where it comes from (6.8). No category = uncategorized; `category_by` is then NULL, or `user` if the user set it back. The tree itself is only in `kv.json` |
| `source_category` | the category text from the source, if any (ME), kept as it is |
| `is_transfer`, `include_in_totals` | the current values, used by all totals. A rule or the user can change `is_transfer`; the user can change `include_in_totals` |
| `source_is_transfer`, `source_in_totals` | the same two values as the source file gave them (ME). Never changed after the import. NULL when the source does not say |
| `period` | `YYYY-MM`, cached from the period function |
| `statement_month` | card rows only: the payment month (6.4) |
| `source_period` | migration rows only: the period label the source gave the row (for ME, from the file name), kept as it is. Used by the migration cutover and `kv verify` (6.7) |
| `plugin_id`, `external_id`, `identity_key` | see 6.4 |
| `import_batch_id`, `source_line` | |

### 6.4 Duplicates

**Importing is idempotent.** Files can be imported again, in any order and as
often as the user likes: the stored transactions are the same as after importing
each one once. kv decides only what it can know from the files. Anything else is
the user's decision. **[Decided]**

- **One exception: two files say different things about the same transaction.** kv
  cannot know which file is right, so the one imported first stays, and here the
  order matters. The report always counts these rows as "different", with their
  line numbers. This can happen in three ways:
  - the same `ExternalID` with changed contents (a row edited in ME between two
    exports). `kv verify` against the other file fails for that period;
  - rows without an ID that are equal by the rule below, but with other source
    flags (transfer, in totals). The flags are not part of `identity_key`:
    otherwise a changed flag would store the purchase twice;
  - a migrated asset total with another value.
  They are compared with the values as imported (`source_is_transfer`,
  `source_in_totals`), so a change by the user or a rule is never "different".
- Details that do not decide if rows are equal (memo, source category, line,
  batch) come from the file that was imported first.

**Same row in another file.** Weekly downloads overlap, so most rows of a new file
are already stored. **[Decided]**

- Two rows are the same when account, date, currency, amount, and normalized
  description are equal: `identity_key` is a hash of these. The date is the date of
  use when the file has two dates. Normalizing ignores spaces and the
  difference between full-width and half-width characters, and nothing else.
- For each key, kv counts `k` rows in the new file and `m` stored rows, and adds
  `k − m` rows if `k > m`, otherwise none. So two equal purchases in one file are
  both stored, and a purchase is not stored again next week. To choose which rows
  are missing, kv first pairs new and stored rows that also have the same source
  flags. It pairs the rest in a fixed order: new rows by line number, stored rows
  in the order they were stored. These pairs are "different". New rows left
  without a pair are added.
- A stored row counts whatever the user did to it. A row left out of totals does
  not come back with the next import.
- If the source has an `ExternalID`, only the ID counts: unique key
  `(plugin_id, external_id)`. A row with a known ID and changed contents is
  reported as "different from what is stored", with its line number. If one file
  has the same ID twice with different contents, the file is refused.
- **An import never changes a stored row** or a stored asset total (one value per
  date and asset class). The only exception is a category that kv worked out itself
  (6.8).

**Rows that were not added are never dropped silently.** The report counts them.
Rows without an `ExternalID` are also stored in `matched_rows`; `kv matched list`
shows them, and `kv matched add <batch>:<line>` adds one as a separate purchase.
kv first says how many equal rows are stored, and then does what the user says: a
wrong choice here can count a purchase twice, and that is accepted. **[Decided]**
One line of a file can be added only once, also after `--again`: a line that this
file already stored or listed with the same account, date, currency, amount, and
description is not listed a second time. This is also so when a fixed plugin gives
other flags: the line is still one purchase, and the report says "different".
**[Builder]**

**Card charges before and after they are final.** A card company shows the charges of a
payment month early, and can still change them. kv imports both kinds of file, because
waiting for the final one would show a charge that the user did not make weeks later.
**[Decided]**

- **Rows are compared only inside one payment month.** A purchase is charged in one month,
  but the files of two months can have the same dates of use. So the rule above counts, as
  stored rows, only those of the same payment month: a purchase that did not change is
  stored once, and two equal purchases that are charged in different months are both
  stored. **[Builder]**
- **A final file is the check of its month.** kv keeps how often each row is in the
  final file (`final_rows`). For each month with a final file, stored rows that are in
  totals and are more than that are "not in the final file". After every import, kv
  counts them for all months, and lists them to a person at a terminal. Such a row was
  cancelled, it moved to another month, or it changed; in the last two cases the
  purchase is now stored twice. The user decides, and can leave the row out of totals.
  kv does not remove it. Rows that the user added with `kv matched add` are not counted.
  **[Builder]**
- **A month has one final list.** A final file with other rows than the one imported before
  is refused: both cannot be right, and with both stored, the check would find nothing.
  This is the one case where the order of card files matters. The same rows in another
  file are fine. With `--again`, only the file that
  the list was made from can replace it, for example after a plugin was fixed. For any
  other file `--again` changes nothing about this rule. **[Builder]**
- A final file without any purchase is not known yet and is refused (the format document of
  the plugin says so). Until the plugin can read it, such a month is not checked.
- Otherwise the stored rows and the count do not depend on the order of the files.
- `kv matched` works inside one payment month too: which lines it lists, and how many equal
  rows it says are stored.

Two cases kv cannot see: **[Builder]**

- Two real, equal purchases on one day, each alone in a different file. Only one
  is stored. The user finds the other one with `kv matched list`.
- One purchase whose date, amount, or description the company changed between two
  downloads. Both are stored. The user leaves one out of totals. For cards, kv finds it
  when the charges are final (above).

A plugin gives every row an `ExternalID`, or no row. kv refuses a file that breaks
this, also compared with the stored rows of the same plugin: kv could not see that
a row with an ID is the one it stored without. **[Builder]**

**Same file again.** Two files are the same when the plugin, the bytes (SHA-256),
and what the plugin takes from the file name (`SourcePeriod`, `Coverage`, `Statement`,
account refs, and the dates of balances and holding lists) are equal. The bytes alone are
not enough: months without transactions are files with only a header, and equal for
every month, and so are two empty lists of holdings from different days. When the
same file comes again, kv says so and imports nothing. The user can still read it
again with `kv import --again <file>`, for example after a plugin was fixed: missing
rows are added by the rules above. Rows that were stored with wrong values stay, and
the user leaves them out of totals. v1 has no command to undo an import.
**[Decided]**

**All or nothing.** If one row cannot be read, or an account is not in `kv.json`,
nothing from that file is stored and the file does not count as imported. The
report names the line and the reason, without values. After the cause is fixed,
the user imports the same file again. Other files are not affected. **[Decided]**

**Inbox and archive.** **[Builder]** kv reads a file once and uses those bytes for
the hash, the import, and the archive copy (`raw/<sha256>/<file name>`; plugins
need the name). The copy is written before the database commit. A file leaves the
inbox only when the same file (as defined above) is committed as imported and is
in the archive. To remove it, kv first moves it aside, inside the data folder, and
checks its hash again. A file that was replaced in the meantime goes back to the
inbox. **A file is never renamed**, because plugins read the period from the name:
files are moved aside into a numbered folder each, and if the name is taken in the
inbox, the file stays there and the next run imports it from there. The report
names files that wait there. If kv stops halfway, the next run looks at files left
aside first, sees which of them are already imported, adds no rows for these, and
finishes the removal. kv never moves or deletes files outside its data folder.
Only one kv works in the inbox at a time; another one waits.

**What a report may say.** File names, account refs, lines, and counts. What a plugin
writes (an error, a remark) can have contents of the file, so kv shows it only to a
person at a terminal. Otherwise it says only which line it is. The same for days and amounts,
also the cutover date. A month may be there, because the names of the files have it.
**[Builder]**

**Settings and running programs.** A kv that is still running with an older `kv.json`
than the one taken over last stores nothing and says so. When kv takes over
`kv.json`, it checks under the write lock that the file is still the one it read, so
old settings never come back. **[Builder]**

**Account refs stay fixed once used.** After an import has used a ref, kv refuses
a `kv.json` that removes it or points it to another account: the same rows would
come in again under the new account. **[Builder]**

`identity_key` is stored for every row, also for rows with an `ExternalID`.
Those rows do not use it to find duplicates, but section 6.9 does.

Cross-source duplicates (the same purchase from the ME export and from a card
CSV) are avoided by the migration cutover (section 6.7), not by matching.

### 6.5 Totals and currencies

- Income, spending, and category totals use `amount_jpy` only, where `include_in_totals = 1` and `is_transfer = 0`.
- Conversion. A rate is "yen per **one major unit**" (for example 150.25 yen
  per 1 USD). It is stored as an integer in millionths of a yen
  (`rate_micro = 150250000`). Each currency has a fixed number of minor digits
  (ISO 4217: JPY 0, USD 2, EUR 2). Then
  `amount_jpy = round_half_away_from_zero(amount × rate_micro / (10^digits × 10^6))`,
  computed with `math/big` so it cannot overflow. Example: 100 cents
  (1.00 USD) at 150.25 → 150 yen. The rate is the one for the transaction date;
  if there is none for that date, the latest earlier rate within 7 days;
  otherwise NULL. **[Builder]**
- Rows with `amount_jpy` NULL are left out of totals. Every view that leaves
  rows out shows "N rows not converted" with a link to them.
- Transfers between the user's own accounts are not income or spending.
- The total of a major category has all its rows: those with a minor category and
  those without (6.10). Next to the minor categories, the rest is shown as its own
  line, 中項目なし, so that the lines always add up to the total. **[Builder]**

### 6.6 Assets

- **Balances come only from imported files.** Nobody types a balance.
  **[Decided]** A bank file has the balance after each row, a securities file the value
  of each holding.
- **Show what is there, and show how old it is.** kv never waits for complete
  data and never fixes a number for good. For any date it uses the latest value
  of each account on or before that date. When the user imports more
  data later, all pages, also for past dates, show the new result.
  **[Decided]**
- **Age is always visible.** **[Builder]**
  - Every balance is shown with its own date.
  - Every total says how old its oldest part is, and which account that is. A
    value more than 14 days older than the date shown is marked as old.
  - After `closed_at` an account is zero and is not marked as old.
- **Not every account has to be followed.** The user imports files only for the
  accounts that matter to them. **[Decided]** An account without a value on or before
  the date is not in the total and is never silently counted as zero: next to the
  total, the page says how many such accounts there are, with a link to their names.
  Accounts of a kind that is not an asset (`card`, `loan`), closed accounts, and those
  with an `opened_at` after the date are not in this number. **[Builder]**
- **No net worth in the first release.** It needs every debt, and the files do not have
  them all. The page shows total assets and calls them that. **[Decided]**
  - Next to the total, as information only, the page shows the card charges of the
    current period. They are never taken out of total assets.
- **One value for each account and date.** **[Builder]**
  - A bank plugin gives the balance after the last transaction of each day. It knows
    the order of the rows in its file. If the file does not show the order, it gives
    no balance for that day and a warning.
  - A file downloaded during a day has only the first part of that day. So for each
    account and date, the file with the most rows of the account on that date counts, in
    whatever order the files are imported. kv always keeps the highest number, also when
    the balance is the same. If two files have the same number and another balance, the
    stored one stays and kv reports it, as in 6.4.
  - This needs days that start at their first row. The oldest day in a file can be cut
    off at the start, so it gives no balance, unless `Coverage` has that day.
- **The balances check the rows.** **[Builder]** Between two balances of a bank account that
  follow each other, the amounts of the stored rows after the first date, up to and with the
  second, must add up to the difference. If not, a row is missing, is there twice, or has a
  wrong amount. After every import and `kv matched add`, kv counts these places for all
  accounts, and shows them to a person at a terminal with the two dates and the difference.
  It changes nothing.
  - A place is also fine if the rows add up without those that the user left out of totals. So
    the message ends when the user leaves out a row that is there twice, and does not start
    when a real row is left out. A row that the file itself leaves out of totals always counts
    here: it is in the balance of the bank.
  - **A balance is used only if its day is complete:** as many rows of the account are stored
    for that day as its file had. If more are stored, the balance can be from the middle of
    the day, and the check goes on to the next balance. The rows of that day are then in the
    longer stretch, so one that is there twice is still found.
  - **A balance that two files disagree on is not used** for the check: another file had the
    same number of rows for that day and another balance. kv still shows the one stored first,
    as above. A file with more rows for that day settles it.
  - In an ME account the check starts at the first balance on or after `cutover_date`. The bank
    rows from before it are not stored, and ME can have them on another day.
  - **Not checked is not the same as right.** kv says for each account from which day to which
    day the rows are checked. Rows up to and on the day of the first usable balance, and after
    the last one, are not.
  - It also finds most downloads that were left out, for files that do not say which days they
    cover (6.7). It cannot see missing rows that add up to zero, or that the rows the user
    left out of totals hide, because they have the same amount with the other sign.
- **Holdings are always a complete list.** The value of the account is the sum of its
  latest list. A security that is not in that list is sold and counts no more, and an
  empty list means zero. kv never takes the latest value of each security on its own.
  **[Builder]**
  - A plugin gives a list only if the file has everything in the account. If the file has
    only a part, or if this cannot be known, the file is refused.
  - NISA and taxable holdings of one securities account are in one list; each line has
    its own `tax_wrapper`. So nothing is left over when one of them becomes empty.
  - If two files have another list for the same account and date, the stored one stays
    and kv reports it, as in 6.4.
- **Nothing is counted twice.** An account has balances or holding lists, never both.
  Cash in a securities account is a line in its list. A file that would give an account
  the other kind is refused. **[Builder]**
- **Where the asset history comes from.** **[Builder]**
  - No ME asset history: balances and holding lists for all dates, also when a cutover
    is set.
  - ME asset history and a cutover: for dates before `cutover_date` only
    `asset_class_snapshots` (ME), from `cutover_date` on only balances and holding lists.
  - ME asset history without a cutover: only ME, and the page says so.
  - The cutover skips transactions only. Balances and holding lists from before it are
    stored, and can be the latest value of their account on a later date.
- **Change since an earlier date.** The default comparison is 7 days earlier;
  the user can switch to one month or one year earlier (same day number, or the
  last day of a shorter month). It does not depend on when the user last opened
  the page. **[Decided]**
  - If an account got no new value between the two dates, the view says "not
    updated" instead of a change of 0.
  - **If the two dates do not count the same things, the view says so** next to
    the change, and names what is on one side only. Otherwise the user would see
    a gain or a loss that never happened. This is the case when an account got
    its first value in between, and when one date is before the migration cutover
    (totals by asset class) and the other after it (accounts). ME counted
    every account it knew, so the total can fall at the cutover when some of them are
    not followed any more. The history line has a visible mark at the cutover and at
    each first value.
  - If there is no data at all on the earlier date, no change is shown.
  - kv does not split a change into market moves and money moved in or out. That
    would need every trade and deposit. **[Decided]**

### 6.7 Migration (ME) **[Builder]** unless marked

- **Categories.** ME categories are not reused as the app's tree. **[Decided]**
  The plugin passes the ME category (`major/minor`) in `Hints`; it is stored in
  `source_category`. The config maps each source category to an app category, by its
  full name (6.10).
  Mapped rows get `category_by = source`. Unmapped ones stay uncategorized if no
  other source in 6.8 gives them a category. What `kv review` shows of them is in 6.8.
  The mapping can be changed later and re-applied, because
  `source_category` is kept.
- **Default category tree.** The app ships a small default tree (6.10).
  **[Decided]**
- **ME periods.** ME files are split by ME's own closing period, which may not
  match the app's period settings. The plugin passes the label from the file
  name; it is stored in `source_period` and never recalculated. The app's
  `period` is still calculated for every row, so views use one rule. Users who
  want old and new periods to line up set the app's period to match ME's.
- **ME period settings.** The user writes ME's own period rule in `kv.json`
  (`migration.me_period.start_day` and `shift`, same meaning as section 7).
  The import checks that every ME row's date falls inside the range this rule
  gives for its `source_period`, and stops with a count of mismatching rows if
  not. Dates are never guessed from the transactions themselves.
- **Cutover.** The user sets one `migration.cutover` **ME period label** (for
  example `2026-11`). The app turns it into a date with the ME period rule:
  `cutover_date` = the start of the next ME period (for example the start of
  ME `2026-12`). Months with no rows are no problem, because no transaction
  dates are used.
- **The cutover period must be complete.** The ME file of the cutover period
  must have been exported after that period ended; otherwise its last days are
  in neither source. The ME files do not say when they were exported, so:
  - the user must confirm it with `kv migrate confirm` (person only). This
    stores, in the database, the cutover label, the ME period rule, the
    computed `cutover_date`, and the SHA-256 of the ME file for that period.
    If any of these changes (for example the ME period rule in `kv.json`), the
    confirmation no longer counts and the import asks again.
  - The ME file of that period is the one in the inbox, or else the one that was
    imported last for that period. If there is none, kv refuses to confirm. It also
    refuses if a row of the file is outside the period, because then the ME period
    rule in `kv.json` is wrong. This has to be noticed before the cutover is locked.
    For an imported file, kv reads the copy in the archive.
  - A file that looks like an ME file by its name or first line, but cannot be read,
    is never passed over: `kv migrate confirm`, `kv verify`, and every import that
    needs the cutover stop and name it. It can be the file of a missing month.
    What `kv migrate confirm` accepts is exactly what `kv import --inbox` takes. A
    link in the inbox is reported as refused.
  - Every ME row needs an ID. Without one, kv could not see if a row is missing or
    there twice.
  - **The cutover cannot be before ME rows that are already stored.** ME files can
    be imported while no cutover is set. `kv migrate confirm` checks every stored
    `mf_me` row: its `source_period` is not after the label, and its date is
    inside that period by the **current** ME period rule (which may have changed
    since the import). If not, it refuses: the new source would bring the same
    transactions again. The user then corrects the rule, chooses a later label,
    or starts again from an empty database. So a first try is best done in a
    separate data folder.
  - **The cutover is locked after first use.** Once any import that applied
    the cutover has been committed, kv refuses to start with a different
    cutover label or ME period rule, and `kv migrate confirm` refuses to confirm
    a new one. The stored `cutover_date` stays, also if a newer holiday calendar
    would give another day. It is also the border when kv checks which ME period a
    row is in. Rows already imported were filtered with the
    old date, and there is no cross-source matching, so a change could count
    transactions twice. In v1 the only way to change it is to start again
    from an empty database. Without a
    valid confirmation, `kv import` refuses to apply a cutover;
  - as a safety net, if the cutover file's modification time is before
    `cutover_date` (in Japanese time), kv refuses to confirm it (the file was
    certainly exported too early), and an import with such a file in the inbox stops. A later time is not proof, because copying a file changes it.
- **Purchases that arrive late.** Some purchases reach the card company weeks after the
  day of use. If they are from before `cutover_date` and ME did not have them yet when it
  was exported, they are in no source: the cutover skips the row in the card file. kv
  cannot see this, because it does not compare sources. The longer the period of the
  cutover is over when ME gets its last data and is exported, the fewer purchases are
  lost. The setup guide advises at least a month. That lowers the risk; it does not
  remove it.
- **No gap on the new side.** For each account with ME history, the import
  report warns when the new source's first row (or the plugin's `Coverage`
  start) is after `cutover_date`, so the user can download an earlier file. It
  warns with every import for that account while a day from `cutover_date` to the
  last covered day is missing.
  - Only the `Coverage` of the files says which days are covered. Rows that the
    cutover skips change nothing in this.
  - Without `Coverage`, a day with no purchase looks the same as a missing day. If
    no file of the account has it, kv only warns about the days from
    `cutover_date` to the first file that reaches it or starts later, and says
    that it cannot check the rest. Such a file never closes a gap between files
    with `Coverage`.
- **One rule that always holds.** In an ME account, every row from `mf_me` is
  dated before `cutover_date`, and every row from another source on or after it.
  Without a confirmed cutover, an ME account has rows from `mf_me` only. kv
  checks this over all stored rows of every ME account, inside the same database
  transaction, whenever rows, account refs, or the cutover change: for every
  import, `kv matched add`, `kv migrate confirm`, and when a changed `kv.json` is
  taken over at the start of a command. If the rule does not hold, nothing is
  stored, the old refs stay, and the command stops. So it does not matter in which
  order files, settings, and the cutover were changed.
- **How the cutover is applied.** At import time, with the same date for both
  sides:
  - `mf_me` rows with `source_period` after the cutover label are skipped.
  - For any other plugin, transactions of an **ME account** that are dated before
    `cutover_date` are skipped. Balances and holding lists are not (6.6).
  - An **ME account** is an account that an `mf_me` account ref points to in
    `kv.json`. This comes from the config, not from what is already in the
    database, so the result does not depend on import order (for example,
    when ME files and card files are in the inbox together).
  - If `kv.json` has `mf_me` account refs but no valid cutover yet, a file
    from another plugin that has **any** row for an ME account is not imported
    at all (no batch is committed, so its hash is not recorded). The report
    says the cutover is missing. After the cutover is set and confirmed, the
    same file can simply be imported again. Accounts that are not ME accounts are not limited.
  - Every skipped row is counted in the import report, never silent.
  When the cutover is decided is the user's choice; the app does not assume one.
- **If ME stops in the middle of a period,** for example when the paid plan ends, the
  cutover is the last period that is complete. The rows of the unfinished one are
  skipped, and the files of the bank and the card bring these days. An account without
  such files has no rows after the cutover.
- **Verify.** `kv verify mf_me <folder>` compares the database with the export
  files, for every ME period up to the cutover. For each `source_period`, both
  sides must have exactly the same rows: ID, date, account, amount,
  `source_in_totals`, and `source_is_transfer`, compared row by row and not only
  as sums, so two errors cannot cancel out. For asset history, the total of each
  asset class on each date must be the same.
  It uses only values that nobody can change after the import. So a user who
  leaves a row out of totals, or a rule that marks a transfer, never makes a
  correct migration fail.
  The output contains only pass/fail per period and the kinds of difference
  (missing, extra, changed) with their number, so it can be shared without
  showing data. Errors are written to the other output (stderr) and can have names.
  Both the transactions and the asset history are read at one point in time.

### 6.8 Where a category comes from

kv takes the first of these that gives a category. If none does, the row stays
uncategorized, and `kv review` lists it.

| | `category_by` | Source |
|---|---|---|
| 1 | `user` | the user set it on this row. Nothing else ever changes it |
| 2 | `source` | the category in the file, by the mapping in `kv.json` (6.7) |
| 3 | `rule` | what the user chose before for the same account and the same normalized description (a **learned category**) |
| 4 | `history` | what ME said for the same account and the same normalized description |

Later, hand-written rules come between 3 and 4, and accepted AI answers (8) after 4
as `ai`.

- **Learning from a correction.** When the user sets the category of a row, the row
  gets `category_by = user`, and kv remembers it for the same account and
  description. Rows imported later get it. **[Decided]**
- **It also fills the gaps.** Stored rows with the same account and description that
  have **no** category get it too, as `rule`. Not a row that the user set to
  uncategorized. A row that already has a category is never changed by this.
  **[Decided]**
- A later correction for the same account and description replaces what kv remembers.
  Setting a row back to "uncategorized" makes kv forget it; the row then stays
  uncategorized until the user sets it again. **[Builder]**
- **History.** For a row that is not from ME, kv looks at the last three ME rows (all
  of them, if there are fewer) with the same account and description, without
  transfers. If the mapping gives the same category for all of them, the row gets it.
  If they differ, or one has no mapped category, it stays uncategorized: a shop that
  sells everything gets no guess. **[Decided]** (the idea) + **[Builder]** (the exact
  rule)
  - "Last" is by date, then by the row's ID in ME.
  - History is only what the ME file said: the mapped `source_category`, and
    `source_is_transfer` for "without transfers". What the user or a rule changed on an
    ME row later does not count here, so it never changes the category of other rows.
  - The same shop can be written differently in ME and in a card file. Then history
    gives nothing.
- **Transfers get nothing from 3 or 4**, whether they are already stored or imported
  later, because they are in no total. kv decides the transfer mark first. If the mark
  of a row changes later, kv works out 3 and 4 again for that row. The user can still
  set a category by hand. **[Builder]**
- **The order of imports does not matter.** After every import of an ME file, and when
  the mapping in `kv.json` changed, kv works out `source` and `history` again for all
  rows that have no category or one of these two. A row that loses its category this
  way gets the learned one, if there is one. A row keeps `history` as long as history
  still gives a category, also when kv has learned another one since. This changes only
  what kv worked out, never the facts from the file. **[Builder]** Three limits:
  - Two ME files that give the same row another category: the one imported first stays,
    as in 6.4, and history follows it.
  - A correction by the user is not an import. It fills the rows that have no category
    at that moment, so it matters if ME history came before or after it: a row that
    already had `history` keeps it, and a row filled as `rule` keeps that.
  - A row that loses `source` or `history` and gets the learned category keeps it, also
    if a later ME file or mapping would give the old one back. So after a correction, the
    order of ME files can decide between what the user chose for the shop and what ME
    said. The move imports all ME files first, so this is rare.
- **Marking transfers.** Money between the user's own accounts is in no total, but a bank
  file does not say which rows these are. The user shows kv one of them:
  `kv transfer <row>`. **[Decided]**
  - kv marks this row and all others with the same account and normalized description, and
    remembers it for rows that come later. `kv transfer <row> --off` takes it back for all
    of them, and `kv transfer` alone lists what kv remembers, with the newest row of
    each.
  - **No spending disappears unseen.** The same description can stand for a transfer and for
    spending, for example two payments to different people. So: **[Decided]**
    - Before it changes anything, kv lists the rows that get the mark or lose it, with date
      and amount, and asks. It changes exactly these rows. If others came in the meantime, it
      changes nothing and says so.
    - `kv transfer <row> --only` marks one row, and kv remembers nothing. With `--off` it takes
      the mark from one row. What was set with `--only` stays when the other rows change,
      until the user names that row again.
    - After every import and `kv matched add`, kv says how many new rows got the mark from
      what it remembers, and lists them to a person at a terminal.
  - Only rows that a plugin of the kind `bank` read, whatever kind the account in `kv.json` has.
    So a purchase in a card file can never get the mark, and rows from ME stay as they are.
    If the bank file itself says if a row is a transfer, that stays too.
  - The number of a row is in `kv review` and on the page (10.1).
  - A row that loses the mark gets the category that a new row would get now (3 before 4), also
    if it had another one before the mark. One that the user set stays all the time.
  - A row without a description can be marked, but kv remembers nothing from it.
  - kv never marks a row because it looks like a transfer: a wrong guess would hide
    spending.
  - **The payment of a card is a transfer only if kv gets the files of that card.** Then the
    purchases are counted, and the payment would count them twice. Without the files, the
    payment is all that kv sees, and it has to stay spending. When the files of the card come
    later, the user marks the payment then. **[Decided]** kv does not know which files belong
    to a payment. If those of one month are missing, the list after the import is where the
    user can see it.
- **Category and transfer are two separate decisions.** Setting a category never
  changes `is_transfer`, and hand-written rules are looked up twice: once for the
  transfer mark, once for the category. So a learned category can never stop a card
  payment from being seen as one. **[Builder]**
- **`kv review`** lists rows without a category that count in totals: no transfers,
  and nothing that is left out of totals. Rows with the same account and description are
  one line, with their number and the newest row. The newest line is first. It shows 20
  lines and says how many more there are; `--all` shows all. It also names the ME
  categories of these rows that the mapping does not have. **[Builder]**
- **A row without a description** is from no known shop: kv learns nothing from it, and
  history says nothing about it. **[Builder]**

### 6.9 Spending to check

A row is listed until the user marks it as checked, if it is spending (money
out, not a transfer), is dated on or after `check.from`, and has at least one
reason: **[Decided]** (the three reasons and the exception) + **[Builder]**
(exact rules)

| Reason | Rule |
|---|---|
| Large | the amount is `check.large_amount` yen or more [10,000], or the yen amount is unknown (no rate) |
| New merchant | no earlier spending (see below) has the same normalized description, in any account and at any amount. A row without a description is always listed |
| Repeated | two or more rows have the same `identity_key` (6.4: account, date, currency, amount, normalized description), also if one of them is left out of totals. All of them are listed |

- **Earlier spending** is money out with an earlier date that is no transfer and counts
  in totals. Migrated rows are part of it. A row that the user left out of totals, for
  example a cancelled purchase, does not make a shop known and is no monthly payment.
  If it was checked makes no difference.
- **Exception for monthly payments** (for example rent). A row is not "large" if
  each of the two periods before it has earlier spending with the same account and
  normalized description, and its yen amount is within 10% of such a row in the
  previous period. So a payment that jumps is listed again. The other two
  reasons still apply. A row without a description or without a yen amount is no
  monthly payment.
- `check.from` defaults to `cutover_date`. Without a migration there is no
  default: the user sets the date in `kv.json`. Without it `kv serve` does not start,
  and `kv config check` says so; all other commands work. It never depends on when or
  in which order files were imported.
- Rows that were not added because an equal row is stored (6.4) are not in this
  list. `kv matched list` shows them.
- Reasons are calculated from the stored rows, so the order of imports does not
  matter. "Checked" is stored and never removed by an import.
- Checking a row, changing its category, and leaving it out of totals are three
  separate things. None of them does another. So a row that is left out of totals
  stays in this list until it is checked.
- The same shop can be written differently in the ME export and in a card file.
  So more rows than usual can be listed as new merchants in the first weeks
  after the cutover. kv does not try to match similar names.
- Merchants can send a charge months late, so the list does not depend on the
  current period.

### 6.10 Default category tree

Few categories, so that a weekly look shows quickly where the money went. A minor
category exists only where the difference matters. The names are Japanese, because
the pages are. **[Decided]**

| Major | Minor (`/` separates them) | What it is for |
|---|---|---|
| 収入 | 給与・賞与 / 利子・配当 / その他 | income |
| 食費 | 食料品 / 外食 | groceries; eating out |
| 日用品 | | things used up at home |
| 住まい | 家賃・ローン / 水道・光熱 / 家具 / 家電 | rent or mortgage; water, power, gas; furniture; appliances |
| 通信 | | phone and internet |
| サブスク | | services that renew by themselves, so that a forgotten one is seen |
| 交通 | | train, bus, taxi |
| 車 | ガソリン / 駐車場 / 高速 / 点検・車検 / 保険・税 / その他 | everything a car costs, in one place, also its insurance and tax |
| 健康・医療 | | |
| 衣服・美容 | | |
| 趣味・娯楽 | 旅行 | trips, because one trip can hide all other changes |
| 教育 | 学校 / 塾・習い事 / その他 | school, cram school, lessons |
| 学び | | one's own books and courses |
| 交際 | | gifts, going out with others |
| 税・保険 | 税・社会保険 / 民間の保険 | not those of the car |
| その他 | 特別な支出 / 使い道不明の現金 | rare large costs; cash with unknown use |

- It is only a start: the user changes the tree in `kv.json`. **[Decided]** A tree in
  `kv.json` replaces all of the default one. **[Builder]**
- "Uncategorized" is not a category. Such a row has no category, and `kv review`
  lists it (6.8). **[Decided]**
- A transfer between own accounts, or a card payment, is not a category either: it is
  the `is_transfer` flag (6.8). **[Decided]**
- A row can have a major category without a minor one, for example when an ME category
  says no more than 食費. Such a row is categorized: `kv review` does not list it, and
  `kv share prepare` does not collect it (8). **[Builder]**
- **A category has one full name**, and it is written the same way everywhere: in
  `kv.json`, in commands, in rules, and in AI answers. A minor category is always
  `major/minor`; a name without `/` is a major category. So `その他` is the major one,
  and `車/その他` is a minor one. A name cannot contain `/`, and a name that is not in
  the tree is refused; kv never guesses. `none` and `未分類` cannot be names, because
  `kv categorize` and the page use them for "uncategorized". The one exception is the old name in
  `category_changes`, which must not be in the tree (9). **[Builder]**
- There is no fixed or variable cost type yet. Only budgets would use it, and they are
  not in the first release (2). **[Builder]**

## 7. Closing period

A period is a marker for grouping income and spending, for example from payday to
payday. **Nothing is closed or locked at its end.** The current period is shown
while it is still running, and past periods change when more data arrives.
**[Decided]** (The only thing that is locked is the migration cutover, 6.7,
because a change there could count transactions twice.)

The user sets **[Builder]** (defaults in brackets):

- `period.start_day`: 1–28 [1]
- `period.shift`: what to do when the start day is a Saturday, Sunday, or
  Japanese national holiday: `none`, `previous_business_day`,
  `next_business_day` [`none`]

The label of a period is defined by `start_of` below: it is the month in
which the **unshifted** period ends. The shift moves the start date only; it
never changes which label a period has. So labels never collide and never skip,
even when a shifted period ends in the next calendar month. Example:
`start_day = 1`, `shift = next_business_day`: 2026-02-01 and 2026-03-01 are
Sundays, so `2026-02` runs from 2026-02-02 to 2026-03-01.

```
start_of(label YYYY-MM):
    d = start_day of the month before YYYY-MM   (if start_day = 1: day 1 of YYYY-MM)
    move d by the shift setting while d is Sat, Sun, or a holiday
    return d
period_of(date) = the label L where start_of(L) <= date < start_of(L + 1)
```

Example config, payday on the 25th: `start_day = 25`,
`shift = previous_business_day`. Test cases for this config:

| Label | Start | End |
|---|---|---|
| 2026-10 | 2026-09-25 (Fri) | 2026-10-22 |
| 2026-11 | 2026-10-23 (Fri; 10-25 Sun) | 2026-11-24 |
| 2026-12 | 2026-11-25 (Wed) | 2026-12-24 |
| 2024-03 | 2024-02-22 (Thu; 02-25 Sun, 02-24 Sat, 02-23 holiday) | 2024-03-24 |
| 2018-12 | 2018-11-22 (Thu; 11-25 Sun, 11-24 Sat, 11-23 holiday) | 2018-12-24 |

Holidays come from the Cabinet Office holiday CSV, copied into the repository
as UTF-8 and updated once a year. A date beyond the last year in the file is an
error, never a guess. **[Assumption]** The file can be redistributed with
attribution; check its license text before adding it. If it cannot, the user
puts the file into the data folder (`kv holidays import <file>`), and the
period function reads it from there. Holidays are not computed by rule.
**[Builder]**

## 8. AI assistance and data sharing **[Decided]**

- Parsing, dedupe, and categorizing are done by app code. AI is optional.
- AI may help only with rows that the rules could not categorize.
- What may be shown to an AI is fixed in code as a field allowlist.
  The default and only v1 allowlist is **`description`**. No amounts, dates,
  accounts, or memos.
- **The AI also sees the names of the categories**, because it has to choose from
  them. **[Decided]** They can be the user's own names, so they are part of what the
  user approves.
- Sharing is a three-step flow. **The user sees and approves the exact text
  before an agent can read it.** **[Decided]** (consent per run) + **[Builder]**
  (the flow)
  1. `kv share prepare` (person only, refused in agent mode) collects the
     unique descriptions of uncategorized rows and shows them in the terminal,
     already filtered:
     - rows marked as transfers are left out (bank transfer descriptions often
       contain people's names);
     - every run of 4 or more digits is replaced with `####` (card, account,
       and phone numbers);
     - descriptions matching the user's exclude patterns in `kv.json` are left
       out.
     The user removes anything else they do not want to share (for example a
     person's name without digits) and approves. The same preview shows the full
     names of all categories. They are approved together or not at all: a name that
     the AI should not see has to be changed in `kv.json` first. kv stores the items
     and these names as a **share run** with an ID. Each approved item gets a short
     ID that is valid only in that run, and kv keeps the mapping from item ID to the
     original description locally.
  2. `kv share show <run>` prints only the approved names of categories and the
     approved items, as JSON
     (`{"categories": ["食費/外食", ...], "items": [{"id": "a1", "text": "店舗 ####"}, ...]}`).
     Both come from the run, not from the current `kv.json`. This is the only command
     that prints description text in agent mode. Runs older than 24 hours, or
     already answered, are refused.
  3. `kv share answer <run> <file>` takes answers as `item ID → category`, with the
     full name of the category (6.10). If one name is not in the tree, nothing of the
     file is stored, and the run stays open, so a corrected file can be sent. The
     error has only the number of such names.
     kv maps each ID back to its original description locally, so two
     descriptions that look the same after masking still get their own
     answers. Answers are stored with `category_by = ai` and become rules only
     after the user accepts them (`kv review accept`).
- kv itself never sends anything anywhere. Users without an agent can run
  `kv share show` and paste the output into any AI by hand.
- Later: a user setting may add `amount` to the allowlist, by the user's own
  choice. Not in v1, but the allowlist is the single place to change.
- Skills in `skills/` (SKILL.md) let any AI agent run the routine by
  calling `kv` commands. A skill never reads CSV files or the database directly.
- **Agent mode.** Skills run every command as `kv agent <command>`. In
  this mode, every command, including its error messages, prints only counts,
  statuses, period labels, import batch IDs, share run IDs, and pass/fail.
  It never prints amounts, dates, descriptions, memos, account names, **file
  names, or paths** (file names can contain account names or dates; batch IDs
  are used instead). `kv share show` is the only exception, under the rules
  above.
- **An agent may not make decisions for the user.** `kv agent` has only these
  commands: `import --inbox`, `share show`, `share answer`, `status`, and
  `config check`. Nothing else exists there, also commands added later, until
  this list names it. So an agent can suggest a category, but only a person can
  accept it, set one by hand, create a rule, add a matched row, or see
  the web key. **[Builder]**
- **How an agent is kept in agent mode.** **[Builder]**
  - All commands outside `kv agent` are for a person. They refuse to run without
    an interactive terminal, except `kv serve`, and `kv import --inbox` for
    scheduled runs.
  - The docs give a ready permission example for the agent: allow `kv agent *`
    and refuse every other `kv` command, `KV_DATA_DIR`, the inbox folder, and the
    web address. Setting this up is a condition for using the skills, and each
    skill says so first.
  - The limit is stated openly: a program that may run any command as the owner's
    user account can read the files directly, and kv cannot stop it. Users who
    want a hard border run the agent under another user account or in a container
    that cannot see the data folder. There it cannot run `kv agent` either; the
    user passes it the output of `kv share show` by hand.
- **No file names on the input side either.** In agent mode, `kv import` takes
  no file arguments: only `kv import --inbox`, which imports every file in the
  inbox folder and reports batch IDs. How files get into the inbox (the user,
  or the user's own download tooling) is outside kv.

## 9. Configuration **[Builder]**

Two places, with one clear owner each:

| Where | What | Changed by |
|---|---|---|
| `kv.json` in the data folder | Setup that rarely changes: accounts, account refs, category tree, source-category mapping, period settings, `check.large_amount` and `check.from`, `web.public_url`, migration cutover and ME period rule, AI allowlist and share exclude patterns | The user edits the file. The app **never writes it**. |
| Database | Everything that happens during use: hand-set and learned categories, rules, "checked" marks, rows left out of totals, FX rates, accepted AI answers, matched rows that were added | `kv` commands, and the three web actions in section 10 |

- JSON needs no new library. `kv config check` validates the file; the app
  refuses to start with an invalid config. Changes are applied on the next run.
- **A category in use never disappears without a word.** If stored rows, rules, or AI
  answers use a category that is no longer in the tree, kv refuses the new `kv.json`,
  changes nothing, and lists these categories with the number of rows, rules, and
  answers (in agent mode only the numbers). To rename a category, or to merge it into
  another one, the user says where it goes:
  `"category_changes": {"食費/外食": "食費/外で食べる"}`.
  - On the next run kv moves everything that uses the old name, in one transaction.
    `category_by` stays the same, and learned rules go on working.
  - The old name must be gone from the tree, and the new one must be in it. Each
    category needs its own entry, also the minor ones of a renamed major category.
  - An entry can stay in the file. It does nothing when nothing uses the old name.
  - kv applies a changed mapping (6.7) first. So a category that only the old mapping
    used is not in use any more, and can go without an entry.
- Users can keep `kv.json` in their own private repository.
- `kv export` writes the database contents the user entered (rules, FX
  rates, hand-set categories, "checked" marks, rows left out of totals) to JSON, for the user's own backup.

## 10. Views (web)

Server-side `html/template`. The page text is Japanese. **[Builder]** The layout
was agreed with the owner on a clickable prototype with made-up data, using
familiar parts of Money Forward ME. **[Decided]**

### 10.1 Pages

| ID | Page | Content |
|---|---|---|
| V0 | Home | Left: total assets, change, history line, breakdown (V4). Right: spending to check (6.9), income and spending of the current period |
| V1 | Income and spending | By period, last 6–12 periods |
| V2 | Income and spending | Spending by category, compared with the previous period and the same period last year. A major category shows its minor ones and 中項目なし (6.5). Each line opens its rows in V6 |
| V3 | Assets | Total assets (6.6). History as a line (3 months, 6 months, 1 year, all) and as a table (date × asset class) |
| V4 | Assets | Breakdown by asset class or by account, as a pie chart with a table next to it. NISA and taxable shown separately |
| V6 | Transactions | One period. Columns in the order ME users know: in totals, date, description, amount, account, category, checked, and last the number of the row for commands. Filters: to check only, category (a major one includes its minor ones; 中項目なし and 未分類 can be chosen), account, text in the description |

V5 (budget vs. actual) is not in the first release.

- **V6, the details.** **[Builder]**
  - It opens with the newest period that has rows. The number of rows to check is
    always shown. "To check only" shows them **from all periods**, because a charge can
    come months late (6.9). A row has its reasons next to it, in words.
  - Card rows that are not in the final file (6.4) have a mark, and can be shown alone,
    also from all periods. This is the place to leave them out of totals.
  - Above the list: how many rows, money out and money in of the rows that are shown,
    by the rules of 6.5, and the number of rows without a yen amount, with a link that
    shows only these.
  - The memo is under the description: for a card it says who used it, and the price in
    foreign money. The text filter does not look at it.
  - 未分類 are rows without a category that are no transfers. The text filter ignores
    what 6.4 ignores in a description, and upper and lower case.
  - **No address says what the user looks at**: no text of a search, no category, no account,
    also not after a change, and none of them in the title of the page. Browsers keep both in
    their history, and some send it to an account on the internet. These three filters are
    sent by `POST`; kv keeps them in memory under a random number, and only that number is
    in the address. When kv does not know the number any more, the page asks to choose the
    filters again. Besides such numbers and the IDs of rows, an address has only the period
    and fixed words of kv ("to check only"). Links from other pages to V6 follow the same rule.
  - Until V0 exists, `/` leads to V6.
- **Drill-down.** Total → asset class or account → holding. Every level has the
  same parts: amount, change, history line, and what it consists of. A slice of
  the pie opens the same page as its row in the table. Holdings also show
  profit or loss in yen and percent when the source gives the cost.
- **The pie chart** shows assets only. The table next to it
  has every number, so nothing depends on color or on hovering.
- **The history line** does not start at zero, so that small changes are
  visible. The page says so.
- Made for a computer screen first. On a phone it must be readable, with no
  separate design.

### 10.2 What the web can change

Only three things: mark a row as checked (and undo it), change a row's category
(6.8), and leave a row out of totals (and undo it). **[Decided]** Everything
else, including import and setup, stays in the CLI. The transfer mark cannot be
changed here, and a transfer cannot be put into totals. Its category can be changed, as
with `kv categorize`: these are two separate decisions (6.8).

**Undo of a category.** **[Builder]** Setting a category also fills other rows of the
shop (6.8), and a second correction does not change these. So after a wrong click, setting
the right category is not enough. The page says how many rows were filled, and offers to
take the last change back: the row, what kv remembered for the shop, and the filled rows
are as before, each with where its category came from.

- An undo belongs to one change. Only the last change on the page can be taken back, once,
  and until `kv serve` ends. An older page in another tab cannot take back a newer change.
- In the same database transaction kv first checks two things. If one is not so, the undo is
  refused and changes nothing:
  - No category was set since, on the page or with `kv categorize`, and no transfer was marked
    with `kv transfer`. For this the database
    has a counter that goes up each time. To compare categories is not enough: they can be
    changed and changed back, and then the last decision of the user would be lost.
  - The shop has the same rows with the same categories and sources, and the same
    remembered category. So an import that adds a row to the shop, or changes a category in
    it, ends the undo. An import that changes nothing in the shop does not, for example the
    same file again.

Everything on the page works without scripts. One small script of kv itself only saves
clicks.

Because the web can now write **[Builder]**:

- Changes are made only by `POST`. A `GET` never changes anything.
- Requests from other sites are refused with Go's
  `http.CrossOriginProtection` (standard library), with no trusted origins and
  no bypass. It only stops other web pages in the owner's browser, so the session
  in 10.3 is needed as well.
- Pages cannot be put in a frame and load nothing from other sites
  (`Content-Security-Policy: default-src 'self'; frame-ancestors 'none';
  form-action 'self'; base-uri 'none'`).
- Descriptions come from files, so they are always escaped by `html/template`.
  In scripts they are used as text, never as HTML.
- After a change the browser goes back to the same list. The address for that is made
  from the checked filters, never taken from the request as it is.
- If `kv.json` changed while `kv serve` runs, every page and change is refused with the
  request to start it again. kv compares the file itself at every request, so this does not
  need another kv that has taken the change over.

### 10.3 Access **[Builder]**

- Default address `127.0.0.1:8080`.
- **Every page and every change needs the owner's key.** Being able to reach the
  port is not enough: other programs, other users of the computer, and other
  devices on the network can reach it too.
  - kv creates a random 256-bit key in the data folder (mode `0600`) on the first
    `kv serve`. `kv web-key show` prints it and `kv web-key reset` replaces it.
  - The owner enters it once per browser. The browser then gets a session cookie
    (random, `HttpOnly`, `SameSite=Strict`, `Secure` when served over HTTPS) that
    ends after 90 days, on log-out, or when the key is reset. kv stores only a
    hash of it, and with which key it was made. So a reset ends every session at once,
    also while `kv serve` is running.
  - Without a session, only the log-in page answers, and its style sheet and script,
    which contain no data. The key is never accepted in a URL.
  - `kv serve` prints its address and nothing else, never the key, and keeps no log of
    requests. Pages are sent with `Cache-Control: no-store`.
  - The limit: browsers send a cookie to every port of the same host. A malicious
    program that has its own web server on this computer, and that the owner opens in the
    same browser, can get the session. kv cannot prevent this.
- **Plain HTTP only on the computer itself.** On a non-loopback address kv starts
  only with a TLS certificate and key (`--tls-cert`, `--tls-key`); otherwise it
  refuses to start. There is no option to turn this off.
- For other devices the simple way is a proxy on the same computer that adds
  HTTPS and passes requests to the loopback address (for example
  `tailscale serve`). The user sets its address in `kv.json` (`web.public_url`,
  must be `https://`). It is added to the allowed hosts, and cookies for that host
  are always `Secure`. Forwarding headers are not trusted.
- The server checks the `Host` header of every request against the bound
  address and an allowlist, to block DNS rebinding.

## 11. CLI (sketch)

```
kv import [--plugin <id>] [--again] <file>... [--dry-run]   # person only
kv import --inbox [--dry-run]                     # all files in the inbox folder
kv matched list [<batch>] | add <batch>:<line>   # rows not added (6.4)
kv review [--all]             # uncategorized rows (6.8)
kv share prepare               # person only: preview, edit, approve (section 8)
kv share show <run>            # approved names of categories and approved items only, as JSON
kv share answer <run> <file>   # item ID → category answers, stored as ai
kv review accept               # person only: accept AI answers, optionally as rules
kv categorize <row> <category>   # hand-set a category by its full name (6.10); learns for later rows (6.8)
kv transfer [<row> [--only] [--off]]   # person only: mark transfers, or list what kv remembers (6.8)
kv rule add|list|rm ...
kv fx set <currency> <date> <rate>   # only if no file has the rate (6.2)
kv export
kv status                     # which balances are old, rows to review and to check
kv migrate confirm            # person only: the cutover ME period was fully exported
kv verify mf_me <folder>      # person only: compare DB with the ME export
kv config check
kv agent <command>            # the few commands an AI agent may run (section 8)
kv serve [--addr 127.0.0.1:8080] [--tls-cert <file> --tls-key <file>]
kv web-key show | reset       # the owner's key for the web (10.3)
```

## 12. Deployment

- On a Mac: run the binary.
- On a home server: Docker. Build from `golang`, run on
  `distroless/static:nonroot`, read-only root file system, all capabilities
  dropped, data folder mounted. kv listens on the loopback address only, so the
  container uses the host's network, or shares its network with the container of
  an HTTPS proxy (10.3).
  An example `compose.yaml` is in the repository. Real deployment files with
  paths and network settings belong in the user's private repository.

## 13. Tests

| Test | Data |
|---|---|
| Period function | table above + the `start_day = 1`, `next_business_day` example + every weekend and holiday case from 2014 to the last calendar year, for each shift mode; labels are continuous (no gap, no overlap) |
| Each plugin | dummy CSV in `testdata/` + golden output |
| `mf_me` plugin | quotes, commas and line breaks inside values, empty description, 0 yen, header-only file, IDs of different lengths |
| Migration | `kv verify` still passes after a row is left out of totals and after a rule marks a transfer; cutover without `kv migrate confirm` refused; cutover before stored ME rows refused, also when only the ME period rule changed; an account that becomes an ME account when it already has rows from a new source; two errors in one period that cancel out in the sum make verify fail; confirmation no longer valid after the cutover label or the file changes; ME and card files in one `--inbox` run give the same result in any order; a file with any row for an ME account is refused as a whole while no cutover is set, and imports fine after the cutover is confirmed; confirmation no longer valid after the ME period rule changes; after a committed import that applied the cutover, a changed cutover is refused; cutover file modified before `cutover_date` refused; ME row outside its ME period stops the import; gap warning when the new source starts after `cutover_date`, repeated until every missing day is covered; not ended by a file that ends before `cutover_date` |
| Duplicates | same file twice (told, nothing added), also with `--again`; two header-only files for different periods are two files; after `--again`, a matched row is not listed or added twice; a plugin fixed in between, then `--again` adds only the missing rows; overlapping files, in every order and repeated, give the same rows; two equal purchases in one file, and in two files (one stored, the other added with `kv matched add`, once only); a row left out of totals does not come back; a known `ExternalID` with the same and with changed contents, and equal rows without an ID but with other source flags (reported, first one stays, in both orders of the files); same amount in different currencies is not a duplicate; one unreadable row or unknown account stores nothing, and the same file goes in after the fix |
| Card charges before and after they are final | a purchase in both files of a month is stored once, also when the shop is written in full-width letters in one of them; two equal purchases in the files of two months are both stored, in every order, and none is counted; one that is only in the earlier file is counted; one that moved to the next month is stored twice and counted once; a changed amount (both stored, the old one counted); two equal purchases, one of them cancelled (one counted); a counted row that is left out of totals, and one added with `kv matched add`, are not counted; two earlier files and a final one, in every order (same rows, same count); the count is there again after an import for another month; rows that the cutover skips are not counted; a second final file of a month with a changed amount, with one row more, and with one row less (refused, nothing changed, in both orders), and one with the same rows in another order (taken); after the plugin was fixed, `--again` with the file that the list was made from (replaced) and with another file that had the same rows (refused, if its rows differ now); `--again` with a final file that was never imported and has other rows (refused); without a terminal only the number |
| Currency | JPY, USD with a rate, USD without a rate (left out, counted) |
| One value for each account and date | two balances on one day, with the file sorted either way (the last one counts); three files of one day with 1, 2, and 3 rows, where the first and the last have the same balance, in every order (same result); the oldest day of a file, with and without `Coverage`; same number of rows and another balance (stored one stays, reported); a security that is sold is gone from the total; everything sold (empty list, zero); an empty list, a full one, and the same empty file again with a later date in its name (zero at the end); a list with only the taxable holdings after the NISA ones are sold; a file with only a part of the holdings refused; an account with balances gets a holding list, and the other way round (refused); the day before the cutover, the cutover day, a bank file with a transaction and a balance from the day before it (the transaction is skipped, the balance counts from the cutover on), ME without a cutover, a cutover without ME asset history, and no ME at all |
| Balances check the rows | everything fits; a download left out, and imported later; a row stored twice because the bank changed its description; a row added with `kv matched add`; the second one left out of totals (fits again); a real row left out of totals, and a transfer (fit); the first file ends in the middle of a day and the second one starts there (no difference reported, in both orders); two files with the same number of rows on a day and another balance, because a row of an earlier day came late (no difference reported, in both orders), and a third file with more rows of that day; an ME account starts at the cutover, with a balance from before it, and before and after the ME files are imported; an account without ME starts at its first balance; an equal row added on the first or the last day (said to be not checked); missing rows that add up to zero (not found); same result for any import order; without a terminal only the number |
| Marking transfers | marks the equal rows of the account, stored and imported later; not another account, not another description, no row from ME, none that a card plugin read, also if its account is a `bank` in `kv.json`, and none where the bank file says if it is a transfer (refused, and not marked by what kv remembers); two payments with the same description, one of them spending: both are listed before the mark, "no" changes nothing, `--only` marks one and the next import marks none, and it stays when the others change; an import lists the rows that got the mark, without a terminal only the number; a learned category and one from history go away with the mark, and without it the row gets what a new row would get, also when kv has learned another category than the one from history; one that the user set stays; the same for a row that is added with `kv matched add`; a row without a description only itself; a purchase in a card file and its payment in the bank file count once |
| Total assets | a value from before the date is used and its age shown; exactly 14 and 15 days old; a value imported later for a past date changes that date and later ones, not earlier ones; an account without a value (not in the total, counted next to it, its name behind the link); a card, a loan, a closed account, and one opened after the date are not in that number; closed account (zero); card charges are shown and do not change the total |
| Asset change | 7 days, one month (also from the 31st), one year; account not updated; account with its first value in between (named); one date before the cutover and one after it, with a value for only one account (named, not shown as a plain loss); no data on the earlier date (no change shown); closed account |
| Spending to check | each reason alone and together; just below and at `check.large_amount`; no FX rate; monthly payment at 10% and just above; first two months of a monthly payment (listed); rows before `check.from`; no `check.from` and no migration refused; same amount in another currency is not "repeated"; two equal rows with different `ExternalID` are "repeated"; transfers; an earlier row that is left out of totals (checked or not) does not make a shop known and is no monthly payment; same result for any import order; a checked row stays checked after another import |
| Where a category comes from | each source alone, and all pairs in the order of 6.8; a learned category: used for later rows, fills stored rows without a category, changes no row that has one and none that the user set to uncategorized, not used for another account or for transfers (stored before or imported later), replaced by a later correction, forgotten with "uncategorized"; history: one, two, and three equal ME rows, an older fourth one that differs (no effect), one of the last three differs or has no mapped category (nothing), only transfers (nothing), an ME row whose category or transfer mark was changed later (no effect); a transfer from ME with a mapped category keeps it as `source`; same result for ME and card files in any order; the three limits of 6.8, each in both orders (two ME files with another category for one row; a correction before and after the ME file; after a correction, one ME file that ends the history and one that brings it back); a changed mapping is applied again and changes nothing that the user set; `is_transfer` never changes; a row that matches a learned category and a transfer rule is a transfer without a category, and gets the category when the mark is removed; `kv verify` still passes |
| Categories | a row with only a major category: in the total of the major one, in the line 中項目なし, found by the filter, not in `kv review`, not shared; the lines add up to the total; a learned rule with only a major category is used for later rows; `その他` and `車/その他` are two categories in the mapping, by hand, in a rule, and in an AI answer; a name that is not in the tree refused, and one such AI answer stores nothing of the file, prints only a number, and a corrected file for the same run is taken |
| Changed category tree | a category in use removed (refused, nothing changed, numbers right); one not in use removed (fine); renamed and merged with `category_changes`: rows, learned and hand-written rules, and AI answers move, and `category_by` stays; the same file again changes nothing; old name still in the tree, or new name not in it, refused |
| Web changes | the three actions and their undo; undo of a category gives back the row, the learned category, and the filled rows, and is refused from an old page, after `kv categorize` (also if it was changed and changed back), and after an import that adds a row to the shop, but not after the same file again; an edited `kv.json` stops pages and changes, also when no other kv ran; the text of a search, a category, and an account are in no address; the list to check has rows of all periods; `GET` changes nothing; cross-site `POST` refused; wrong `Host` refused; a description with HTML is shown as text; without a session every page and change is refused, also with no browser headers; session refused after log-out and key reset; start on a non-loopback address without a certificate refused; cookie is `Secure` for `web.public_url` |
| AI sharing | the preview has the full names of all categories; `share show` prints only the names and the items the user approved; a category added or renamed after the approval does not appear; transfers left out; 4+ digit runs masked; exclude patterns applied; two originals that mask to the same text get separate IDs and separate answers; old or answered runs refused. Agent mode: `kv agent` refuses every command that is not on the list; person commands, including `kv web-key show`, refuse to run without a terminal; no command or error prints an amount, date, description, account name, file name, or path (checked against dummy data with such values in file names) |
| Plugin safety | a fake plugin that imports `net/http` makes the check fail |

## 14. Approaches considered

| | Plugin form | Trade-off | Result |
|---|---|---|---|
| A | Go package per institution, in the repository | Handles any CSV shape. Plugin code could do anything, so CI rules and review are needed | **Chosen** |
| B | Declarative file per institution (encoding, columns, date format) | Cannot send data anywhere and needs no Go, but cannot handle card and securities CSVs with summary rows or several sections | Rejected: would need A later anyway |
| C | B by default, A when needed | Two mechanisms to build and keep | Rejected: too much for the first version |

Runtime-loaded plugins (Go `plugin` package, subprocesses) were not considered
further: the owner wants new institutions to come as pull requests.

## 15. Documents to produce

- `docs/spec.md`: product requirements (from sections 1–3, 7, 8, 10).
- `docs/data-model.md`: from section 6.
- `docs/plugins.md`: the contract, safety rules, and how to send a new plugin.
- `docs/plugins/mf_me.md`: ME export format with dummy examples.
- `docs/adr/0001-tech-stack.md` (accepted), `0002-in-repo-go-plugins.md`,
  `0003-ai-data-sharing.md`.
- `CONTRIBUTING.md`: no real data, dummy test data, plugin checklist.

## 16. Left to the builder

- Exact Go types in `pluginkit` beyond what section 5.2 shows.
- SQL schema details, indexes, migration file names.
- Web page details, and how charts are drawn: one library (Chart.js; uPlot has no
  pie chart), or plain SVG without a library, as in the prototype.
- Exact JSON shape of `kv.json`.
- Order of work, as long as the period function and the `mf_me` plugin come
  first. The order is in the [roadmap](../../roadmap.md).
