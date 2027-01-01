# kame-vault

A self-hosted app for household accounts and asset tracking, for users in Japan.

- **Your data stays on your machine.** No bank or card login data is stored.
  No transaction data is sent to outside services. No telemetry.
- **Your pace, not real-time.** You download the official CSV files from your bank,
  card, and securities company when you like, for example every weekend, and
  import them. The pages show how old each number is.
- **One plugin per institution.** Each bank, card, or securities company is
  supported by its own import plugin. The core does not know any institution.
- **Japan first.** Shift_JIS CSV files, NISA and taxable accounts, and Japanese
  national holidays are supported from the start.

## Status

In development. The import of statement files and the move from Money Forward ME
work on the command line ([setup guide](docs/setup.md)), and there is a page with your
transactions. There are plugins for one card company and one bank. What comes next is in the
[roadmap](docs/roadmap.md). The design is made in public, in pull requests.

## How this project is built

This project is built by one person together with AI coding agents.
Requirements, design decisions (ADRs), and reviews are kept in this
repository and its pull requests, so the whole process can be followed.

## Important rule

**Never commit real data.** CSV files, database files, and backups must stay
outside this repository. See [.gitignore](.gitignore). Test data must be
made-up (dummy) data.

## License

[MIT](LICENSE)
