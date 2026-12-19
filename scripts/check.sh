#!/usr/bin/env bash
# Every check that must pass before a pull request is merged.
#
#   scripts/check.sh             all checks (CI, and before opening a PR)
#   scripts/check.sh --data-only only the "no real data" checks: fast, and runs
#                                no project code (Stop hook, pre-push hook)
#
# Lists every failure, then exits non-zero if there was any.
set -uo pipefail

cd "$(dirname "$0")/.."

data_only=false
[ "${1:-}" = "--data-only" ] && data_only=true

failures=()
fail() { failures+=("$1"); }

# --- 1. No real data in the repository --------------------------------------
# Paths are read NUL-separated, so names with Japanese or other non-ASCII
# characters are seen exactly as they are (git would quote them otherwise).
while IFS= read -r -d '' f; do
  base=${f##*/}
  lower=$(printf '%s' "$f" | tr '[:upper:]' '[:lower:]')

  # Never allowed anywhere, not even in testdata/:
  # databases, backups, archives, local config, secrets.
  case "$lower" in
    *.sqlite|*.sqlite3|*.db|*.db-*|*.sqlite-*|*.sqlite3-*|*.zip|*.age|*.bak)
      fail "database or backup file: $f"; continue ;;
  esac
  case "$base" in
    .env|.env.*|config.local.*|kv.json)
      fail "local config or secrets file: $f"; continue ;;
  esac

  # Statement-like files only inside a testdata/ folder.
  case "$lower" in
    *.csv|*.tsv|*.txt|*.xls|*.xlsx|*.ofx|*.qfx)
      case "/$f" in
        */testdata/*) ;;
        *) fail "data file outside testdata/: $f"; continue ;;
      esac ;;
  esac

  # Dummy test files are small. A large file in testdata/ is probably real.
  case "/$f" in
    */testdata/*)
      if [ -f "$f" ]; then
        size=$(wc -c < "$f" | tr -d ' ')
        [ "$size" -le 102400 ] || fail "testdata file over 100 KB (real export?): $f"
      fi ;;
  esac
done < <(git ls-files -z)

# --- 2. Go checks (once there is Go code) -----------------------------------
# These run project code, so they are skipped with --data-only.
if [ "$data_only" = false ] && [ -f go.mod ]; then
  unformatted=$(git ls-files -z '*.go' | xargs -0 gofmt -l 2>&1)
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
echo "check.sh: all checks passed$($data_only && echo ' (data only)')"
