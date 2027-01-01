# Setup

How to move from Money Forward ME (ME) to kame-vault. All names here are made up.

**Your data must be outside this repository**, and AI agents must not read it. Put
everything under `~/kame-vault-data`, also the trial and the files from ME. For that
folder only, the settings of this repository block the file tools and the sandboxed
commands of Claude Code. They do not stop other agents, or commands outside the sandbox.
Run the commands in your own terminal, not through an agent. The only thing to show an agent are the result lines of `kv verify`, for example
`2026-11: ok`. Messages that start with `kv:` can have names of files, accounts, or
folders, so read them yourself.

## 1. Build

You need the Go version in `go.mod`.

```
go build -o ~/bin/kv ./cmd/kv
```

If your terminal then says `command not found: kv`, it does not look in `~/bin`. This
line changes that for the terminal that is open. To keep it, put it in `~/.zshrc` too:

```
export PATH="$HOME/bin:$PATH"
```

## 2. Try it first

Use a folder that you can throw away. The migration cannot be changed after the
first import that used it, so the first try should not be the real one. `KV_DATA_DIR` is
for the terminal that is open, so set it again in each new one.

```
export KV_DATA_DIR=~/kame-vault-data/trial
mkdir -p -m 700 ~/kame-vault-data ~/kame-vault-data/me-export $KV_DATA_DIR $KV_DATA_DIR/inbox
```

Write `$KV_DATA_DIR/kv.json`:

```json
{
  "accounts": [
    {"id": "card", "name": "Example Card", "kind": "card", "currency": "JPY"},
    {"id": "bank", "name": "Example Bank", "kind": "bank", "currency": "JPY"}
  ],
  "account_refs": [
    {"plugin": "mf_me", "ref": "Example Card in ME", "account": "card"},
    {"plugin": "mf_me", "ref": "Example Bank in ME", "account": "bank"}
  ],
  "source_categories": {
    "mf_me": {
      "食費/食料品": "食費/食料品",
      "食費/カフェ": "食費/外食"
    }
  },
  "period": {"start_day": 25, "shift": "previous_business_day"},
  "migration": {
    "me_period": {"start_day": 25, "shift": "previous_business_day"},
    "cutover": "2026-11"
  }
}
```

| Key | What to write |
|---|---|
| `accounts` | your accounts. `id` is your own short name; it stays the same forever |
| `kind` | `bank`, `card`, `securities`, `pension`, `crypto`, `points`, `emoney`, `cash`, `real_estate`, or `loan` |
| `account_refs` | `ref` is the name in the ME column 保有金融機関, exactly as it is there. If one is missing, the import names it |
| `source_categories` | where the categories of ME go (section 4). You can add it later |
| `period` | when your month starts in kame-vault |
| `migration.me_period` | when your month started **in ME**. `shift` is for a start on a weekend or holiday: `none`, `previous_business_day`, or `next_business_day` |
| `migration.cutover` | the last ME month that you want to use. Not the newest one: see below |

**Which ME accounts belong together** has to be right before the first import: after that,
an account ref that was used cannot get another account. Some plugins see several cards as
one account. For `smbc_card`, that is all cards of one Vpass login. If ME had an account for
each of them, give all of them the same `account` here.

**Do not take the newest ME month as the cutover.** Some purchases, for example motorway
tolls, reach the card company weeks later. If ME did not have them yet when you exported
it, they are lost: kv skips them in the card file, because they are from before the
cutover, and it cannot notice that. So take a month that ended at least a month before ME
got its last data, and export that month from ME only then. This makes it unlikely, but not
impossible: a purchase can arrive even later. The example is right for ME data up to the
end of December 2026 or later.

With this example, ME counts up to 24 November 2026, and the files from your bank
and card count from 25 November.

To see first if everything comes in, leave `cutover` out. Then the trial compares
all months, and `kv migrate confirm` is not needed.

Check the file with `kv config check`.

## 3. Import the ME files

1. Export every month from ME, and the asset history. **Export the month of the
   cutover after its last day**, or its last purchases are missing.
   Put the files in `~/kame-vault-data/me-export`, and keep their names
   (`mf_cf_2026-11.csv`). Count them: kv cannot know that you forgot a month.
2. Copy them to the inbox. kv moves them away from there; the originals stay for
   `kv verify`. `-p` keeps the time of the file, which kv needs to notice an export
   that is too early:

```
cp -p ~/kame-vault-data/me-export/mf_*.csv $KV_DATA_DIR/inbox/
```

3. Confirm that the last month is complete (not needed without `cutover`). Then see
   what is missing in `kv.json`. Nothing is imported. Repeat until nothing is
   `REFUSED`:

```
kv migrate confirm
kv import --inbox --dry-run
```

   With many files, this lists each missing account once (macOS). Without `LC_ALL=C`,
   `sort -u` can drop Japanese names. Copy each name with its quotes into `ref`:

```
script -q /dev/null kv import --inbox --dry-run | grep 'not in kv.json' | sed 's/.*: \[//' | grep -oE '"([^"\\]|\\.)*"' | LC_ALL=C sort -u
```

4. Import and compare. `kv verify` needs a terminal, so do not send its output
   through a pipe:

```
kv import --inbox
kv verify mf_me ~/kame-vault-data/me-export
```

`kv verify` has to say `ok` for every month and for the asset history. If not, it
says how many rows are missing, extra, or changed.

| Message | What to do |
|---|---|
| these accounts are not in kv.json | add them to `account_refs`, and import again |
| rows are outside the ME period | `me_period` is not the setting that you had in ME |
| the migration cutover is not confirmed | run `kv migrate confirm`. kv asks again if the ME file or `kv.json` changed |
| … is from before … | the file is too old. Export the month again, and put it in the inbox |
| … looks like an ME file, but … | download it again. A name like `mf_cf_2026-11 (1).csv` has to be corrected |

A refused file stays in the inbox, and nothing of it is stored.

## 4. Categories

kv has a short list of categories. ME has many more, so you say once where each of them
goes. A category is `major/minor`, or only `major`, and always has its full name.

1. In `source_categories`, write the ME category (大項目/中項目) on the left and yours on
   the right. A name on the right that is not in the list is refused.
2. Look at what has no category yet. It is one line for each shop, the newest first, and
   below them the ME categories that you have not written down yet:

```
kv review
```

3. Set the rest by hand, as much as you like. The number is the first one in the line.
   kv then uses the category for this shop from now on, and for older rows of the shop
   that have none. A row that has a category keeps it:

```
kv categorize 123 食費/外食
kv categorize 123 none
```

`none` makes the row uncategorized again. A new row that is not from ME also gets a
category if the last three ME rows of the same account and shop agree on one.

Transfers and rows that ME does not count (計算対象) are not in the review.

The list is in the [design](superpowers/specs/2026-12-19-product-design.md) (6.10); a wrong
name in `kv categorize` shows it too. For your own list, write **all** of your categories
in `kv.json`:

```json
"categories": [
  {"name": "食費", "minor": ["食料品", "外食"]},
  {"name": "ペット"}
]
```

You can change `source_categories` at any time: kv applies it again, and keeps what you
set by hand. If you remove or rename a category that your own choices use, kv stops until
you say where it goes. To rename one, change three things in the same edit: the name in
`categories`, the same name on the right side of `source_categories`, and
`category_changes`, with the old name on the left:

```json
"categories": [
  {"name": "食費", "minor": ["食料品", "外で食べる"]},
  {"name": "ペット"}
],
"source_categories": {
  "mf_me": {
    "食費/食料品": "食費/食料品",
    "食費/カフェ": "食費/外で食べる"
  }
},
"category_changes": {"食費/外食": "食費/外で食べる"}
```

What you set by hand is only in the database. Until kv has an export, **copy the whole data
folder** from time to time, while no `kv` is running.

## 5. Do it for real

The cutover is for all accounts and is fixed after the first import that uses it. So look
at each account that you want to follow first, also if kv has no plugin for it yet: from
which date on can you download its files later? A bank often gives you years of
transactions with balances. A list of holdings has only the values of that day: the days
on which you do not download it are missing from the asset history for good.

Do the same with your real data folder, for example `~/kame-vault-data/main`, and an
empty database. Copy `kv.json` from the trial. What you set with `kv categorize` stays in the
trial, so set only a few there. **If the trial had no `cutover`, add it
now**: without it, kv refuses the files of your bank and card for accounts that are
also in ME. Follow section 3 again, with `kv migrate confirm`. Then delete the trial folder: it has
your real data too.

## 6. After the move

From the cutover on, purchases come from the files of your bank and card. kv has plugins
for one card company and one bank so far:

| Plugin | Files | `ref` |
|---|---|---|
| `smbc_card` | 三井住友カード: the CSV files of Vpass, one for each payment month ([format](plugins/smbc_card.md)) | `vpass` |
| `sony_bank` | ソニー銀行: the CSV file of the ordinary account in yen, `FutsuRireki.csv` ([format](plugins/sony_bank.md)). Not time deposits or foreign money yet | `ordinary` |

Add an account ref for each, to the **same** account as in ME:

```json
{"plugin": "smbc_card", "ref": "vpass", "account": "card"},
{"plugin": "sony_bank", "ref": "ordinary", "account": "bank"}
```

All cards of one Vpass login are one account, because the files cannot tell them apart. If
ME had an account for each card, they need the same `account` before the ME files are
imported (section 2). If they are already imported as different accounts, start again with
an empty data folder and a copy of `kv.json`, and follow section 3 again. What you did by
hand is not in the files, so do that again too: `kv migrate confirm`, `kv categorize`, and
`kv matched add`.

**The first time**, import the file of every payment month that has a purchase on or after
the cutover date, and a bank file that starts a few days before that date. Rows before that
date are skipped, because they should come from ME
(section 2 says which ones can be missing there). If days are
missing between ME and your first file, every import says so until you import a file that
has them.

**Each week:**

1. Download the payment months that are not final yet, and each month once more when it is
   final. Keep the names (`202701.csv`, also `202701 (1).csv`): the payment month is only
   there.
2. Download the bank file so that it starts a few days before the end of the last one.
3. Put them in the inbox, and run `kv import --inbox`. The order does not matter, and a
   row that is in more than one file is stored once.

When the file of a month is final, kv compares it with what it stored before:

| Message | What it means |
|---|---|
| … stored card rows are not in the final file | They were cancelled, they moved to another payment month, or their amount changed. In the last two cases the purchase is now stored twice. kv lists them and removes nothing. Look at them on the page (section 7, 「確定明細にない」), and leave out of totals what is wrong there. kv repeats this with every import until none is left |
| kv already has a final file for …, and its rows are not the same | A payment month has one final list. Download the file again, and look if it is for the right month |
| line …: … | The file has something that the plugin does not know, for example a refund or instalments. Nothing of the file is stored. Please open an issue, without anything from the file |

### The balances of the bank

A bank file says what the account had after each row. So kv can check if rows are missing,
or are there twice. After each import it says up to which day it has checked them, and where
they do not fit:

```
1 places where the stored bank rows do not fit the balances: a row is missing, there twice, or wrong
  [bank] after 2027-01-10 up to 2027-01-24: -300 JPY is not in the rows
```

- **An amount is missing:** most often a file was left out. Download these days again.
- **A row is there twice,** for example because the bank changed its description: leave one
  of them out of totals on the page (section 7). Then the message ends.
- **Where nothing is said, something can still be missing:** rows that add up to zero, rows
  after the last balance, and an amount that is the same as that of a row you left out of
  totals in these days, with the other sign.

### Transfers between your accounts

Money that you send to another account of your own is no spending, but a bank file does not
say so. Show kv one such row, with its number from the page or from `kv review`:

```
kv transfer 123
```

kv lists this row and all others of the account with the same description, and asks. After a
yes they are in no total, and the same rows of later files are not either.

- **Look at the list, here and after each import.** If a payment to somebody else has the same
  description, it would disappear from your spending. Then use `kv transfer 123 --only`, for
  each transfer. Taking the mark from one payment is not enough: kv still marks the next one.
- **The payment of a card** is a transfer only if kv gets the files of that card. Then the
  purchases are counted already. For any other card, leave the payment as it is: it is all
  that kv sees of your spending.
- `kv transfer 123 --off` takes the mark back, and `kv transfer` shows what kv remembers
  for later rows.

## 7. Look at your transactions

```
kv serve
```

It prints an address. Open it in a browser on the same computer. The first time, the page
asks for a key. Show it in a second terminal, and let the browser save it if you like:

```
kv web-key show
```

You stay logged in for 90 days, also after a new start of kv. Ctrl-C ends `kv serve`.

- **The key opens all of your data.** It is in the file `web-key` in the data folder, so
  a copy of the folder has it too. If somebody else could have seen it, run
  `kv web-key reset`: then every browser needs the new key.
- Only this computer can open the page. Another program on it that has a page of its own can
  get the cookie of kv, if you open that page in the same browser.
- You can run `kv import` while the page is open. Load the page again to see the new rows.
  After a change of `kv.json`, start `kv serve` again.
- If the address is in use, take another port: `kv serve --addr 127.0.0.1:8081`.

### What you can do there

- **確認が必要** lists spending of all months that is large, from a shop that is new, or
  there more than once. A payment that is about the same every month does not count as large. Mark a row
  as checked when you know what it was. It never comes back, except for a new equal row.
- **Category.** A new choice also fills the other rows of the same shop that have none, and
  kv remembers it for later imports. The page says how many it filled, and can take the last
  change back, until there is another change, a new row of the shop, or a new start of kv.
- **番号** is the number of the row for commands like `kv transfer`.
- **計算対象.** A row that you leave out is in no total. That is for cancelled purchases,
  and for card rows that the final file does not have (**確定明細にない**).

kv needs to know from which day on spending is to check: that is the cutover date, or
`check.from` if you want another one. Without both, `kv serve` does not start. `large_amount`
is from how many yen on a row is large (10,000 if you do not write it):

```json
"check": {"from": "2026-12-25", "large_amount": 10000}
```

The first start of a new version of kv can change the database so that older versions refuse it.
Copy the data folder before, while no `kv` is running.
