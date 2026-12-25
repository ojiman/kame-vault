# Review guide

For anyone reviewing a pull request here: people and AI agents. Use the version
of this file on `main`, so that a PR cannot change the rules it is judged by.

## Who reviews what

AI reviews the code. The owner decides direction and risk, and is responsible
for what is merged. The agent that wrote a change never approves it.

| Change | AI reviewer | Owner |
|---|---|---|
| High risk: touches a path in `.github/CODEOWNERS`, or changes what data an AI may see, or how money or duplicates are handled | approves | reads the PR description **and the diff of those parts** |
| Everything else | approves | reads the PR description |

The changed files decide the risk, not the author. If in doubt, it is high.

A PR can be merged when CI is green and a comment on it says `Approve: Yes`
with the full SHA of the **latest** commit. Any new commit needs a new
approval. The owner merges.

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
- **Report the kind of problem, not one line.** If the same mistake can be
  reached another way, say so and list the places you found.
- **At most 3 nits** per review. Leave the rest out.
- Do not ask for features the design does not ask for.

## Rounds

- Findings go to the author in the review chat, not to GitHub. Only the
  approval is posted there: SHA, what was checked, and findings left open by
  the owner's decision. The repository is public: no personal data, no local
  paths.
- The author fixes every case of a finding, not only the one reported, and
  says how they searched for the others.
- A re-review checks only the fixes and anything new in the diff. Do not
  re-review the whole change.
- If P1 findings are still open after **three** rounds, stop. The owner decides
  how to go on: another approach, a smaller change, or an accepted risk. The
  result still needs an approval on the latest commit.
