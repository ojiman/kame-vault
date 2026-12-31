---
name: codex-review
description: Ask Codex in another Rex pane to review a pull request, and handle its answer. Use when the owner asks for a Codex review or a re-review, or when a review that you requested should be finished.
argument-hint: "<Codex pane> <PR number>"
---

# Codex review

`REVIEW.md` has the rules: rounds, severity, what counts as an approval. This is how to get a
request to Codex and its answer back.

The pane ID changes with every terminal session. Take it from the arguments or from this
conversation, or ask the owner.

Run each `rex`, `gh`, and `git push` command alone: no pipe, `cd`, variable, or redirection.
Only then does it match `excludedCommands` in `.claude/settings.json` and get out of the sandbox.

## 1. Get the pull request ready

- `bash scripts/check.sh` passes. If only the acceptance tests exist so far, exactly the new
  tests fail.
- The fixes are committed and pushed, and `git status --short` is empty.
- The PR description says what this round is about, with one line for each finding of the
  round before. Write it to a file, then `gh pr edit <n> --body-file <file>`.
- The owner said yes to this review. One yes can cover commit, push, PR text, and review.
  After round 3 with an open P1, that yes has to name the further round.

Done when the head of the PR on GitHub is your local `HEAD`.

## 2. Write the request

In the language of the review chat, in one paragraph:

- PR number, what is reviewed (tests or code), round, and the **full** SHA of the head
- the range: everything, or from the last reviewed commit on
- for each finding of the last round: what was changed, or why it stays
- what to look at closely, from the plan
- what is out of scope: risks that the owner accepted
- which state is right: CI green, or red because there are only tests
- follow `REVIEW.md` on `main`
- change no file in the repository; try things only in a temporary folder outside it, with
  made-up data; do not open the data folder or the private repository
- findings only in the chat; without a P1, a PR comment with `Approve: Yes`, the full SHA, and
  what was reviewed

## 3. Send it

Four separate calls:

1. `rex capture -b <pane> --trim`: it is Codex, and it is idle. If it shows a permission
   prompt, that one is for the owner to answer.
2. `rex send -b <pane> "<request>"`, with `\$` for a dollar sign and no backticks
3. `sleep 3`. Codex is still taking in the long text, and an Enter that comes too early is lost.
4. `rex send-key -b <pane> enter`

Done when another capture shows that Codex is working on the request. If the text still
stands in the input line, send Enter again.

## 4. Wait for the answer

`sleep 100` in the background, then read the pane with `rex capture`. A review takes one to
three minutes. **The pane is where the result is**: only an approval gets to GitHub, so waiting
for a comment there misses every review with a P1.

Done when the answer to this round is there, with its SHA. If Codex is still working, wait again.

## 5. Handle the answer

- **Approved**: `gh pr view <n> --json headRefOid,comments` shows `Approve: Yes` with the SHA
  that is the head now, and `gh pr checks <n>` is green.
- **Findings**: check each one against the code and the design before you change anything.
  Look for other cases of the same kind. If the same kind comes back in the next round, the
  approach is wrong: replace it, instead of adding one more case.
- **A finding against a locked test or a decision of the owner**: the owner decides. Give the
  options and your recommendation.
- **A P2 or nit after an approval**: a fix is a new commit and needs a new approval. Say if it
  is worth another round.

Then tell the owner: approved or not, each finding in plain words, what you did, and what is
theirs to do. Findings go into the PR description as one line each, not into comments. For high
risk, name the files that the owner has to read. The owner merges.
