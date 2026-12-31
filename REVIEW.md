# Review guide

For anyone reviewing a pull request here: people and AI agents. Use the version
of this file on `main`, so that a PR cannot change the rules it is judged by.

## Who reviews what

AI writes and reviews the code. **No person reads it before the merge.** The
owner decides what the product should do and which risks to take, and is
responsible for what is merged. For high risk they decide from the **reviewer's
summary**, not from the words of the author. The agent that wrote a change never
approves it.

| Change | AI reviewer | Owner |
|---|---|---|
| High risk: touches a path in `.github/CODEOWNERS`, or changes what data an AI may see, or how money or duplicates are handled | approves the code and the description, **and writes the summary** | answers the decisions in the summary |
| Everything else | approves the code | reads the PR description |

The changed files decide the risk, not the author. If in doubt, it is high. A
path counts if it is listed in `CODEOWNERS` on `main` or in the PR, so removing
a path from the list is itself high risk.

The owner merges, when all of these are true:

- CI is green.
- A reviewer that did not write the change approved the **latest** commit, in the
  review chat, with `Approve: Yes` and the full SHA. A PR comment repeats this.
  Any new commit needs a new approval.
- The approval is real. All agents post with the owner's GitHub account, so the
  comment alone does not show who wrote it: the owner checks that the review
  chat says the same.
- For high risk: the approval has a summary (see below), and the owner has answered
  every decision in it. The PR does what the answers say. If it does not, the PR
  changes first, and needs a new approval.

## What the owner gets

For high risk, the reviewer writes a summary in the review chat, together with the
approval and its SHA, in the language of the chat. It is written from the diff,
not copied from the PR description. The author cannot change it later, so it does
not matter for the decision if the PR description changes after the approval.

For each high-risk change, the summary and the PR description say, in words that
need no knowledge of the code:

- **What changes** for the person who uses kv.
- **What can go wrong**, and how bad that is.
- **What prevents it**, and how that was checked: for what kv does, the test that
  shows it. For a rule that people or agents have to follow, say what enforces
  it, or that nothing does.
- **What risk stays.**
- **The decision**, if there is one: the options, what each costs, and a
  recommendation. It is only a decision if another answer would change the PR.
  Otherwise write "No decision". If the owner has answered already, say what.

Never ask the owner to read a file or a diff.

## What the reviewer checks besides the code

Nobody else notices if these are wrong:

- **The description is true and complete.** Compare it with the whole diff. A
  wrong statement, or a high-risk change, a risk, or a decision that is not
  there, is a P1: the description is the public record of the change. If it
  changes after the approval in more than the owner's answers and the record of
  the review, the reviewer looks at it again.
- **The tests prove what the owner approved.** Go through the list of tests in
  the plan, and the parts of the design that the PR touches. For each thing that
  kv should do, find the test that fails if kv does it wrong. One without a test
  is a P1. This is about kv, not about rules for people and agents.
- **Locked tests are as the owner locked them.** Compare each folder in
  `tests/acceptance/` on its own: every one that is on `main`, with `main`. One
  that this PR adds, with the commit of the reviewer's own approval of the tests,
  from before there was code. Do not take that SHA from the author. If there is
  no such approval, a test changed since, or nothing shows that the owner agreed
  to lock that version, review it as new, and name it in the summary as a decision
  for the owner.

Two agents can miss the same mistake. For some amounts there is a check against
something that is not our code: `kv verify` compares the transactions up to the
cutover, and the asset history, with the export of Money Forward ME, and card
rows are compared with the final file of their payment month, once there is one.
Nothing like that exists for other amounts.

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

- Reviews happen in the review chat, and the result is what stands there. Only the
  approval goes to GitHub: SHA, result, and what was checked. The reviewer posts
  it, or the owner copies it if the reviewer has no access to GitHub. The author
  never posts it.
- The author keeps the record in the PR description: one line per finding, with
  the fix or the reason it stays. No copy of the discussion.
- Both are public: no personal data, no local paths.
- The author fixes every case of a finding, not only the one reported, and
  says how they searched for the others.
- A re-review checks only the fixes and anything new in the diff. Do not
  re-review the whole change.
- The first review is round 1, and each re-review is one more. If P1 findings
  are open after round **3**, stop. The owner decides how to go on: another
  approach, a smaller change, or an accepted risk. A further review needs the
  owner's word, and the result still needs an approval on the latest commit.
