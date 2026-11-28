# kame-vault

A personal app for household accounts and asset tracking.
It replaces Money Forward ME for one person, and it runs only on your own Mac.

- No bank or card login data is stored in this app.
- No transaction data is sent to outside services.
- You import official CSV files once a month ("monthly close").

## Documents

| Document | What it covers |
|---|---|
| [docs/spec.md](docs/spec.md) | Goals, requirements, and scope |
| [docs/data-model.md](docs/data-model.md) | Tables and the rules for money, periods, and categories |
| [docs/import-design.md](docs/import-design.md) | How CSV import works, starting with the ME migration |
| [docs/me-csv-format.md](docs/me-csv-format.md) | Format of the Money Forward ME export files |
| [docs/adr/0001-tech-stack.md](docs/adr/0001-tech-stack.md) | Recommended tech stack and Docker setup (proposal) |

## Important rule

**Never commit real data.** CSV files, database files, and backups must stay outside
this repository. See [.gitignore](.gitignore). Test data must be made-up (dummy) data.
