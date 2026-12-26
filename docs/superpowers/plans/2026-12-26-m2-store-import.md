# M2: Store and Import Plan

**Goal:** `kv import` puts statement files into a SQLite database. Nothing is
counted twice and nothing is dropped silently. `kv verify` proves that the Money
Forward ME (ME) history arrived complete.

**Spec:** `docs/superpowers/specs/2026-12-19-product-design.md` §6.1–§6.4, §6.7,
§9, §11. The spec decides; this plan only says in what order and where.

**Done when:** the owner imports their own ME export on their own machine and
`kv verify` passes for every period. Agents see only its pass/fail output.

## Steps and pull requests

| PR | Contents | Owner reads |
|---|---|---|
| **A** (this one) | This plan, and the design changes below. No code | description, design diff |
| **B** Import | Tasks 1–3: config, store, import, duplicates, `kv matched` | tests first, then `go.mod`, the schema, and the duplicate rules |
| **C** Migration | Tasks 4–6: cutover, `kv migrate confirm`, `kv verify`, setup guide | tests first, then the cutover rules |

B and C each start with their acceptance tests and stubs as a draft PR. Work
stops there until the owner has approved the tests. After that the tests are
locked: the owner adds the folder to the deny list in `.claude/settings.json`,
as for M1. The implementation then goes into the same PR.

**Between B and C** `mf_me` files are refused, and so is every file with a row for
an ME account. So nothing can be stored that the migration would count again.
B is tested with made-up plugins.

## Design changes in this PR

Found while planning. Each one closes a gap in the spec.

1. **One rule for ME accounts, checked on every write** (§6.7): ME rows are before
   `cutover_date`, rows from new sources on or after it, and without a cutover
   there are ME rows only. Before, a cutover could be set earlier than ME rows
   that were already stored, and the same purchases would come in again from the
   card file. The rule also covers changed settings.
2. **Importing is idempotent, and there are no held rows any more** (§6.4). Rows
   that are already stored are not added again. The user can see them and add one
   that is a separate purchase. This replaces the queue of held rows that waited
   for a decision. Decided by the owner.
3. **The same file can be read again on purpose** with `--again`, for example after
   a plugin was fixed (§6.4). An import never changes a stored row.
4. **Which file `kv migrate confirm` means** (§6.7): the one in the inbox, or else
   the one imported last for that period.
5. **Files leave the inbox** only when their contents are committed and archived;
   an interrupted run is finished by the next one (§6.4).
6. **The gap warning stays until every missing day is covered** (§6.7).
7. **Verify compares row by row**, so errors cannot cancel out (§6.7).
8. **An account ref that was used cannot be moved** to another account (§6.4).

## Not in M2

| What | When | Why |
|---|---|---|
| Category tree, mapping of ME categories, rules, learned categories | M3 | The tree is not decided yet. `source_category` is stored now, so the mapping can be applied later |
| FX rates | M3 | No plugin reads foreign money yet. Such rows get `amount_jpy` NULL, as designed |
| Balances, holdings, no-debt marks | M3, M5 | No source yet |
| "Checked" marks | M4 | Only the web page sets them. The column is added then |
| `kv agent` | M3 | Until then no agent may run `kv` on real data |
| A card row whose text or amount changes between two downloads | M5 | Depends on the real file format |

Tables and columns are added by numbered schema migrations when they are first
used, so nothing here blocks these.

## Constraints

- One new direct dependency: `modernc.org/sqlite` (approved in design §3; tried
  with v1.64.0). It brings 9 indirect modules. It builds without cgo for macOS
  and Linux. The owner reads the `go.mod` diff in PR B.
- All of M1's constraints stay: no floats for money, made-up test data, agents
  never open real files, `bash scripts/check.sh` before every push.
- ME periods need the holiday calendar, which does not reach 2099. Tests that
  need a period use dates inside the calendar, with names like `EXAMPLE STORE`.
- Errors and reports name files, lines, and counts, never amounts or
  descriptions. `kv matched list` shows them, because the user has to decide. What a
  plugin writes about a problem can have them too, so only a person at a terminal
  sees it (§6.4).
- `internal/config/`, `internal/store/`, `internal/importer/`, and
  `internal/migrate/` are added to `CODEOWNERS`: they decide what is counted. So are
  `internal/cli/` and `cmd/kv/`: they decide what works without a person.

## Packages

```go
// internal/config: reads kv.json, never writes it. Unknown keys are an error.
func Load(dataDir string) (*Config, error)

// internal/store: the only package with SQL. Opening it applies schema
// migrations, mirrors accounts from the config, and recalculates `period` when
// the period settings changed.
func Open(dataDir string, cfg *config.Config) (*Store, error)
func (s *Store) Transactions() ([]Transaction, error)
func (s *Store) Matched() ([]MatchedRow, error)
func (s *Store) AddMatched(batch int64, line int) error

// internal/importer: one database transaction per file, all or nothing.
type Options struct { PluginID string; DryRun, Again bool; Plugins []pluginkit.Plugin }
func Files(s *store.Store, paths []string, o Options) ([]FileReport, error)
func Inbox(s *store.Store, o Options) ([]FileReport, error)
type FileReport struct {
    File string; Batch int64; Status Status // Imported, AlreadyImported, Refused
    Inserted, AlreadyStored, Different, SkippedByCutover int
    Warnings []string; Reason string        // Reason: why it was refused
}

// internal/migrate
func Confirm(s *store.Store) (Confirmation, error)
func Verify(s *store.Store, folder string) ([]PeriodResult, error)

// internal/cli: argument parsing and text output. cmd/kv only calls it.
func Run(args []string, env Env) (exitCode int)
```

`Options.Plugins` lets tests use a small made-up card plugin, because the first
real card plugin comes in M5.

## Tasks

### PR B: Import

- [x] **Task 1: Acceptance tests and stubs.** `tests/acceptance/m2import/`. Owner
  review, then lock. The tests, one line each:
  - *Same file twice*: the second import adds nothing and says so. With `Again` it
    also adds nothing.
  - *Again after a fix*: the first run used a plugin that missed a row; `Again` with
    the fixed plugin adds that row only.
  - *Overlapping files*: three files that grow every week (10, 20, 30 rows) give 30
    rows. `Inserted + AlreadyStored + Different + SkippedByCutover` equals the rows
    in the file, always.
  - *Idempotent*: a set of overlapping files, in every order and with files
    repeated, gives the same stored rows.
  - *Files without rows*: two header-only files for different months, in both
    orders, are both imported and archived. The same one again is "already
    imported", also under another name for the same month.
  - *Two equal purchases*: both stored when they are in one file. Each alone in
    its own file: one is stored, the other is in `Matched`. `AddMatched` stores it,
    a second time is refused, also after `Again` for its file, and importing all
    files again adds nothing.
  - *Left out of totals*: the row does not come back with the next file.
  - *Not duplicates*: same amount in another currency, account, or date.
  - *Same shop, written differently* only in full-width or half-width letters or
    spaces: a duplicate.
  - *Known ID*: same contents → already stored; other contents → different, and
    the stored row is unchanged. With 100 yen in one file and 120 yen in the other,
    the first import wins: 100 or 120, depending on the order.
  - *Other flags*: equal rows without an ID, in totals in one file and not in the
    other → one row, counted as different, the first import wins in both orders. One file with
    one such row in totals, another with two rows, one in totals and one not → one
    of each in both orders, none different, also when the row that fits comes
    second in the file. Stored: one row not in totals; new
    file: line 2 in totals, line 3 a transfer → line 2 is different, line 3 is
    added, every time. A
    stored row that the user left out of totals is not "different". One ID twice in a file with other contents →
    file refused.
  - *All or nothing*: an error in the last row stores nothing, and the file can be
    imported after it is fixed, also the same bytes after a fix in the plugin. In
    the inbox, the other files still go in.
  - *Unknown account*: file refused, all unknown names listed at once.
  - *Plugin choice*: no plugin or two plugins match → refused, `--plugin` decides.
  - *Dry run*: same report, nothing stored, file stays in the inbox.
  - *Inbox*: an imported file is gone from the inbox and archived byte for byte.
    A refused file stays.
  - *Interrupted*: with the archive copy written but nothing committed, the next
    run imports once. With the rows committed but the file still in the inbox, or
    moved aside, the next run adds nothing and removes the file. A file left
    aside that was never imported goes back and is imported.
  - *Replaced during the import*: another file with the same name, written while
    the plugin reads, is still in the inbox afterwards and is imported next. If a
    third file with that name is in the inbox by then, or kv stops in between, both
    are imported in the next run, each under its original name.
  - *Two at once*: two imports of the same file, and of two overlapping files, at
    the same time give the same rows as one after the other. The timing cannot be
    controlled from outside, so `internal/store` also gets a test with two
    connections: the second one cannot count stored rows between the count and the
    commit of the first one (Task 2).
  - *ME accounts without a cutover*: a file with any row for an ME account is
    refused and stores nothing. (That `mf_me` files are refused until PR C is only
    temporary, so its test is in `internal/importer`, not in the locked folder.)
  - *Account ref moved or removed after use*: kv refuses to start.
  - *Period settings changed*: `period` is recalculated.
  - *Foreign money*: stored with `amount_jpy` NULL and counted in the report.
  - *Files are private*: database and archive have mode `0600`.
- [x] **Task 2: Config and store.** Schema v1: `accounts`, `account_refs`,
  `import_batches` (with coverage and file time), `transactions` (with
  `source_*` and `identity_key`), `matched_rows`, `asset_class_snapshots`, and the
  first and last date of each account in each file (for the gap warning). An
  account that has rows cannot disappear from `kv.json`. A database from a newer
  kv is refused.
- [x] **Task 3: Import and CLI.** Archive, choose plugin, parse, find duplicates,
  store, report. `kv import`, `kv matched`, `kv config check`. Commands for a person
  refuse without a terminal, except `kv import --inbox` (§8).

### PR C: Migration

- [x] **Task 4: Acceptance tests and stubs.** `tests/acceptance/m2migrate/`. Owner
  review, then lock.
  - Every case in the "Migration" row of design §13, except the two that need
    M3 or M4 actions (a rule, leaving a row out); for these the test changes the
    stored value directly.
  - *The rule for ME accounts*: tried from every side, always refused with nothing
    changed: cutover label before stored ME rows; ME period rule changed so that
    a stored row falls on or after the cutover; a new `mf_me`
    ref for an account that already has rows from a new source. The last one stops
    when kv opens the database, and the new ref is not stored.
    Adding a matched row cannot break the rule: an equal row with the same date is
    stored already. So the test only checks that it works after the cutover.
  - *Period settings changed*: `source_period` stays as it is.
  - *Gap warning*, cutover on the 25th, first file from the 28th: repeated for a
    later file; still there after a file for the 20th to the 24th, and after one
    for the 20th to the 25th; gone after one for the 20th to the 27th. A file
    without `Coverage` does not close that gap. If no file has `Coverage`, only the
    days before the first one are checked. Same result in any order.
  - *Cutover month without rows*: `Confirm` finds its file, also when the month
    before had no rows either.
  - *Boundary*: the day before `cutover_date` comes only from ME, the day itself
    only from the new file.
  - *ME asset totals*: same value again → already stored; another value →
    different, stored value unchanged, `Verify` fails for that date.
  - *Verify catches it*: one row missing, one extra row, one amount changed, a
    flag changed, two amounts changed so that the sum stays the same, a row
    replaced by one with another ID and the same amount.
  - *Verify output*: no amount, description, account name, or path in it.
- [x] **Task 5: Cutover, confirm, verify.** As in §6.7.
- [x] **Task 6: Setup guide.** `docs/setup.md` (the owner's trial passed: `kv verify` was `ok` for everything): example `kv.json`, a trial run in a
  throwaway data folder, and the real migration. Then the owner runs the trial
  with their own export.

## What to look at closely in review

1. Rows that match nothing in the report: the sum in *Overlapping files* must hold
   for every file, also refused and dry-run ones (all zero when refused).
2. Counting stored rows for duplicates, and the rule for ME accounts, must happen
   inside the write transaction, or two processes work from old data.
3. The cutover date when the holiday calendar is updated later: it is locked, so
   a new calendar must not move it.
4. File names and paths in errors from the operating system.
