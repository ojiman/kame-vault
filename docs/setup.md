# Setup

How to move from Money Forward ME (ME) to kame-vault. All names here are made up.

**Your data folder must be outside this repository**, and AI agents must not read
it. The only thing to show an agent are the result lines of `kv verify`, for example
`2026-11: ok`. Messages that start with `kv:` can have names of files, accounts, or
folders, so read them yourself.

## 1. Build

You need the Go version in `go.mod`.

```
go build -o ~/bin/kv ./cmd/kv
```

## 2. Try it first

Use a folder that you can throw away. The migration cannot be changed after the
first import that used it, so the first try should not be the real one.

```
export KV_DATA_DIR=~/kv-trial
mkdir -p -m 700 $KV_DATA_DIR/inbox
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
| `period` | when your month starts in kame-vault |
| `migration.me_period` | when your month started **in ME**. `shift` is for a start on a weekend or holiday: `none`, `previous_business_day`, or `next_business_day` |
| `migration.cutover` | the last ME month that you want to use. It must be over |

With this example, ME counts up to 24 November 2026, and the files from your bank
and card count from 25 November.

Check the file with `kv config check`.

## 3. Import the ME files

1. Export every month from ME, and the asset history. **Export the month of the
   cutover after its last day**, or its last purchases are missing.
2. Copy the files to `$KV_DATA_DIR/inbox`. Keep their names (`mf_cf_2026-11.csv`).
   kv moves them away, so keep the originals in another folder.
3. Confirm that the last month is complete, import, and compare:

```
kv migrate confirm
kv import --inbox
kv verify mf_me ~/Downloads/me-export
```

The last line needs the folder with your originals.

`kv verify` has to say `ok` for every month and for the asset history. If not, it
says how many rows are missing, extra, or changed.

| Message | What to do |
|---|---|
| these accounts are not in kv.json | add them to `account_refs`, and import again |
| rows are outside the ME period | `me_period` is not the setting that you had in ME |
| the migration cutover is not confirmed | run `kv migrate confirm`. kv asks again if the ME file or `kv.json` changed |
| … is from before … | the file is too old. Export the month again, and put it in the inbox |
| … looks like an ME file, but kv cannot read it | download it again. A name like `mf_cf_2026-11 (1).csv` has to be corrected |

A refused file stays in the inbox, and nothing of it is stored.

## 4. Do it for real

Do the same with your real data folder, for example `~/kame-vault-data`, and an
empty database. Copy `kv.json` from the trial. Then delete the trial folder: it has
your real data too.

## 5. After the move

This step needs a plugin for your bank or card. There is none in this version yet.

Add an account ref for each new source, for example a card plugin, to the **same**
account. Rows before the cutover are skipped, because ME has them. If days are
missing between ME and your first file, every import says so until you import a file
that has them.
