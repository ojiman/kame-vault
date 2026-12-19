#!/usr/bin/env bash
# Every check that must pass before a pull request is merged.
#
#   scripts/check.sh               all checks (CI, and before opening a PR)
#   scripts/check.sh --data-only   only the "no real data" checks on the files
#                                  in the index: fast, runs no project code
#                                  (Stop hook)
#   scripts/check.sh --pushed R    the "no real data" checks on every file in
#                                  every commit being pushed to remote R,
#                                  merge commits included. Reads git's
#                                  pre-push input on stdin (pre-push hook)
#
# Lists every failure, then exits non-zero if there was any. If the list of
# files cannot be made, that is a failure too: no list, no pass.
# Works with bash 3.2 (macOS /bin/bash).
set -uo pipefail

cd "$(dirname "$0")/.."

mode=all
remote=""
case "${1:-}" in
  --data-only) mode=data ;;
  --pushed) mode=pushed; remote=${2:-origin} ;;
  "") ;;
  *) echo "usage: check.sh [--data-only | --pushed <remote>]" >&2; exit 2 ;;
esac

failures=()
fail() { failures+=("$1"); }

tmp=$(mktemp -d "${TMPDIR:-/tmp}/kv-check.XXXXXX") || { echo "check.sh: cannot make a temp dir" >&2; exit 1; }
trap 'rm -rf "$tmp"' EXIT

# --- 1. No real data ----------------------------------------------------------
# check_file <path> <size in bytes, or empty if unknown>
check_file() {
  local f=$1 size=$2 base lower
  base=${f##*/}
  lower=$(printf '%s' "$f" | tr '[:upper:]' '[:lower:]')

  # Never allowed anywhere, not even in testdata/:
  # databases, backups, archives, local config, secrets.
  case "$lower" in
    *.sqlite|*.sqlite3|*.db|*.db-*|*.sqlite-*|*.sqlite3-*|*.zip|*.age|*.bak)
      fail "database or backup file: $f"; return ;;
  esac
  case "$base" in
    .env|.env.*|config.local.*|kv.json)
      fail "local config or secrets file: $f"; return ;;
  esac

  # Statement-like files only inside a testdata/ folder.
  case "$lower" in
    *.csv|*.tsv|*.txt|*.xls|*.xlsx|*.ofx|*.qfx)
      case "/$f" in
        */testdata/*) ;;
        *) fail "data file outside testdata/: $f"; return ;;
      esac ;;
  esac

  # Dummy test files are small. A large file in testdata/ is probably real.
  case "/$f" in
    */testdata/*)
      if [ -n "$size" ] && [ "$size" -gt 102400 ]; then
        fail "testdata file over 100 KB (real export?): $f"
      fi ;;
  esac
}

if [ "$mode" = pushed ]; then
  # Input lines: <local ref> <local sha> <remote ref> <remote sha>
  zero=0000000000000000000000000000000000000000
  : > "$tmp/commits"
  while read -r local_ref local_sha remote_ref remote_sha; do
    [ -n "${local_sha:-}" ] || continue
    [ "$local_sha" = "$zero" ] && continue          # deleting a remote ref
    if [ "$remote_sha" = "$zero" ] || ! git cat-file -e "$remote_sha^{commit}" 2>/dev/null; then
      # New branch (or unknown remote state): everything not yet on the remote.
      git rev-list "$local_sha" --not --remotes="$remote" >> "$tmp/commits" \
        || fail "cannot list the commits to push for $local_ref"
    else
      git rev-list "$remote_sha..$local_sha" >> "$tmp/commits" \
        || fail "cannot list the commits to push for $local_ref"
    fi
  done
  # Check the whole tree of every commit being pushed, not only its diff:
  # a diff misses files that first appear in a merge commit.
  sort -u "$tmp/commits" -o "$tmp/commits"
  while read -r commit; do
    [ -n "$commit" ] || continue
    # Records: "<mode> <type> <sha> <size>" TAB "<path>" NUL
    if ! git ls-tree -r -z -l "$commit" > "$tmp/tree"; then
      fail "cannot list the files of commit $commit"
      continue
    fi
    while IFS= read -r -d '' rec; do
      meta=${rec%%$'\t'*}
      path=${rec#*$'\t'}
      size=$(printf '%s' "$meta" | awk '{print $4}')
      [ "$size" = "-" ] && size=""                  # submodule entry
      check_file "$path" "$size"
    done < "$tmp/tree"
  done < "$tmp/commits"
else
  # Files in the index, read NUL-separated so non-ASCII names are exact.
  if git ls-files -z > "$tmp/files"; then
    while IFS= read -r -d '' f; do
      size=""
      [ -f "$f" ] && size=$(wc -c < "$f" | tr -d ' ')
      check_file "$f" "$size"
    done < "$tmp/files"
  else
    fail "cannot list the files in the repository (git ls-files failed)"
  fi
fi

# --- 2. Go checks (once there is Go code) -------------------------------------
# These run project code, so only the full mode runs them.
if [ "$mode" = all ] && [ -f go.mod ]; then
  unformatted=$(git ls-files -z '*.go' | xargs -0 gofmt -l 2>&1)
  [ -z "$unformatted" ] || fail "gofmt needed: $(echo "$unformatted" | tr '\n' ' ')"
  go vet ./... || fail "go vet"
  go test ./... || fail "go test"
fi

# --- Result -------------------------------------------------------------------
if [ ${#failures[@]} -gt 0 ]; then
  # The same file can fail in several pushed commits: report it once.
  printf '%s\n' "${failures[@]}" | sort -u > "$tmp/failures"
  echo "check.sh: $(wc -l < "$tmp/failures" | tr -d ' ') failure(s):" >&2
  sed 's/^/  - /' "$tmp/failures" >&2
  exit 1
fi
case "$mode" in
  all) echo "check.sh: all checks passed" ;;
  data) echo "check.sh: all checks passed (data only)" ;;
  pushed) echo "check.sh: all checks passed (pushed commits)" ;;
esac
