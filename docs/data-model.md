# Data Model

Status: Draft v0.1 **[Proposal]**

This page describes the tables and the main rules. The SQL is written for SQLite
(see ADR 0001), but the model does not depend on SQLite.

## 1. Design principles

1. **Keep the source.** Every row remembers which file and which line it came from.
   We can always rebuild the database from the raw files.
2. **Import is idempotent.** Importing the same file again changes nothing.
3. **Money is integer.** JPY is stored as integer yen. Other currencies are stored
   in minor units (for USD, cents) with the currency code.
4. **Facts and judgments are separate.** The amount and date from the bank are facts.
   The category and "is this a transfer?" are judgments that can change later.
   We keep them in separate columns, and we record who made the judgment
   (`rule`, `user`, `ai`, `me`).
5. **The closing month is calculated, not typed in.** One function calculates it
   from the date (spec 4.1). For ME data we also keep the label from the file name,
   and we check that both agree.

## 2. Overview

```
institutions ─┬─ accounts ─┬─ transactions ── categories
              │            ├─ balance_snapshots
              │            └─ holdings ── securities
import_batches ── (every imported row points here)
budgets ── categories
category_rules ── categories
fx_rates
asset_class_snapshots   (ME asset history; no account link)
```

## 3. Tables

### 3.1 `accounts`

One row per account (bank account, card, securities account, wallet, loan, ...).

| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| name | TEXT | Display name, for example "Sony Bank JPY" |
| institution | TEXT | |
| kind | TEXT | `bank`, `card`, `securities`, `pension`, `crypto`, `points`, `emoney`, `cash`, `real_estate`, `loan` |
| currency | TEXT | `JPY`, `USD`, ... |
| tax_wrapper | TEXT NULL | `nisa_growth`, `nisa_tsumitate`, `tokutei`, `ippan`, `dc`, NULL. Lets us separate NISA and taxable accounts. |
| is_liability | INTEGER | 1 for `card` and `loan` |
| me_name | TEXT NULL UNIQUE | Value of `保有金融機関` in the ME CSV, used to map ME rows |
| closed_at | TEXT NULL | |

Note: one securities company can have several accounts (for example, Nomura NISA
and Nomura tokutei). The same fund in both is stored as two holdings.

### 3.2 `transactions`

| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| account_id | INTEGER FK | |
| date | TEXT | `YYYY-MM-DD` (date of use, not posting date, when we have both) |
| amount | INTEGER | Minor units of the account currency. Negative = money out. |
| description | TEXT | From the source |
| memo | TEXT | User memo |
| category_id | INTEGER FK NULL | NULL = uncategorized |
| category_by | TEXT | `rule`, `user`, `ai`, `me` |
| is_transfer | INTEGER | 0/1 |
| include_in_totals | INTEGER | 0/1. Same meaning as ME `計算対象`. |
| closing_month | TEXT | `YYYY-MM`. Cached value from the period function. |
| source | TEXT | `me`, `smbc_card`, `sony_bank`, `nomura`, `manual` |
| source_key | TEXT | Unique key inside the source (see 4) |
| import_batch_id | INTEGER FK NULL | NULL for manual entry |
| source_line | INTEGER NULL | Line number in the source file |
| created_at, updated_at | TEXT | |

Unique index: `(source, source_key)`.

### 3.3 `categories`

Two levels: major and minor. We start with the ME standard list (19 major,
91 minor) so the history can be compared. **[Open] Q4 in spec.**

| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| major | TEXT | |
| minor | TEXT | |
| cost_type | TEXT | `fixed`, `variable`, `income`, `none` (for budget V5) |

### 3.4 `category_rules`

Rules that the app applies after import. AI is not used here.

| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| priority | INTEGER | Lower runs first |
| account_id | INTEGER NULL | Limit to one account |
| match_type | TEXT | `exact`, `prefix`, `contains`, `regex` |
| pattern | TEXT | Matched against `description` |
| amount_min, amount_max | INTEGER NULL | Optional |
| category_id | INTEGER FK | |
| set_transfer | INTEGER NULL | Optional: mark as transfer |

First rules can be **learned from ME history**: for each description, the category
that the owner used most often in ME.

### 3.5 `budgets`

| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| category_id | INTEGER FK NULL | NULL = total budget |
| valid_from | TEXT | Closing month `YYYY-MM`. The budget is used until a newer row starts. |
| amount | INTEGER | Yen per month |

### 3.6 `balance_snapshots`

The balance of one account on one date. Used for bank balances, loans, cash,
real estate, crypto, points, and pension.

| Column | Type | Notes |
|---|---|---|
| account_id | INTEGER FK | |
| date | TEXT | |
| amount | INTEGER | Account currency, minor units |
| amount_jpy | INTEGER | JPY value at that date |
| source, import_batch_id | | |

Primary key: `(account_id, date)`.

### 3.7 `securities` and `holdings`

| `securities` | Notes |
|---|---|
| id, code, name, kind | `kind`: `jp_stock`, `us_etf`, `fund`, ... |

| `holdings` | Notes |
|---|---|
| account_id, security_id, date | Primary key |
| quantity | Shares or units (stored as an integer with a fixed scale, for example ×10,000) |
| cost_jpy | Total cost |
| value_jpy | Market value |

The ME export has no holdings, so this table starts empty. It is filled from
Nomura CSVs later.

### 3.8 `asset_class_snapshots`

ME asset history only has totals by asset class, not by account.
We keep it in its own table, so we do not create fake accounts.

| Column | Type | Notes |
|---|---|---|
| date | TEXT | |
| asset_class | TEXT | `deposit_cash`, `stock`, `fund`, `crypto`, `real_estate`, `pension`, `points` |
| amount_jpy | INTEGER | |
| source | TEXT | `me` |

The asset history graph (V3) uses this table for dates **before** the cutover,
and sums `balance_snapshots` + `holdings` for dates **after** the cutover.

### 3.9 `fx_rates`

| Column | Notes |
|---|---|
| date, currency, rate_jpy | Rate entered by hand or taken from a bank CSV. No online FX API. |

### 3.10 `import_batches`

| Column | Notes |
|---|---|
| id | |
| source | `me`, `smbc_card`, ... |
| file_name | |
| file_sha256 | UNIQUE. Same file again = skip. |
| raw_path | Path of the archived raw file in the data folder |
| imported_at | |
| rows_read, rows_inserted, rows_skipped, rows_failed | |
| status | `dry_run`, `committed`, `rolled_back` |

## 4. Source keys (for removing duplicates)

| Source | `source_key` |
|---|---|
| ME | Value of column `ID` (unique in all files) |
| Bank / card CSV without an ID | Hash of (account, date, amount, description, **n**), where **n** counts the same values in the same file. This keeps two real purchases of the same amount on the same day. **[Proposal]** |
| Manual | UUID |

Cross-source duplicates (the same purchase from ME and from the SMBC Card CSV)
are avoided by the **cutover date**, not by matching. See import-design.md.

## 5. Closing month function

```
start_of(label YYYY-MM):
    d = date(YYYY, MM-1, 25)            # 25th of the previous calendar month
    while d is Saturday or Sunday (or a holiday, if Q1 = yes):
        d = d - 1 day
    return d

closing_month(date):
    the label L where start_of(L) <= date < start_of(L + 1 month)
```

Test cases (calendar facts):

| Label | Start | End |
|---|---|---|
| 2026-10 | 2026-09-25 (Fri) | 2026-10-22 |
| 2026-11 | 2026-10-23 (Fri, because 10-25 is Sun) | 2026-11-24 |
| 2026-12 | 2026-11-25 (Wed) | 2026-12-24 |

## 6. Views (computed, not stored)

| View | Rule |
|---|---|
| Monthly income / spending (V1) | Sum of `amount` where `include_in_totals = 1` and `is_transfer = 0`, grouped by `closing_month` |
| By category (V2) | Same filter, grouped by category |
| Budget vs. actual (V5) | V2 joined with the budget valid for that month |
| Net worth (V3) | Assets − liabilities on each date |
