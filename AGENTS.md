# Notes for AI agents

This file is for Claude Code, Codex, and other agents. It only says what the
code and docs cannot tell you.

## This repository is public

It is a portfolio: anyone can read every commit, PR, and issue. Anything that
leaks here cannot be taken back. So:

- Personal things (own account list, budgets, amounts, own goals and dates,
  ops notes, real config) go to the owner's **private** repository
  `kame-vault-ops`, never here. Ask if unsure where something belongs.
- Test data is made up. `scripts/check.sh` rejects data files outside
  `testdata/` and large files inside it.

## Real statement files

The owner allows reading real CSV files on this machine, to write a format
document (`docs/plugins/<id>.md`) or to debug a parser, because guessing a
format is worse. What you take from them is the **structure** only: columns,
encoding, quirks. Never write a real value anywhere: not in the repository,
commits, PR text, issues, test data, or memory. Auto memory is off in this
project for that reason (`.claude/settings.json`); agents with their own
memory should not save anything from these files either.

## How to check your work

`bash scripts/check.sh` runs every check a PR must pass. CI runs the same
script, and a Stop hook runs it before Claude Code finishes.

## Where things are decided

- Product design: `docs/superpowers/specs/2026-12-19-product-design.md`.
  Change behavior there first, by PR.
- Reviews follow `REVIEW.md`.
- The owner merges. New dependencies (`go.mod`) need the owner's approval,
  because few dependencies is a security goal of this project.
- Commit with the GitHub noreply address of the owner, not a personal one
  (set in this clone's git config).
