#!/usr/bin/env bash
# Stop hook: run the "no real data" checks before Claude Code finishes a turn.
# Exit 0 = Claude may stop. Exit 2 = checks failed; stderr goes back to Claude.
#
# Hooks run outside the Bash sandbox, so this hook runs no project code:
# only `check.sh --data-only`. Tests run in the sandbox (by the agent) and in CI.
set -uo pipefail

input=$(cat)

# Already continuing because of this hook: do not loop.
if printf '%s' "$input" | grep -Eq '"stop_hook_active"[[:space:]]*:[[:space:]]*true'; then
  exit 0
fi

cd "${CLAUDE_PROJECT_DIR:-$(dirname "$0")/../..}" || exit 0

# Skip only when it is certain that there is nothing to check:
# a clean tree AND a known upstream with no unpushed commits.
if [ -z "$(git status --porcelain)" ] && \
   unpushed=$(git log --oneline '@{upstream}..HEAD' 2>/dev/null) && \
   [ -z "$unpushed" ]; then
  exit 0
fi

if ! out=$(bash scripts/check.sh --data-only 2>&1); then
  printf '%s\n' "$out" >&2
  echo "Checks failed: fix them before finishing (scripts/check.sh --data-only)." >&2
  exit 2
fi
exit 0
