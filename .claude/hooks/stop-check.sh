#!/usr/bin/env bash
# Stop hook: run scripts/check.sh before Claude Code finishes a turn.
# Exit 0 = Claude may stop. Exit 2 = checks failed; stderr goes back to Claude.
set -uo pipefail

input=$(cat)

# Already continuing because of this hook: do not loop.
if printf '%s' "$input" | grep -Eq '"stop_hook_active"[[:space:]]*:[[:space:]]*true'; then
  exit 0
fi

cd "${CLAUDE_PROJECT_DIR:-$(dirname "$0")/../..}" || exit 0

# Nothing changed and nothing unpushed: no work to check.
if [ -z "$(git status --porcelain)" ] && \
   [ -z "$(git log --oneline '@{upstream}..HEAD' 2>/dev/null)" ]; then
  exit 0
fi

if ! out=$(bash scripts/check.sh 2>&1); then
  printf '%s\n' "$out" >&2
  echo "Checks failed: fix them before finishing (scripts/check.sh)." >&2
  exit 2
fi
exit 0
