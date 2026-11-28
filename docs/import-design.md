# Import Design

Status: Draft v0.1 **[Proposal]**

## 1. Flow (all sources)

```
 1. archive   Copy the raw file into the data folder. Record SHA-256.
              If the hash is already known, stop (nothing to do).
 2. decode    Shift_JIS (CP932) → UTF-8. Fail loudly on bad bytes.
 3. parse     Source-specific parser → common "raw row" struct. Keep line numbers.
 4. normalize Dates to YYYY-MM-DD, amounts to integer, trim text,
              map account names, calculate closing_month.
 5. dedupe    Skip rows whose (source, source_key) already exists.
 6. classify  Apply category_rules. Rows with no match stay uncategorized.
 7. report    Print counts and totals per closing month. In --dry-run, stop here.
 8. commit    Write everything in ONE database transaction.
```

Steps 1–8 are app code. AI is not used for parsing, dedupe, or categorizing.

After the import, `kv review` lists the uncategorized rows. The owner, or an AI
with the owner's permission, picks a category. Only the description and amount of
those rows are shown, not the full statement. The owner's choice can become a new
rule.

### CLI sketch **[Proposal]**

```
kv import me  <folder>            [--dry-run]   # one-time migration
kv import smbc-card <file.csv>    [--dry-run]
kv import sony-bank <file.csv>    [--dry-run]
kv import nomura <file.csv>       [--dry-run]
kv review                                    # uncategorized rows
kv balance set <account> <date> <amount>     # manual balances
kv close <YYYY-MM>                           # monthly close checklist
kv verify me <folder>                        # compare DB with ME files
```

## 2. ME migration (first import)

Format: see [me-csv-format.md](me-csv-format.md).

### 2.1 Steps

1. **Account mapping.** List the 16 distinct `保有金融機関` values. The owner maps
   each one to an account (kind, currency, tax wrapper) in a local config file
   (`config.local.toml`, not committed). Unmapped names stop the import.
2. **Category import.** Load the 19 major / 91 minor categories found in the files.
3. **Transactions.** For each `mf_cf_YYYY-MM.csv`:
   - `source = me`, `source_key = ID`
   - `include_in_totals = 計算対象`, `is_transfer = 振替`
   - `category_by = me` (keep the ME category as it is, including `未分類`)
   - Check: `closing_month(date)` must equal the file label. Rows that do not
     match are reported, and the **file label wins** (ME is the source of truth
     for its own history). This check also tests our period function against
     12 years of real data.
4. **Asset history.** Load the 166 rows into `asset_class_snapshots`.
5. **Learn rules.** Build first `category_rules` from ME history
   (description → most used category). The owner reviews them before use.
6. **Verify.** `kv verify me` compares, for every closing month: row count, sum of
   included income, sum of included spending, and number of transfers. All must
   match the files exactly.

### 2.2 Cutover (avoid double counting) **[Open] Q2**

ME and the new card/bank imports will overlap near the end of 2026.

**Recommendation:** import ME **up to closing month 2026-11** (ends 2026-11-24).
From **2026-12** (starts 2026-11-25), use only the new sources.

- The ME file `mf_cf_2026-12.csv` is not complete anyway.
- Then there is no need to match the same purchase across two sources.
- Risk: the SMBC Card CSV must cover purchases from 2026-11-25. This should be
  fine if we download it after the December close, but we should check it.

### 2.3 What the ME migration cannot give us

| Missing | Plan |
|---|---|
| Debts history | Enter the current mortgage balance by hand. Past balances: optional, can be added later from the loan schedule. |
| NISA / tokutei split | Start from Nomura CSVs. Past history stays as one "stock" / "fund" total. |
| Holdings by security | Start from Nomura CSVs. |
| Budgets | Enter by hand (spec 3.2). |
| Real estate value | ME has 0 yen. Enter a value by hand if you want a correct net worth. |

## 3. Monthly sources (after migration)

The CSV formats of SMBC Card, Sony Bank, and Nomura are **not checked yet**.
**[Open]** We will write one format document for each, like me-csv-format.md,
based on real files with values removed. We will not guess the columns.

Each source gets:

- A parser with tests using **dummy** CSV files in `testdata/`.
- A rule for `source_key` (see data-model.md 4).
- A way to find its account (for example, by the last 4 digits in the file,
  stored only in the local config).

## 4. Automation boundary

```
Owner:   log in + 2FA on the financial website
AI:      (logged-in screen) click "download CSV" → file saved to the inbox folder
App:     kv import ...  → kv review  → kv close
AI:      helps only with rows that kv review lists, if the owner wants
```

The steps are written as Skills (SKILL.md) in `skills/` later. The Skill calls
the CLI. The Skill never reads the CSV itself.

## 5. Tests

| Test | Data |
|---|---|
| Closing month function | Table tests (data-model.md 5), plus every weekend case from 2014 to 2030 |
| ME parser | Dummy CSV with: quotes, commas and line breaks in values, empty description, 0 yen, header-only file, IDs of length 22 and 43 |
| Idempotency | Import twice → same DB |
| Verify | Dummy files with known totals |
| Real-data check | `kv verify me` run by the owner on the Mac. Only the pass/fail report is shared. |
