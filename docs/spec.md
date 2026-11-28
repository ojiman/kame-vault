# kame-vault Specification

Status: Draft v0.1 (2026-11-28)
Owner: ojiman

This document is the main place for requirements. Change it by pull request,
so that every change is reviewed and has a history.

Marks used in this repository:

- **[Decided]** The owner has agreed.
- **[Proposal]** Claude suggests this. The owner has not decided yet.
- **[Assumption]** We believe this is true, but we have not checked it.
- **[Open]** A question that needs an answer.

---

## 1. Goal

Stop using Money Forward ME (ME) and keep the same quality of monthly checks
for household spending and assets, with your own app. **[Decided]**

### 1.1 Why (use these to make design decisions)

1. **Security.** Do not give data or login data to outside services. This reduces
   the risk of cyber attacks and data leaks.
2. **Cost.** Use the money for ME on AI services instead.

When two designs are both possible, choose the one that keeps data on your own
machine and needs fewer outside services.

### 1.2 Definition of done

1. Statements from Sumitomo Mitsui Card (SMBC Card), Sony Bank, and Nomura
   Securities can be imported with **15 minutes of work or less per month**.
2. You can see these views by **closing month** (the month starts on the 25th,
   see 4.1): monthly income and spending, spending by category, asset history,
   asset breakdown, and budget vs. actual.
3. The ME history since 2015 is migrated.

### 1.3 Who does what

| Area | Rule |
|---|---|
| Claude may do | Design, code, tests, documents, pull requests in this repository |
| Needs owner approval | Merge, new outside services or libraries, changes that break the data structure, any action on a financial website |
| Never | Any action on financial websites other than viewing and downloading, storing login data, sending statement data outside |

---

## 2. Users and usage

- One user (the owner). No sharing with family for now. **[Decided]**
- Used once a month at the **monthly close**. Real-time sync is not needed. **[Decided]**
- Purposes of the monthly check: **[Decided]**
  1. Make sure assets are not going down.
  2. Find strange or wrong card charges.
  3. See trends and find things to improve.

---

## 3. Functional requirements

### 3.1 Views

| ID | View | Notes |
|---|---|---|
| V1 | Monthly income and spending | By closing month. Show the last 6 to 12 months side by side. |
| V2 | Spending by category | Major and minor category. Compare with the previous month and the same month last year. |
| V3 | Asset history graph | Total assets, total debt, and net worth. 1M / 3M / 6M / 1Y / all. |
| V4 | Asset breakdown | By asset class and by account. Show NISA and taxable accounts separately. |
| V5 | Budget vs. actual | Monthly budget by category. Fixed costs and variable costs. |
| V6 | Card charge check | List of card charges for the month. Highlight new merchants and unusual amounts. **[Proposal]** |

### 3.2 Budget

- A monthly budget by category. **[Decided]**
- Current ME setting, for reference: about 375,000 yen per month (variable 175,000,
  fixed 200,000), savings goal about 325,000 yen per month.
  The ME CSV does not include budgets, so we enter them again by hand. **[Decided]**

### 3.3 Assets and debts to support

| Type | Examples | How to get the data |
|---|---|---|
| Bank deposit (JPY) | 6 banks | CSV or manual balance |
| Foreign currency deposit | USD savings and time deposits (Sony Bank, SMTB) | Balance in USD + FX rate |
| Securities | Japanese stocks, US ETF, mutual funds (Nomura) | CSV. Must separate **NISA** and **taxable (tokutei) accounts** |
| Pension | Defined contribution pension (Nomura) | Manual or CSV |
| Crypto assets | 3 exchanges | Manual balance |
| Points | SMBC points, d POINT, etc. | Manual balance (optional) |
| Cash | Wallet | Manual entry |
| Real estate | Own apartment | Manual valuation |
| Mortgage | Sony Bank | Manual balance |

- Net worth = total assets − total debts. ME shows real estate as 0 yen today, so
  net worth in ME is not correct. We should fix this. **[Proposal]**

### 3.4 Import sources

| Priority | Source | Type | Automation |
|---|---|---|---|
| 1 | ME export (one time) | History since 2015 | One-time migration |
| 2 | SMBC Card | Card statement CSV (about 80% of all transactions) | Automate the download |
| 3 | Nomura Securities | Holdings and trade history | Automate the download |
| 4 | Sony Bank | Bank statement CSV | Manual download is OK |
| 5 | Others (about 25 links in total) | Balances | Manual entry is OK at first |

### 3.5 Import and automation policy **[Decided]**

- Monthly manual CSV work is a burden. Automate as much as possible.
- **Login and two-factor authentication are always done by the owner.**
- AI (Computer Use) only downloads the official CSV from a screen where the owner
  is already logged in. Its permission is limited to **view and download**.
- For banks that can send money, manual download is OK. Cards and securities are
  targets for automation.
- **Parsing, removing duplicates, and categorizing are done by app code, not AI.**
  AI only moves the steps forward and helps with transactions that the rules
  cannot categorize.
- Write the steps as Skills in SKILL.md format, so any AI provider can run them.
  Put the real work in a CLI.
- Keep raw statement data inside the app. Send as little as possible to AI companies.

---

## 4. Business rules

### 4.1 Closing month (25th start) **[Decided]**

- A closing month starts on the **25th** (payday).
- If the 25th is a Saturday or Sunday, the month starts on the **business day before**.
- The month ends on the day before the next month starts.
- The **label** of a closing month is the calendar month in which it **ends**.
  Example: `2026-10` = 2026-09-25 to 2026-10-22, because 2026-10-25 is a Sunday
  and the next month starts on Friday 2026-10-23.

**[Open] Q1.** Do Japanese national holidays also move the start date?
The ME export notes say "Saturday, Sunday, or holiday", but the project
requirements say only "Saturday or Sunday". If holidays count, we need a
holiday calendar file (see the ADR).

### 4.2 Transfers

- Moves between your own accounts (for example, bank → card payment, bank →
  securities) are **transfers**. They are not income or spending.
- They must not be counted twice in V1 and V2.

### 4.3 Money

- Store yen as **integer yen**. Never use floating point for money.
- Foreign currency: store the original amount and currency, and the JPY value
  with the FX rate and its date.

---

## 5. Non-functional requirements

| ID | Requirement |
|---|---|
| N1 | Runs on the current Mac. Later moves to a Mac mini with Docker, and can be viewed from iPhone. **[Decided]** |
| N2 | Outside access (Tailscale, etc.) will be decided later. Until then, listen on localhost only. **[Decided]** |
| N3 | No outside network calls at runtime. No telemetry. No CDN for web assets. **[Proposal]** |
| N4 | All data in one data folder, outside the repository. Easy to back up and move. **[Proposal]** |
| N5 | Import is idempotent: importing the same file twice gives the same result. **[Proposal]** |
| N6 | Every imported row can be traced back to its source file and line. **[Proposal]** |
| N7 | Monthly close takes 15 minutes or less (same as 1.2). |

---

## 6. Data handling

- Raw data from ME screens can be used inside this project. It will be deleted
  in the future. **[Decided]**
- Real data is never committed to this repository. Tests use dummy data only.
- The ME contract ends on **2026-12-12**. The export is already done (2026-11-28).

---

## 7. Out of scope (for now)

- Automatic login or API connection to banks.
- Family sharing.
- Receipt photos (OCR).
- Tax return support.

---

## 8. Open questions

| ID | Question | Why it matters |
|---|---|---|
| Q1 | Do holidays move the closing month start? | Period calculation (4.1) |
| Q2 | Cutover date: import ME up to which closing month? See import-design.md. | Avoid double counting |
| Q3 | Is the pension iDeCo or company DC? | Labels only |
| Q4 | Keep ME categories as they are, or make a new category list? | Category rules and history comparison |
| Q5 | Which tech stack? See ADR 0001. | Everything else |

## 9. References

- `/mnt/project-files/マネーフォワード ME 調査レポート.html` (ME research report, project files)
- `/mnt/project-files/research/mf-usage-snapshot.md` (ME usage snapshot, project files)
