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
and securities company once a month, and import them. Everything stays on your
own machine.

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
- G2. A monthly close that takes a few minutes of work: import, review the rows
  the rules could not categorize, check the views.
- G3. Views by closing period: income and spending, spending by category, asset
  history, asset breakdown (NISA and taxable accounts separately), budget vs.
  actual, card charge check.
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
            │ kv review / kv close / kv verify (CLI)       │
            └─────────────────────────────────────────────┘
 skills/  : SKILL.md files that let an AI agent drive the CLI
```

Package layout **[Builder]**:

```
cmd/kv/              CLI entry point
internal/period/     closing period function + holiday calendar
internal/store/      SQLite schema, migrations (embedded SQL), queries
internal/importer/   pipeline: archive, decode, parse, normalize, dedupe, classify, report, commit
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
    Balances     []Balance      // balance of one account on one date
    Holdings     []Holding      // securities position on one date
    Assets       []AssetClassTotal // migration only: totals by asset class
    Coverage     *DateRange     // dates the file covers, if the file says so
    Warnings     []Warning      // rows skipped on purpose, with line numbers
}

type Transaction struct {
    Line        int       // line number in the source file
    AccountRef  string    // how the file names the account (see 5.4)
    Date        civil.Date
    Amount      Money     // minor units + currency; negative = money out
    Description string
    ExternalID  string    // stable ID from the source, if it has one
    Hints       Hints     // optional: category, transfer, include flags from the source
}
```

`Money`, `civil.Date`, and the other types are defined in `pluginkit`; the
exact fields of `Balance`, `Holding`, and `Hints` are **[Builder]**.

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
   institutions)
   For each, the owner downloads a real CSV and runs
   `scripts/csv-shape.py` on it on their own machine. The script prints the
   structure (encoding, field kinds and lengths) and no values. The owner
   checks the output and gives it to the builder, who writes
   `docs/plugins/<id>.md` and made-up test data from it, before the parser is
   written. **Agents never open real files**: whatever an agent reads goes to
   its model provider. **[Decided]** Real files are never committed. Formats
   are never guessed: if no shape output is available yet, the plugin waits.

## 6. Data model

The earlier data model stays, with these changes.

### 6.1 Principles

1. Keep the source: every row points to its import batch and source line, and
   the raw file is archived. This is for tracing and checking, not for
   rebuilding: v1 has **no rebuild command**. User judgments (categories,
   kept held rows, balances) live only in the database, so the database is what gets
   backed up. **[Builder]**
2. Import is idempotent.
3. Money is integer. Native amount in minor units with its currency, and a
   JPY amount for all totals.
4. Facts and judgments are separate. Category and transfer are judgments, with
   who made them: `rule`, `user`, `ai`, `source`.
5. The closing period is calculated, never typed.

### 6.2 Tables (summary)

| Table | Notes |
|---|---|
| `accounts` | name, institution, `opened_at`, `closed_at`, kind (`bank`, `card`, `securities`, `pension`, `crypto`, `points`, `emoney`, `cash`, `real_estate`, `loan`), currency, `tax_wrapper` (`nisa_growth`, `nisa_tsumitate`, `tokutei`, `ippan`, `dc`, NULL), `is_liability` |
| `account_refs` | `(plugin_id, ref) → account_id` (mirrors the config) |
| `transactions` | see 6.3 |
| `categories` | two levels (major, minor), `cost_type` (`fixed`, `variable`, `income`, `none`) |
| `category_rules` | priority, optional account, match type (`exact`, `prefix`, `contains`, `regex`), pattern, optional amount range, category, optional transfer flag |
| `budgets` | category (NULL = total), `valid_from` period, amount in yen |
| `balance_snapshots` | account, date, native amount, `amount_jpy` |
| `securities`, `holdings` | holdings: account, security, date, quantity (fixed scale integer), cost and value in yen |
| `asset_class_snapshots` | migration data: date, asset class, yen. No account link. |
| `fx_rates` | date, currency, `rate_micro` (see 6.5). Entered by hand or read from a bank CSV. |
| `import_batches` | plugin ID, file name, `file_sha256` UNIQUE, raw path, counts, status |
| `share_runs`, `share_items` | approved share runs (8): run ID, created, state; item ID → original description |
| `held_rows` | rows held back as possible duplicates (6.4): batch, line, parsed values, state (`held`, `kept`, `dropped`) |

### 6.3 `transactions`

| Column | Notes |
|---|---|
| `account_id` | |
| `date` | date of use, when the source has both use and posting dates |
| `amount` | minor units of `currency`. Negative = money out |
| `currency` | `JPY`, `USD`, ... |
| `amount_jpy` | integer yen. Equal to `amount` for JPY. For other currencies, see 6.5. NULL when no rate exists |
| `description`, `memo` | |
| `category_id`, `category_by` | |
| `source_category` | the category text from the source, if any (ME), kept as it is |
| `is_transfer`, `include_in_totals` | |
| `period` | `YYYY-MM`, cached from the period function |
| `source_period` | migration rows only: the period label the source gave the row (for ME, from the file name), kept as it is. Used by the migration cutover and `kv verify` (6.7) |
| `plugin_id`, `external_id`, `identity_key` | see 6.4 |
| `import_batch_id`, `source_line` | |

### 6.4 Duplicates **[Builder]**

Two different checks, with two different jobs:

1. **Same file again.** `import_batches.file_sha256` is unique. The same file
   is skipped as a whole.
2. **Same transaction in another file** (for example, two downloads with
   overlapping dates).
   - If the source has an `ExternalID`, unique key `(plugin_id, external_id)`.
   - Otherwise `identity_key = hash(account, date, currency, amount,
     normalized description)`. For each key, the import counts `k` rows in the new file
     and `m` rows already stored for the same account. It inserts `k − m`
     rows when `k > m`, and none otherwise.
   - Rows held back this way are **never dropped silently**. They are stored
     in a `held_rows` table with their batch, file, line, and parsed values,
     and the import report lists how many there are. After the import,
     `kv held list` shows them and `kv held keep <batch>:<line>...` inserts
     the chosen ones (`kv held drop` marks them as real duplicates). This works
     after the file was committed, so the file never needs to be imported
     again, and `<batch>:<line>` is exact even when one import had several
     files. This covers the rare case of two real, identical purchases that
     arrive in two different files.

Cross-source duplicates (the same purchase from the ME export and from a card
CSV) are avoided by the migration cutover (section 6.7), not by matching.

### 6.5 Totals and currencies

- Income, spending, category totals, and budget vs. actual use `amount_jpy`
  only, where `include_in_totals = 1` and `is_transfer = 0`.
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

### 6.6 Net worth

- Net worth on a date = assets − liabilities, **only if the liabilities for
  that date are known**. For each liability account, its state on a date is:
  - *not open*: `closed_at` is before the date, or `opened_at` is set and is
    after the date;
  - *known*: open, with a balance snapshot on or before the date (within the
    same period);
  - *unknown*: anything else, **including** an account with no `opened_at` on
    a date before its first snapshot (it may already have existed).
  Liabilities are known when the user marked that period as having no debt
  (`kv balance no-debt`), or when no account is *unknown* and at least one is
  *known*. Otherwise they are **unknown**, not zero. To show net worth for
  older dates, the user sets `opened_at` on their liability accounts.
- When liabilities are unknown (for example, migrated history without debt
  data), the asset history view shows total assets for that date and leaves
  net worth empty. It never shows assets as net worth.
- Asset history uses `asset_class_snapshots` before the migration cutover, and
  `balance_snapshots` + `holdings` after it.

### 6.7 Migration (ME) **[Builder]** unless marked

- **Categories.** ME categories are not reused as the app's tree. **[Decided]**
  The plugin passes the ME category (`major/minor`) in `Hints`; it is stored in
  `source_category`. The config maps each source category to an app category.
  Mapped rows get `category_by = source`; unmapped ones stay uncategorized and
  are listed. The mapping can be changed later and re-applied, because
  `source_category` is kept.
- **Default category tree.** The app ships a small default tree. Its contents
  are decided with the owner in a separate pull request. **[Decided]**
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
  - **The cutover is locked after first use.** Once any import that applied
    the cutover has been committed, kv refuses to start with a different
    cutover label, ME period rule, or `cutover_date`, and `kv migrate confirm`
    refuses to confirm a new one. Rows already imported were filtered with the
    old date, and there is no cross-source matching, so a change could count
    transactions twice. In v1 the only way to change it is to start again
    from an empty database. Without a
    valid confirmation, `kv import` refuses to apply a cutover;
  - as a safety net, if the cutover file's modification time is before
    `cutover_date`, the import stops (the file was certainly exported too
    early). A later time is not proof, because copying a file changes it.
- **No gap on the new side.** For each account with ME history, the import
  report warns when the new source's first row (or the plugin's `Coverage`
  start) is after `cutover_date`, so the user can download an earlier file. It is applied
  **at import time**, with the same date for both sides:
  - `mf_me` rows with `source_period` after the cutover label are skipped.
  - For any other plugin, rows of an **ME account** that are dated before
    `cutover_date` are skipped.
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
- **Verify.** `kv verify mf_me <folder>` compares the database with the export
  files, grouped by `source_period`, for every ME period up to the cutover:
  number of rows, sum of included income, sum of included spending, number of
  transfers, and for asset history the total of each asset class on each date.
  Pass = every number matches exactly. The output contains only pass/fail per period and the names of the
  checks that failed, so it can be shared without showing data.

## 7. Closing period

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
     person's name without digits) and approves. kv stores this as a **share
     run** with an ID. Each approved item gets a short ID that is valid only in
     that run, and kv keeps the mapping from item ID to the original
     description locally.
  2. `kv share show <run>` prints only the approved items as JSON
     (`[{"id": "a1", "text": "店舗 ####"}, ...]`). This is the only command
     that prints description text in agent mode. Runs older than 24 hours, or
     already answered, are refused.
  3. `kv share answer <run> <file>` takes answers as `item ID → category`.
     kv maps each ID back to its original description locally, so two
     descriptions that look the same after masking still get their own
     answers. Answers are stored with `category_by = ai` and become rules only
     after the user accepts them (`kv review accept`).
- kv itself never sends anything anywhere. Users without an agent can run
  `kv share show` and paste the output into any AI by hand.
- Later: a user setting may add `amount` to the allowlist, by the user's own
  choice. Not in v1, but the allowlist is the single place to change.
- Skills in `skills/` (SKILL.md) let any AI agent run the monthly close by
  calling `kv` commands. A skill never reads CSV files or the database directly.
- **Agent output mode.** Skills run every command with `KV_OUTPUT=agent`. In
  this mode, every command, including its error messages, prints only counts,
  statuses, period labels, import batch IDs, share run IDs, and pass/fail.
  It never prints amounts, dates, descriptions, memos, account names, **file
  names, or paths** (file names can contain account names or dates; batch IDs
  are used instead). `kv share show` is the only exception, under the rules
  above. Commands that only make sense for a person (`kv review`,
  `kv share prepare`, `kv held list`) refuse to run in agent mode.
- **No file names on the input side either.** In agent mode, `kv import` takes
  no file arguments: only `kv import --inbox`, which imports every file in the
  inbox folder and reports batch IDs. How files get into the inbox (the user,
  or the user's own download tooling) is outside kv.
- The docs tell users to also block their agent from reading `KV_DATA_DIR` and
  the inbox folder in the agent's own permission settings, because an agent
  with file access could read the files directly.

## 9. Configuration **[Builder]**

Two places, with one clear owner each:

| Where | What | Changed by |
|---|---|---|
| `kv.json` in the data folder | Setup that rarely changes: accounts, account refs, category tree, source-category mapping, period settings, migration cutover and ME period rule, AI allowlist and share exclude patterns | The user edits the file. The app **never writes it**. |
| Database | Everything that happens during use: hand-set categories, rules, budgets, balances, FX rates, "no debt" marks, accepted AI answers, held-row decisions | `kv` commands |

- JSON needs no new library. `kv config check` validates the file; the app
  refuses to start with an invalid config. Changes are applied on the next run.
- Users can keep `kv.json` in their own private repository.
- `kv export` writes the database contents the user entered (rules, budgets,
  balances, FX rates, hand-set categories) to JSON, for the user's own backup.

## 10. Views (web)

Server-side `html/template`. **Read-only in v1**: all changes are made with
the CLI, so the web has no forms and no CSRF risk. **[Builder]**

Access **[Builder]**:

- Default address `127.0.0.1:8080`. The app has **no login** in v1.
- Binding to a non-loopback address needs `--allow-remote`, and the docs say:
  anyone who can reach the port can see everything, so put it behind something
  that authenticates (for example a VPN such as Tailscale).
- The server checks the `Host` header against the bound address and an
  allowlist, to block DNS rebinding.

| ID | View |
|---|---|
| V1 | Income and spending by period, last 6–12 periods |
| V2 | Spending by category, compared with the previous period and the same period last year |
| V3 | Asset history: total assets, total liabilities, net worth (see 6.6). 1M / 3M / 6M / 1Y / all |
| V4 | Asset breakdown by asset class and by account, NISA and taxable separately |
| V5 | Budget vs. actual by category, fixed and variable |
| V6 | Card charge check: charges of the period, new merchants and unusual amounts highlighted |

## 11. CLI (sketch)

```
kv import [--plugin <id>] <file>... [--dry-run]   # person only
kv import --inbox [--dry-run]                     # all files in the inbox folder
kv held list | keep <batch>:<line>... | drop <batch>:<line>...
kv review                     # uncategorized rows
kv share prepare               # person only: preview, edit, approve (section 8)
kv share show <run>            # approved items only, as JSON
kv share answer <run> <file>   # item ID → category answers, stored as ai
kv review accept               # accept AI answers, optionally as rules
kv categorize <row> <category> [--rule]   # hand-set a category
kv rule add|list|rm ...
kv budget set <category|total> <from-period> <yen>
kv balance set <account> <date> <amount>
kv balance no-debt <period>
kv fx set <currency> <date> <rate>
kv export
kv close <YYYY-MM>            # monthly close checklist
kv migrate confirm            # person only: the cutover ME period was fully exported
kv verify mf_me <folder>      # compare DB with the ME export
kv config check
kv serve [--addr 127.0.0.1:8080]
```

## 12. Deployment

- On a Mac: run the binary.
- On a home server: Docker. Build from `golang`, run on
  `distroless/static:nonroot`, read-only root file system, all capabilities
  dropped, data folder mounted, port published on `127.0.0.1` only.
  An example `compose.yaml` is in the repository. Real deployment files with
  paths and network settings belong in the user's private repository.

## 13. Tests

| Test | Data |
|---|---|
| Period function | table above + the `start_day = 1`, `next_business_day` example + every weekend and holiday case from 2014 to the last calendar year, for each shift mode; labels are continuous (no gap, no overlap) |
| Each plugin | dummy CSV in `testdata/` + golden output |
| `mf_me` plugin | quotes, commas and line breaks inside values, empty description, 0 yen, header-only file, IDs of different lengths |
| Migration | cutover without `kv migrate confirm` refused; confirmation no longer valid after the cutover label or the file changes; ME and card files in one `--inbox` run give the same result in any order; a file with any row for an ME account is refused as a whole while no cutover is set, and imports fine after the cutover is confirmed; confirmation no longer valid after the ME period rule changes; after a committed import that applied the cutover, a changed cutover is refused; cutover file modified before `cutover_date` refused; ME row outside its ME period stops the import; gap warning when the new source starts after `cutover_date` |
| Duplicates | same file twice; overlapping files; identical purchases in two files (held back, then `kv held keep` after commit); same amount in different currencies is not a duplicate |
| Currency | JPY, USD with a rate, USD without a rate (left out, counted) |
| Net worth | known liabilities; no liability accounts (unknown); only closed accounts (unknown); account without `opened_at` before its first snapshot (unknown); no-debt mark (known, zero) |
| AI sharing | `share show` prints only items the user approved; transfers left out; 4+ digit runs masked; exclude patterns applied; two originals that mask to the same text get separate IDs and separate answers; old or answered runs refused. Agent mode: no command or error prints an amount, date, description, account name, file name, or path (checked against dummy data with such values in file names) |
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
- Web page layout and chart library choice (uPlot or Chart.js).
- Exact JSON shape of `kv.json`.
- Order of work, as long as the period function and the `mf_me` plugin come
  first.
