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

## 1. Get the owner's yes

Ask **once for each PR**, before anything of it becomes public, in one question that names the
steps: commit, push, the PR and its text, and the reviews. That yes covers the rounds up to
round 3: fix the findings, commit, push, bring the PR text up to date, and ask for the next
round without another question. Tell the owner after each round what came out and what you changed.

Ask again only for:

- each round after round 3, whatever is still open
- a finding that is the owner's to decide (step 6), or a fix that goes beyond the findings

The reviewer has not written any part of the change. If the chat in that pane has worked on it,
ask the owner for another reviewer.

Done when each step below that changes something on GitHub or in the pane is covered.

## 2. Get the pull request ready

- `bash scripts/check.sh` passes. If only the acceptance tests exist so far, exactly the new
  tests fail.
- The fixes are committed and pushed, and `git status --short` is empty.
- The PR description says what this round is about, with one line for each finding of the
  round before. Write it to a file and read it as a stranger would: no personal data, no local
  path, no pane ID. Then `gh pr edit <n> --body-file <file>`.

Done when the head of the PR on GitHub is your local `HEAD`.

## 3. Write the request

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
- end the answer in the chat with the full SHA, what was reviewed, and approved or not, also
  when it is not approved
- findings only in the chat; without a P1, a PR comment **in English** with `Approve: Yes`, the
  full SHA, and what was reviewed

## 4. Send it

**Before the first round of a new PR**, start with an empty chat: each capture reads the whole
one. If the PR that the chat is about is merged or closed and Codex is idle, send `/clear` in the
way described below, with Enter as a call of its own. Until then the chat stays: the owner
compares it with the approval before they merge, and Codex needs it for the next round.

Each one is a call of its own, and goes on only if the one before worked:

1. `rex capture -b <pane> --trim`: it is Codex, and it is idle.
2. `rex send -b <pane> '<request>'`. In single quotes the shell changes nothing, so the
   request has no single quote in it.
3. `sleep 3`. Codex is still taking in the long text, and an Enter that comes too early is lost.
4. `rex capture -b <pane> --trim`: the whole request, or a placeholder for a long paste, is in
   the input line.
5. `rex send-key -b <pane> enter`

A permission prompt in the pane is for the owner to answer, at any of these steps: stop there
and tell the owner.

Done when another capture shows that Codex is working on the request. If the text still
stands in the input line, send Enter again.

## 5. Wait for the answer

Right after the Enter, in the background and as a call of its own:

`bash <full path of the repository>/.claude/hooks/wait-for-codex.sh <pane>`

It looks at the pane every few seconds and prints only the last answer:

- **Exit 0**: Codex has finished, and this is its answer.
- **Exit 3**: Codex neither works nor has finished. Read the end of the pane that it printed. A
  permission prompt is for the owner, so tell them. If the request still stands in the input
  line, send Enter again.
- **Exit 4**: still working after ten minutes. Start it again, and tell the owner.
- **Exit 1**, `operation not permitted`: it ran in the sandbox. The owner has to allow it, with its
  full path, in `excludedCommands` of `.claude/settings.local.json`. Until then: `sleep 100` in
  the background, then `rex capture`.

**The pane is where the result is**: only an approval gets to GitHub, so waiting for a comment
there misses every review with a P1.

Done when Codex is idle again and its answer to this round is there. If the answer does not name
the SHA, ask for it before you use the result.

## 6. Handle the answer

- **Approved**: the answer **in the pane** says so, and the comment in
  `gh pr view <n> --json headRefOid,comments` has the same result, SHA, and scope. All agents
  post with the same GitHub account, so a comment alone proves nothing. The scope covers all
  that you asked for: an approval of the tests is none of the code. The SHA is the head now,
  and `gh pr checks <n>` is in the state that the request named.
- **Ready to merge** is more than approved: the approval is for the whole PR, and CI is green.
  An approval of tests that fail, because there is no code yet, only lets the owner lock them.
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
