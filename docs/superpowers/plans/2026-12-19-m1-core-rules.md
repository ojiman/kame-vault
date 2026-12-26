# M1: Core Rules Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The rules everything else stands on, proven by owner-approved acceptance tests: closing periods with Japanese holidays, money conversion, the plugin contract with its CI safety check, and the Money Forward ME plugin.

**Architecture:** One Go module. `pluginkit` is the public contract for plugins (types and parsing helpers). `internal/period` and `internal/money` hold the rules. `plugins/mfme` is the first plugin. `internal/pluginsafety` enforces the plugin rules (design §5.3). Acceptance tests in `tests/acceptance/m1/` are written first, reviewed by the owner, then locked.

**Tech Stack:** Go 1.26 (local toolchain go1.26.5), standard library, `golang.org/x/text` (approved, ADR 0001). No other dependency.

**Spec:** `docs/superpowers/specs/2026-12-19-product-design.md`

## Roadmap (one plan per milestone, written when the milestone starts)

| Milestone | Delivers | Design sections |
|---|---|---|
| **M1 Core rules** (this plan) | period, money, pluginkit, plugin safety check, `mf_me` plugin | §5, §6.5 (conversion), §7 |
| M2 Store and import | SQLite schema, import pipeline, duplicates and held rows, ME migration with cutover, `kv verify` ([plan](2026-12-26-m2-store-import.md)) | §6.1–§6.4, §6.7, §9 |
| M3 CLI for the regular routine | review, category tree and mapping, categorize and learned rules, balances, FX, share flow, agent mode, skills | §6.6, §6.8, §8, §11 |
| M4 Web views | V0–V4 and V6, three write actions, owner's key, cross-site and Host checks | §10, §6.6, §6.8, §6.9 |
| M5 First institution plugins | `smbc_card`, `sony_bank`, `nomura`, from the owner's `csv-shape.py` output | §5.5 |

M2 makes the ME history usable; it is the next priority after M1.

## Global Constraints

- Module path `github.com/ojiman/kame-vault`; `go 1.26` in `go.mod`.
- Money is never a float. JPY is integer yen; other currencies integer minor units.
- Dependencies: standard library and `golang.org/x/text` only. Anything else needs owner approval (CODEOWNERS on `go.mod`).
- Test data is made up: dates in 2099, names like `EXAMPLE STORE`. No file in `testdata/` over 100 KB.
- Agents never open real statement files (AGENTS.md).
- `bash scripts/check.sh` must pass before every commit that is pushed.
- In the sandbox, `go get` / module downloads may fail TLS verification (`x509: OSStatus -26276`); run that one command outside the sandbox through the permission check.

## Review Focus

1. **A date outside the holiday calendar** (before the first or after the last year in the file): period functions return an error, never a guess. Pinned in Task 1 (`TestPeriodOutsideCalendar`).
2. **Start day 29–31 or 0**: rejected when the rule is built, not silently clamped. Pinned in Task 1 (`TestRuleRejectsBadStartDay`).
3. **Rounding of negative foreign amounts**: half away from zero, so −0.5 yen becomes −1, not 0. Pinned in Task 1 (`TestToJPYRoundsHalfAwayFromZero`).
4. **ME file with bytes that are not CP932**: the plugin fails with the line number, it does not replace characters. Pinned in Task 1 (`TestMFMEBadBytes`).
5. **ME asset history where `合計` is not the sum of the other columns**: the plugin fails; it does not pick one of them. Pinned in Task 1 (`TestMFMEAssetTotalMismatch`).

---

## Task 1: Acceptance tests and interface stubs (owner review gate)

The owner reviews this task's tests as the definition of "correct" for M1. Nothing else starts before that review.

**Files:**
- Create: `go.mod`, `go.sum`
- Create (stubs only, every function returns an error or zero value): `pluginkit/types.go`, `pluginkit/helpers.go`, `internal/period/period.go`, `internal/period/calendar.go`, `internal/money/money.go`, `internal/pluginsafety/check.go`, `plugins/mfme/mfme.go`, `plugins/registry.go`
- Create: `tests/acceptance/m1/period_test.go`, `money_test.go`, `mfme_test.go`, `pluginsafety_test.go`
- Create: `tests/acceptance/m1/testdata/badplugin/bad.go` (a fake plugin that imports `net/http`; build tag `ignore` so it never compiles into anything)

**Interfaces (Produces; later tasks implement these exactly):**

```go
// pluginkit/types.go
type Date struct{ Year int; Month time.Month; Day int }      // civil date, no time zone
func (d Date) AddDays(n int) Date; func (d Date) Weekday() time.Weekday
func (d Date) Before(e Date) bool; func (d Date) String() string // "2006-01-02"
type Period struct{ Year int; Month time.Month }            // a period label, "YYYY-MM"
func ParsePeriod(s string) (Period, error); func (p Period) String() string
func (p Period) Next() Period; func (p Period) Prev() Period
type Money struct{ Minor int64; Currency string }           // Currency: ISO 4217 code
type Kind int; const ( KindBank Kind = iota; KindCard; KindSecurities; KindMigration )
type Info struct{ ID, Name string; Kind Kind; Description string }
type Hints struct{ Category string; IsTransfer, IncludeInTotals *bool }
type Transaction struct{ Line int; AccountRef string; Date Date; Amount Money
    Description, Memo, ExternalID string; Hints Hints }
type AssetClassTotal struct{ Line int; Date Date; Class string; AmountJPY int64 }
type Warning struct{ Line int; Message string }
type DateRange struct{ From, To Date }
type Result struct{ Transactions []Transaction; Assets []AssetClassTotal
    SourcePeriod *Period; Coverage *DateRange; Warnings []Warning }
// Balances and Holdings (design §5.2) are added in M5, when a plugin needs them.
type Plugin interface{ Info() Info; Detect(fileName string, head []byte) bool
    Parse(r io.Reader, fileName string) (*Result, error) }

// pluginkit/helpers.go
func DecodeCP932(b []byte) (string, error)   // error names the line of the first bad byte
func ParseYen(s string) (int64, error)       // "1,234", "-500", "１２３", "−500", "▲500"
func ParseDate(s, layout string) (Date, error)

// internal/period
type Shift int; const ( ShiftNone Shift = iota; ShiftPreviousBusinessDay; ShiftNextBusinessDay )
type Calendar struct{ /* holidays + covered year range */ }
func LoadCalendar(r io.Reader) (*Calendar, error)  // UTF-8 "YYYY/M/D,name" lines, header allowed
func DefaultCalendar() *Calendar                   // built-in data, holidays_jp.go
func (c *Calendar) IsHoliday(d pluginkit.Date) bool
func (c *Calendar) Range() (first, last pluginkit.Date) // 1 Jan of first year, 31 Dec of last year
var ErrOutsideCalendar = errors.New("date outside holiday calendar")
type Rule struct{ /* unexported */ }
func NewRule(startDay int, shift Shift, cal *Calendar) (Rule, error) // startDay 1..28
func (r Rule) Start(p pluginkit.Period) (pluginkit.Date, error)
func (r Rule) Of(d pluginkit.Date) (pluginkit.Period, error)

// internal/money
func MinorDigits(currency string) (int, error)     // JPY 0, USD 2, EUR 2; others error
func ToJPY(m pluginkit.Money, rateMicro int64) (int64, error) // JPY: returns m.Minor, rate ignored

// internal/pluginsafety
type Violation struct{ Plugin, File, Reason string }
func Check(pluginsDir string, registered []string) ([]Violation, error)

// plugins
func All() []pluginkit.Plugin   // plugins/registry.go
func New() pluginkit.Plugin     // plugins/mfme, Info().ID == "mf_me"
```

- [ ] **Step 1: Create the module and stubs**

`go mod init github.com/ojiman/kame-vault`, set `go 1.26`, `go get golang.org/x/text` (outside the sandbox if TLS fails). Write every signature above with a body that returns zero values or `errors.New("not implemented")`. `go build ./...` must succeed.

- [ ] **Step 2: Write `tests/acceptance/m1/period_test.go`**

Package `m1`. Uses `period.DefaultCalendar()`.

```go
func TestPeriodPaydayRule(t *testing.T) // NewRule(25, ShiftPreviousBusinessDay):
//   label    start        end (= Start(next) - 1 day)
//   2026-10  2026-09-25   2026-10-22
//   2026-11  2026-10-23   2026-11-24
//   2026-12  2026-11-25   2026-12-24
//   2024-03  2024-02-22   2024-03-24
//   2018-12  2018-11-22   2018-12-24
// and Of(start) == label, Of(end) == label for each row.
func TestPeriodShiftNextKeepsLabel(t *testing.T) // NewRule(1, ShiftNextBusinessDay):
//   Start(2026-02) == 2026-02-02, Start(2026-03) == 2026-03-02,
//   Of(2026-03-01) == 2026-02
func TestPeriodsAreContinuous(t *testing.T)
// for startDay in {1, 15, 25, 28} x every Shift, for every date d from
// 2014-01-01 to Range().last minus 62 days:
//   L := Of(d); Start(L) <= d && d < Start(L.Next())
func TestPeriodOutsideCalendar(t *testing.T) // Of(Range().first - 1 day) and Of(Range().last + 1 day) return ErrOutsideCalendar (errors.Is)
func TestRuleRejectsBadStartDay(t *testing.T) // NewRule(0,…), NewRule(29,…), NewRule(31,…) return an error
func TestCalendarKnowsHolidays(t *testing.T) // 2024-02-23 and 2018-11-23 are holidays; 2024-02-22 is not
```

- [ ] **Step 3: Write `tests/acceptance/m1/money_test.go`**

```go
func TestToJPYConvertsMinorUnits(t *testing.T)
//   {100, "USD"} @ 150_250_000 -> 150
//   {-150, "USD"} @ 150_250_000 -> -225
//   {1234, "JPY"} @ 0 -> 1234
func TestToJPYRoundsHalfAwayFromZero(t *testing.T)
//   {50, "USD"} @ 1_000_000 -> 1 ;  {-50, "USD"} @ 1_000_000 -> -1
func TestToJPYDoesNotOverflow(t *testing.T)
//   {9_000_000_000_000_000, "USD"} @ 200_000_000 -> 18_000_000_000_000_000
func TestToJPYUnknownCurrency(t *testing.T) // {100, "XXX"} -> error
```

- [ ] **Step 4: Write `tests/acceptance/m1/mfme_test.go`**

Fixtures are written in the test as UTF-8 strings and encoded to CP932 with `golang.org/x/text/encoding/japanese.ShiftJIS` at run time, so the owner can read them here. Header of the transaction file (exact, note the full-width `（円）`):

`"計算対象","日付","内容","金額（円）","保有金融機関","大項目","中項目","メモ","振替","ID"`

Rows (newest first, as ME writes them), all made up:
1. `"1","2099/01/20","EXAMPLE STORE","-1234","Example Card","食費","食料品","","0","AbCdEfGhIjKlMnOpQrStUv"` (ID length 22)
2. `"0","2099/01/15","カード引き落とし","-50000","Example Bank","現金・カード","カード引き落とし","","1","<43 chars of [A-Za-z0-9_-]>"`
3. `"1","2099/01/10","店, ""引用"" と` + newline + `改行","0","Example Card","未分類","未分類","メモ","0","ZyXwVuTsRqPoNmLkJiHgFe"` (comma, quotes, line break; 0 yen)
4. `"1","2099/01/05","","3000","Example Bank","収入","給与","","0","QqQqQqQqQqQqQqQqQqQqQq"` (empty description)

```go
func TestMFMEDetect(t *testing.T) // true for "mf_cf_2099-01.csv" + that header; false for "other.csv"
func TestMFMETransactions(t *testing.T)
//   Parse(..., "mf_cf_2099-01.csv"): 4 transactions, no error, SourcePeriod == 2099-01
//   row 1: Line 2, AccountRef "Example Card", Date 2099-01-20, Amount {-1234,"JPY"},
//          ExternalID "AbCdEfGhIjKlMnOpQrStUv", Hints{Category:"食費/食料品", IncludeInTotals:true, IsTransfer:false}
//   row 2: IsTransfer true, IncludeInTotals false
//   row 3: Description == "店, \"引用\" と\n改行", Amount {0,"JPY"}, Memo "メモ", Line 4
//   row 4: Description == "", Line 6
func TestMFMEHeaderOnly(t *testing.T) // header-only "mf_cf_2099-02.csv": 0 transactions, no error
func TestMFMEBadBytes(t *testing.T) // byte 0xFF inside row 1: error mentioning "line 2"
func TestMFMEAssetHistory(t *testing.T)
//   file "mf_asset_history_2099-01_2099-03-31.csv", header:
//   "日付","合計（円）","預金・現金（円）","株式(現物)（円）","投資信託（円）","暗号資産（円）","不動産（円）","年金（円）","ポイント（円）"
//   row "2099/03/31","2800","1000","500","400","300","0","500","100" ->
//   7 AssetClassTotal with Class in deposit_cash, stock, fund, crypto, real_estate, pension, points
//   and amounts 1000, 500, 400, 300, 0, 500, 100; no transactions
func TestMFMEAssetTotalMismatch(t *testing.T) // 合計 "2801" with the same columns -> error naming the line
```

- [ ] **Step 5: Write `tests/acceptance/m1/pluginsafety_test.go`**

```go
func TestRealPluginsAreSafe(t *testing.T)
//   Check("../../../plugins", ids of plugins.All()) returns no violations
func TestBadPluginIsCaught(t *testing.T)
//   Check on a temp dir containing testdata/badplugin copied to <tmp>/bad/ (without the ignore tag)
//   returns a violation with Plugin "bad" and Reason containing "net/http"
//   and one for a missing testdata/ folder
func TestUnregisteredPluginIsCaught(t *testing.T)
//   a safe plugin folder whose ID is not in `registered` -> violation "not registered"
```

- [ ] **Step 6: Run and show what fails today**

Run: `go test ./tests/acceptance/m1/ 2>&1 | grep -E '^(--- FAIL|ok|FAIL)'`
Expected: every test listed above FAILs (stubs), none panics, build succeeds.

- [ ] **Step 7: Commit, open a draft PR, stop**

Commit stubs and tests on branch `feat/m1-core-rules`. Push, open a **draft** PR titled "M1: acceptance tests (owner review)". In the PR body, list each test with one line saying what it pins. CI is red on this PR until Task 6: that is expected. **Stop and wait for the owner.**

The owner reviews the tests and, when they agree, adds `"Edit(/tests/acceptance/m1/**)"` to the deny list in `.claude/settings.json` themselves. That edit is the approval. Only then start Task 2.

---

## Task 2: `pluginkit` types and helpers

**Files:** Modify `pluginkit/types.go`, `pluginkit/helpers.go`. Test: `pluginkit/helpers_test.go`.

**Interfaces:** Produces everything under `pluginkit` in Task 1.

- [ ] **Step 1: Write unit tests** in `pluginkit/helpers_test.go`: `ParseYen` accepts `"1,234"`→1234, `"-500"`→-500, `"−500"` (U+2212)→-500, `"▲500"`→-500, `"１２３"`→123, rejects `""`, `"1.5"`, `"abc"`; `ParsePeriod("2099-1")` errors, `"2099-01"` ok; `Date.AddDays` across month and leap-year ends (2024-02-28 +1 = 2024-02-29); `DecodeCP932` of `[]byte{0x82,0xa0}` = "あ" and of `"a\nb\n\xff"` errors with "line 3".
- [ ] **Step 2: Run, see them fail.** `go test ./pluginkit/` → FAIL
- [ ] **Step 3: Implement.** `DecodeCP932` uses `japanese.ShiftJIS.NewDecoder()` and must fail on bad bytes: x/text replaces invalid bytes with U+FFFD, so decode line by line and treat a U+FFFD in the output as an error for that line. CSV line numbers: plugins use `encoding/csv` with `LazyQuotes = false` and `FieldPos(0)` for the record's line; no wrapper needed.
- [ ] **Step 4: Run.** `go test ./pluginkit/` → PASS
- [ ] **Step 5: Commit** `feat(pluginkit): civil date, period label, money types and parsing helpers`

## Task 3: Holiday calendar and closing periods

**Files:** Create `internal/period/holidays_jp.go`, `internal/period/HOLIDAYS.md`. Modify `internal/period/period.go`, `internal/period/calendar.go`.

**Interfaces:** Consumes `pluginkit.Date`, `pluginkit.Period`. Produces `internal/period` from Task 1.

- [ ] **Step 1: Check the holiday file's terms.** Read the Cabinet Office page for `syukujitsu.csv` (国民の祝日について) and its terms of use. If redistribution with attribution is allowed, continue. If not, stop and tell the owner (design §7 fallback: the user imports the file into the data folder).
- [ ] **Step 2: Add the data.** Download `syukujitsu.csv`, convert CP932 → UTF-8, and store it in `internal/period/holidays_jp.go` as a string constant in the same "YYYY/M/D,name" format, read by `LoadCalendar` (a `.csv` outside `testdata/` is refused by `check.sh`). Write `HOLIDAYS.md`: source URL, download date, terms and attribution text, "update once a year".
- [ ] **Step 3: Implement** `LoadCalendar`, `DefaultCalendar`, `NewRule`, `Start`, `Of`. Covered range = 1 January of the first year to 31 December of the last year in the file. Business day = not Saturday, not Sunday, not a holiday. `Start(p)`: nominal day = `startDay` of `p.Prev()` (or day 1 of `p` when `startDay == 1`), then move by the shift while not a business day. `Of(d)`: take the nominal label for `d`, then step to the previous or next label while `d` is outside `[Start(L), Start(L.Next()))`. Any date outside the range → `ErrOutsideCalendar`.
- [ ] **Step 4: Run** `go test ./tests/acceptance/m1/ -run 'Period|Rule|Calendar'` → PASS
- [ ] **Step 5: Commit** `feat(period): closing periods with Japanese holidays`

## Task 4: Money conversion

**Files:** Modify `internal/money/money.go`.

**Interfaces:** Consumes `pluginkit.Money`. Produces `MinorDigits`, `ToJPY`.

- [ ] **Step 1: Implement** with `math/big`: `amount_jpy = round_half_away_from_zero(Minor × rateMicro / (10^digits × 10^6))`. The result must fit in int64, else error.
- [ ] **Step 2: Run** `go test ./tests/acceptance/m1/ -run ToJPY` → PASS
- [ ] **Step 3: Commit** `feat(money): convert foreign minor units to yen`

## Task 5: Plugin safety check

**Files:** Modify `internal/pluginsafety/check.go`, `plugins/registry.go`. Create `internal/pluginsafety/allowlist.go`. (`scripts/check.sh` needs no change: it already runs `go test ./...`, which includes the acceptance tests.)

**Interfaces:** Produces `Check`, `plugins.All`.

- [ ] **Step 1: Implement** with `go/parser` (imports only mode plus comments). For each folder under `pluginsDir` (skip `registry.go`), for each non-test `.go` file:
  - each import must be `github.com/ojiman/kame-vault/pluginkit` or one of: `bytes`, `strings`, `strconv`, `unicode`, `unicode/utf8`, `unicode/utf16`, `errors`, `fmt`, `io`, `regexp`, `sort`, `slices`, `maps`, `math`, `time`, `encoding/csv`;
  - no `unsafe`, no `"C"`, no `//go:linkname`, no `//go:embed`;
  - the folder has `testdata/` with at least one `.csv` and one `.golden`;
  - the folder's plugin ID is in `registered`: find the `ID:` field of the `Info` literal returned by `Info()`; no literal found is a violation.
  `encoding/csv` is added to the design's list because every CSV plugin needs it; note this in the PR.
- [ ] **Step 2: Run** `go test ./tests/acceptance/m1/ -run Plugin` → PASS once Task 6 exists; until then `TestRealPluginsAreSafe` may fail only for "missing testdata" of `mfme`.
- [ ] **Step 3: Commit** `feat(pluginsafety): CI check for the plugin rules`

## Task 6: Money Forward ME plugin and its format document

**Files:** Modify `plugins/mfme/mfme.go`. Create `plugins/mfme/mfme_test.go`, `plugins/mfme/testdata/mf_cf_2099-01.csv` (CP932, made-up, same rows as Task 1), `plugins/mfme/testdata/mf_cf_2099-01.golden` (JSON of the Result), `docs/plugins/mf_me.md`.

**Interfaces:** Consumes `pluginkit`. Produces `mfme.New()`; registered in `plugins.All()`.

- [ ] **Step 1: Write the golden test** in `plugins/mfme/mfme_test.go`: parse the testdata CSV, marshal the `Result` as indented JSON, compare with the `.golden` file; `-update` flag rewrites it.
- [ ] **Step 2: Implement.** Detect: file name `mf_cf_YYYY-MM.csv` or `mf_asset_history_*.csv`, and the decoded first line equals the expected header. Parse: decode CP932 (fail on bad bytes), read with `encoding/csv`, map columns by header name (not position), `Category = 大項目 + "/" + 中項目`, `Amount{ParseYen(金額（円）), "JPY"}`, `SourcePeriod` from the file name. Asset history: one `AssetClassTotal` per class column; error when `合計` ≠ sum.
- [ ] **Step 3: Write `docs/plugins/mf_me.md`** from design §5.5: encoding CP932, LF, quoted fields, the two headers above, flag meanings (`計算対象`, `振替`), one transfer may have only one side, file name = ME period label. Structure and dummy examples only: no counts or values from any real export.
- [ ] **Step 4: Run** `go test ./...` and `bash scripts/check.sh` → PASS, including all of `tests/acceptance/m1/`.
- [ ] **Step 5: Commit** `feat(mfme): Money Forward ME export plugin`

## Task 7: Ready for review

- [ ] **Step 1:** `bash scripts/check.sh` → "all checks passed". Push; CI `check` is green.
- [ ] **Step 2:** Mark the PR ready. Ask Codex for a review following `REVIEW.md`. Fix findings; the owner merges.
