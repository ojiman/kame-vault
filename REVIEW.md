# Review guide

For anyone reviewing a pull request here: people and AI agents.

## The worst failures

Look for these first. One of them is enough to block a merge.

1. **Personal data leaves the user's machine or enters this repository.**
   Real statements, amounts, account lists, or names in commits, test data,
   logs, or agent-mode output (design §8). This repository is public, and a
   leak cannot be taken back.
2. **A plugin does more than read the file it is given** (design §5.3).
3. **Money is wrong.** Floats for money, totals that mix currencies or skip
   `amount_jpy` rules, rounding that differs from the design (§6.5).
4. **A transaction is counted twice or dropped silently** (§6.4, §6.7).

The design is `docs/superpowers/specs/2026-12-19-product-design.md`.

## How to report

- Each finding: severity (**P1** blocks merge, **P2** should fix, **nit**),
  file and line, and **evidence**: a failing input, a command, or the exact
  text in the design it breaks. No evidence, no finding.
- For new or changed files in `testdata/`: check that the values are
  obviously made up (for example dates in 2099, names like `EXAMPLE STORE`).
  A small real file looks the same to `scripts/check.sh` as a dummy one.
- **At most 3 nits** per review. Leave the rest out.
- Do not ask for features the design does not ask for.

## Rounds

- A re-review checks only the fixes and anything new in the diff. Do not
  re-review the whole change.
- If P1 findings are still open after **two** rounds, stop and hand the
  decision to the owner, with the open findings listed.
