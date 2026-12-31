---
name: acceptance-tests
description: Write the acceptance tests of a milestone before its code, prove that they notice mistakes, and get them locked by the owner. Use when a plan reaches its acceptance tests, or when a locked test looks wrong.
---

# Acceptance tests

They are the owner's definition of "correct". They come before the code, in one batch, and the
owner locks them. After that no agent can edit them, so a gap found later is expensive.

## 1. Collect the rules

List each rule of the design that this milestone brings, with its section. If the design leaves
open what a user would see, settle that first, in the design.

Done when every rule in the list can be tested as it is written.

## 2. Write the tests

In `tests/acceptance/<milestone>/`, through what a user touches: commands, files, the page. The
package comment names every mark, address, and word that the code has to match.

- **Ask for what the design says, and no more.** An order, a look, or a wording that the design
  leaves open stays open. Otherwise correct code fails, and the lock keeps it that way.
- **One table with one line per case** where it is possible. The owner reads these lines.
- **After every refusal**, the database is the same as before, and the answer shows no data.
- **Find data by its value**, whatever is around it. This needs made-up amounts that nothing
  else can be: three digits or more, no HTTP status, each one different.
- **Tell equal rows apart by ID.** Text and amount cannot show which of two was changed.
- All data is made up.

Done when each rule of step 1 has a case that breaks if the rule is broken.

## 3. Try them with real code

Write a trial version of the code in a copy of the repository outside of it. It is not part of
the PR; after the lock it is the base for the code.

Done when all new tests pass there, and in the repository exactly the new ones fail, because
the feature is missing and not because something does not build.

## 4. Make deliberate mistakes

`python3 scripts/try-mistakes.py` makes one mistake at a time in the trial version and says if a
test notices it. Write at least one for each rule, and for each branch of the trial code: a
limit off by one, a missing condition, a wrong field, a refusal that shows data.

- `SURVIVES`: add a case, or say why no user could see the difference.
- `NOT TRIED`: it does not build, never ends, or its text is not there. Correct the mistake; it
  has shown nothing yet.

Also try the other direction: a different but correct version has to pass.

Done when each mistake is noticed or explained. Both numbers go into the PR description.

## 5. Review and lock

1. Open a draft PR with only the tests, and get them **approved** with the `codex-review` skill.
   CI is red, and that is right. This approval is for the tests; it says nothing about merging.
2. Tell the owner which tests to read, and what to ask themselves with each: "would this be
   wrong for me?" If a test changes after the approval, also a small one, the change is approved
   in a further round before the lock.
3. The owner decides that these tests are right, and locks them in `.claude/settings.json`,
   under `deny`: `"Edit(/tests/acceptance/<milestone>/**)"`. Give them the line; agents cannot
   edit that file.

The code starts when all three are there: the approval of the tests, the owner's word that they
are right, and the line. The line alone is not the owner's decision. And the locked tests are the
approved ones. Both show nothing:

- `git diff <approved SHA> -- tests/acceptance/<milestone>`
- `git status --short --ignored --untracked-files=all -- tests/acceptance/<milestone>`: go also
  runs a new test file that git does not know yet.

## 6. After the lock

Finish the code, and run the mistakes of step 4 again on it: the trial version is not what gets
merged.

If a locked test looks wrong, or a review finding goes against it, stop there and ask the owner,
with the options: change the code, change the design, or unlock and change the test.
