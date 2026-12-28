# M3: Categories Plan

**Goal:** Every row has a category that the user agrees with, with little work: the ME
history keeps its categories, and one correction is enough for a shop.

**Spec:** `docs/superpowers/specs/2026-12-19-product-design.md` §6.7 (mapping), §6.8,
§6.10, §9 (`category_changes`). The spec decides; this plan only says in what order and
where.

**Done when:** the owner uses their own mapping on their trial data, on their own
machine, and agrees with what `kv review` still lists. Agents see only counts.

## Steps and pull requests

| PR | Contents | Owner reads |
|---|---|---|
| **A** (this one) | This plan, the roadmap, and the design changes below. No code | description, design diff |
| **B** Categories | Tasks 1–5 | tests first, then the schema and `internal/store/categories.go` |

B starts with its acceptance tests and stubs as a draft PR. Work stops there until the
owner has approved the tests and locked them, as for M2. The implementation then goes
into the same PR.

## Design changes in this PR

1. **M3 is only categories.** The rest moves to where it is first used (see below).
   Decided by the owner.
2. **One correction fills the gaps** (§6.8): stored rows of the same shop without a
   category get it too. Before, only later rows did. Decided by the owner.
3. **ME history gives a category** when the user has not chosen one yet (§6.8). Without
   it, nearly every row would be uncategorized in the first weeks after the move.
   Decided by the owner.
4. **One order for all sources of a category** (§6.8), and the same result for files in
   any order.
5. **The database stores the full name of a category**, and the tree is only in `kv.json`
   (§6.2). There is one place less that has to agree with the others.
6. **An AI will see the names of the categories** (§8). It cannot choose without them.
   Decided by the owner. The user approves the names together with the descriptions, for
   each run. Nothing is shared before M6.

## Not in M3

| What | When | Why |
|---|---|---|
| Rules that the user writes (`kv rule`) | M5 | Their main use is to mark transfers, such as card payments, in bank files. ME rows have that mark already |
| Totals by category, 中項目なし, filters | M4 | Only the pages show them |
| Balances, no-debt marks, `kv status` | M4 | First shown on the pages |
| `kv export` | M4 | Until then, a copy of the data folder is the backup |
| Exchange rates | M5 | No plugin reads foreign money yet |
| Share flow, `kv agent`, skills | M6 | It is not known yet how many rows stay uncategorized. Until then no agent may run `kv` on real data |

## Constraints

- No new dependency.
- All constraints of M1 and M2 stay. `kv review` and `kv categorize` show descriptions,
  so they need a person at a terminal (§8).
- Nothing in this milestone changes an amount, a date, a transfer mark, or what is in
  totals. `kv verify` has to pass before and after.
- The mapping and the tree of the owner are personal: they are never in this repository.

## Packages

```go
// internal/config: new keys in kv.json, all optional
//   "categories":        [{"name": "食費", "minor": ["食料品", "外食"]}]  // replaces the default tree
//   "source_categories": {"mf_me": {"食費/カフェ": "食費/外食"}}
//   "category_changes":  {"食費/外食": "食費/外で食べる"}
type Categories struct {
    Tree    []string                     // full names, in the order of the file
    Sources map[string]map[string]string // plugin ID → category in the file → full name
    Changes map[string]string            // old full name → full name in the tree
}

// internal/store/categories.go
func (s *Store) Review() (Review, error)
type Review struct {
    Groups   []ReviewGroup // newest first
    Unmapped []string      // ME categories without a place, sorted
}
type ReviewGroup struct { Newest Transaction; Rows int }
func (s *Store) Categorize(row int64, category string) (filled int, err error) // "" = uncategorized
```

`store.Transaction` gets `ID`, `Category`, and `CategoryBy`. In the CLI, "uncategorized"
is written as `none`: `kv categorize 123 食費/外食`, `kv categorize 123 none`.

## Tasks

- [x] **Task 1: Acceptance tests and stubs.** `tests/acceptance/m3categories/`. Owner
  review, then lock. The tests, one line each:
  - *Default tree*: without `categories` in `kv.json` the tree is that of §6.10; with it,
    only the user's own.
  - *Names*: `その他` and `車/その他` are two categories, in the mapping and by hand. A
    name that is not in the tree is refused in both places, and nothing changes.
  - *Mapping*: ME rows get their category as `source`, with a minor one or only a
    major one. Rows without a mapping stay uncategorized if nothing else in §6.8 gives
    them a category.
  - *Changed mapping*: applied again to stored rows, also after an entry was removed.
    Rows that the user set stay, also those set to uncategorized.
  - *Learned*: a corrected row changes later imports of the same account and
    description, also when it is written in full-width letters. Not another account.
  - *Fills the gaps*: stored rows without a category get it, and the number is right. Rows
    with a category from each of the four sources, rows that the user set to
    uncategorized, and transfers do not change.
  - *Transfers*: one without a mapped category in the file gets none from a correction or
    from ME history, also when it is imported later. One from ME with a mapped category
    gets it as `source`. One can be set by hand, and stays a transfer.
  - *Second correction, and back to uncategorized*: replaced; forgotten.
  - *History*: every case in design §13.
  - *Order of sources*: each pair in the table of §6.8.
  - *Any order*: ME and card files in every order, one by one and together in the inbox,
    give the same categories. Two limits of §6.8, each in both orders: two ME files
    with another category for one row, and a correction before and after the ME file.
    The third one was found in review, and has its test in `internal/store`.
  - *Imported again*: the same files again, and with `Again`, change no category.
  - *Review*: no transfers, no rows left out of totals, no rows with only a major
    category; one line for a shop, with the right number and the newest row; newest
    first. ME categories without a mapping are named if a row in the review has them. With 21 shops the command shows 20 lines and says that there is 1 more;
    `--all` shows 21; with 20 it says nothing.
  - *Changed tree*: every case in design §13 except hand-written rules and AI answers.
    Learned categories are part of it: after a rename and after a merge, a later import
    gets the new name. A category that only the old mapping used can be removed.
  - *Nothing else changes*: amounts, dates, and flags are the same after every action
    above, and `Verify` passes.
  - *No description*: such a row teaches nothing, and gets nothing from others.
  - *Database from M2*: a database with rows opens, and its rows get their categories.
    Everything that was in it stays the same, in every table.
  - *Without a terminal*: `kv review` and `kv categorize` refuse. Errors about
    categories have only numbers.
- [x] **Task 2: Config.** The three keys, the default tree, and all checks that need no
  database.
- [x] **Task 3: Store.** Schema v3: `category`, `category_by`, and the normalized
  description on `transactions`; `learned_categories`. One function works out the category
  of a row; import, settings, and corrections all use it, each inside its own write
  transaction.
- [x] **Task 4: CLI.** `kv review`, `kv categorize`. After an import, kv says how many rows
  have no category.
- [x] **Task 5: Setup guide, and the owner's trial.** `docs/setup.md`: the mapping, with
  made-up examples. Then the owner uses their own mapping on the trial data.

## What to look at closely in review

1. `source` and `history` are worked out again for stored rows. Nothing that the user set
   may change by that, also not a row set to uncategorized.
2. The same categories for files in any order.
3. A changed `kv.json` is checked and applied in one transaction, or not at all.
4. Errors that name a category: names can be personal, so without a terminal there are
   only numbers.
