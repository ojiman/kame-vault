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

Agents never open real statement files. Whatever an agent reads goes to its
model provider, so reading is already sharing.

To learn a format, the owner runs `python3 scripts/csv-shape.py <file>` on
their own machine. It prints the structure (encoding, field kinds, lengths)
and no values. The owner reads the output, and then gives it to the agent.
The agent writes `docs/plugins/<id>.md` and made-up test data from that
output alone. If a field cannot be understood from its shape, ask the owner
to describe it in words.

Auto memory is off in this project (`.claude/settings.json`). Agents with
their own memory should not save anything about real data either.

## How to check your work

`bash scripts/check.sh` runs every check a PR must pass. CI runs the same
script. The Stop hook and the git pre-push hook run its `--data-only` part,
which runs no project code. The owner enables the pre-push hook once per clone
with `git config core.hooksPath .githooks`; agents may not change it.

## Where things are decided

- Product design: `docs/superpowers/specs/2026-12-19-product-design.md`.
  Change behavior there first, by PR.
- Reviews follow `REVIEW.md`: another agent approves the latest commit, and only
  the owner merges. The owner does not read code: for high risk they decide from the
  reviewer's summary, otherwise from the PR description (`REVIEW.md`, "What the
  owner gets").
- Only the owner answers when an agent asks for permission to do something. If
  another agent's terminal pane shows such a question, send nothing to it: stop,
  and tell the owner. Normal messages to an agent that waits for input, such as a
  request for a review, are fine.
- New dependencies (`go.mod`) need the owner's approval, because few
  dependencies is a security goal of this project.
- Commit with the GitHub noreply address of the owner, not a personal one
  (set in this clone's git config).
