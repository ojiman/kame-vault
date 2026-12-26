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
| **B** Import | Tasks 1–3: config, store, import, duplicates, `kv held` | tests first, then `go.mod`, the schema, and the duplicate rules |
| **C** Migration | Tasks 4–6: cutover, `kv migrate confirm`, `kv verify`, setup guide | tests first, then the cutover rules |

B and C each start with their acceptance tests and stubs as a draft PR. Work
stops there until the owner has approved the tests. After that the tests are
locked: the owner adds the folder to the deny list in `.claude/settings.json`,
as for M1. The implementation then goes into the same PR.

## Design changes in this PR

Found while planning. Each one closes a gap in the spec.

1. **A cutover cannot be set before ME rows that are already stored** (§6.7).
   ME files can be imported before a cutover is chosen. If the cutover is then
   set to an earlier period, the later ME rows are already in the database, and
   the same purchases would come in again from the card file. `kv migrate confirm`
   now refuses this.
2. **An import never changes a stored row** (§6.4). When ME is exported again,
   rows have the same ID, sometimes with edited contents. They are counted as
   "already stored", or "different from what is stored", and never held or
   overwritten. The same goes for ME asset totals.
3. **Which file `kv migrate confirm` means** (§6.7): the one in the inbox, or else
   the one imported last for that period.
4. **Files leave the inbox** only when an identical copy is archived (§6.4).
5. **The gap warning appears once** per account, not with every weekly file (§6.7).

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
  descriptions. Only `kv held list` shows them, because the user has to decide.
- `internal/store/`, `internal/importer/`, and `internal/migrate/` are added to
  `CODEOWNERS`: they decide what is counted.

## Packages

```go
// internal/config: reads kv.json, never writes it. Unknown keys are an error.
func Load(dataDir string) (*Config, error)

// internal/store: the only package with SQL. Opening it applies schema
// migrations, mirrors accounts from the config, and recalculates `period` when
// the period settings changed.
func Open(dataDir string, cfg *config.Config) (*Store, error)
func (s *Store) Transactions() ([]Transaction, error)
func (s *Store) Held() ([]HeldRow, error)
func (s *Store) Keep(batch int64, line int) error
func (s *Store) Drop(batch int64, line int) error

// internal/importer: one database transaction per file, all or nothing.
type Options struct { PluginID string; DryRun bool; Plugins []pluginkit.Plugin }
func Files(s *store.Store, paths []string, o Options) ([]FileReport, error)
func Inbox(s *store.Store, o Options) ([]FileReport, error)
type FileReport struct {
    File string; Batch int64; Status Status // Imported, AlreadyImported, Refused
    Inserted, AlreadyStored, Different, Held, SkippedByCutover int
    Warnings []string; Reason string        // Reason: why it was refused
}

// internal/migrate
func Confirm(s *store.Store) error
func Verify(s *store.Store, folder string) ([]PeriodResult, error)

// internal/cli: argument parsing and text output. cmd/kv only calls it.
func Run(args []string, env Env) (exitCode int)
```

`Options.Plugins` lets tests use a small made-up card plugin, because the first
real card plugin comes in M5.

## Tasks

### PR B: Import

- [ ] **Task 1: Acceptance tests and stubs.** `tests/acceptance/m2import/`. Owner
  review, then lock. The tests, one line each:
  - *Same file twice*: the second import adds nothing and says so.
  - *Overlapping files*: rows in both files are stored once, the others are held,
    and `Inserted + AlreadyStored + Different + Held + SkippedByCutover` equals
    the rows in the file, always.
  - *Two identical purchases*: both stored when they are in one file. In two
    files the second is held; `Keep` stores it, `Drop` does not, and neither can
    be done twice.
  - *Any order*: the same files in every order give the same stored rows.
  - *Not duplicates*: same amount in another currency, account, or date.
  - *Same shop, written differently* only in full-width or half-width letters or
    spaces: a duplicate.
  - *Known ID*: same contents → already stored; other contents → different, and
    the stored row is unchanged. One ID twice in a file with other contents →
    file refused.
  - *All or nothing*: an error in the last row stores nothing, and the file can be
    imported after it is fixed. In the inbox, the other files still go in.
  - *Unknown account*: file refused, all unknown names listed at once.
  - *Plugin choice*: no plugin or two plugins match → refused, `--plugin` decides.
  - *Dry run*: same report, nothing stored, file stays in the inbox.
  - *Inbox*: an imported file is gone from the inbox and archived byte for byte.
    A refused file stays.
  - *Period settings changed*: `period` is recalculated, `source_period` is not.
  - *Foreign money*: stored with `amount_jpy` NULL and counted in the report.
  - *Files are private*: database and archive have mode `0600`.
- [ ] **Task 2: Config and store.** Schema v1: `accounts`, `account_refs`,
  `import_batches` (with coverage and file time), `transactions` (with
  `source_*` and `identity_key`), `held_rows`, `asset_class_snapshots`. An
  account that has rows cannot disappear from `kv.json`. A database from a newer
  kv is refused.
- [ ] **Task 3: Import and CLI.** Archive, choose plugin, parse, find duplicates,
  store, report. `kv import`, `kv held`, `kv config check`. Commands for a person
  refuse without a terminal, except `kv import --inbox` (§8).

### PR C: Migration

- [ ] **Task 4: Acceptance tests and stubs.** `tests/acceptance/m2migrate/`. Owner
  review, then lock.
  - Every case in the "Migration" row of design §13, except the two that need
    M3 or M4 actions (a rule, leaving a row out); for these the test changes the
    stored value directly.
  - *Cutover before stored ME rows*: refused, nothing changed.
  - *Boundary*: the day before `cutover_date` comes only from ME, the day itself
    only from the new file.
  - *ME asset totals*: same value again → already stored; another value →
    different, stored value unchanged, `Verify` fails for that date.
  - *Verify catches it*: one row missing, one extra row, one amount changed, a
    flag changed, two errors that cancel out in the sum.
  - *Verify output*: no amount, description, account name, or path in it.
- [ ] **Task 5: Cutover, confirm, verify.** As in §6.7.
- [ ] **Task 6: Setup guide.** `docs/setup.md`: example `kv.json`, a trial run in a
  throwaway data folder, and the real migration. Then the owner runs the trial
  with their own export.

## What to look at closely in review

1. Rows that match nothing in the report: the sum in *Overlapping files* must hold
   for every file, also refused and dry-run ones (all zero when refused).
2. A crash between storing and moving the file: the next import must finish the
   move, and never import twice.
3. Two kv processes at the same time: the second waits or fails, and never
   counts from old data.
4. The cutover date when the holiday calendar is updated later: it is locked, so
   a new calendar must not move it.
5. File names and paths in errors from the operating system.
