#!/usr/bin/env bash
# Every check that must pass before a pull request is merged.
# Runs the same way locally, in the Claude Code Stop hook, and in CI.
# Lists every failure, then exits non-zero if there was any.
set -uo pipefail

cd "$(dirname "$0")/.."

failures=()
fail() { failures+=("$1"); }

# --- 1. No real data in the repository --------------------------------------
# Real CSV exports, databases, and backups must never be committed.
# Test data lives in testdata/ folders and is made-up.
while IFS= read -r f; do
  case "$f" in
    */testdata/*|testdata/*) ;;
    *.csv|*.CSV|*.tsv|*.sqlite|*.sqlite3|*.db|*.db-*|*.sqlite-*|*.sqlite3-*|*.zip|*.age)
      fail "data file outside testdata/: $f" ;;
  esac
done < <(git ls-files)

# Dummy test files are small. A large file in testdata/ is probably a real export.
while IFS= read -r f; do
  [ -f "$f" ] || continue
  size=$(wc -c < "$f" | tr -d ' ')
  if [ "$size" -gt 102400 ]; then
    fail "testdata file over 100 KB (real export?): $f"
  fi
done < <(git ls-files | grep -E '(^|/)testdata/' || true)

# --- 2. Go checks (once there is Go code) -----------------------------------
if [ -f go.mod ]; then
  unformatted=$(gofmt -l $(git ls-files '*.go') 2>&1)
  [ -z "$unformatted" ] || fail "gofmt needed: $(echo "$unformatted" | tr '\n' ' ')"
  go vet ./... || fail "go vet"
  go test ./... || fail "go test"
fi

# --- Result -----------------------------------------------------------------
if [ ${#failures[@]} -gt 0 ]; then
  echo "check.sh: ${#failures[@]} failure(s):" >&2
  for f in "${failures[@]}"; do echo "  - $f" >&2; done
  exit 1
fi
echo "check.sh: all checks passed"
