#!/usr/bin/env bash
# Waits until Codex in another Rex pane has finished, then prints only its last answer.
#   bash <full path of the repository>/.claude/hooks/wait-for-codex.sh <pane>
#
# It runs outside the Bash sandbox, because Rex cannot be reached from inside. So it lives
# where agents cannot change it, it only reads the pane, and it takes nothing but the pane's ID.
# The owner allows it with its full path: with a short one, an agent could run a file of its own
# that has the same name in another folder.
#
# Exit 0 = finished. Exit 3 = neither working nor finished, such as a permission prompt; the end
# of the pane is printed. Exit 4 = still working after 10 minutes. Exit 1 = the pane cannot be read.
set -uo pipefail

pane=${1:-}
if [ $# -ne 1 ] || ! [[ $pane =~ ^[0-9a-f]+$ ]]; then
  echo "usage: wait-for-codex.sh <pane>" >&2
  exit 2
fi

every=${WAIT_EVERY:-4}
finished=0
other=0
for _ in $(seq 150); do
  if ! screen=$(rex capture -b "$pane" --trim --unwrap); then
    exit 1
  fi
  # Requests and the input line start with "› ". What Codex did is between the last two, after
  # the first empty line.
  answer=$(awk '
    /^› / { start = last; last = NR }
    { line[NR] = $0 }
    END {
      for (i = start; i < last && line[i] != ""; i++);
      for (; i < last; i++) if (line[i] != "") print line[i]
    }' <<<"$screen")

  # While it works there is a line "• Working (32s • esc to interrupt)", or the last line of the
  # screen says so. "▸ Worked for 1m 7s" comes with the answer. A permission prompt takes the
  # place of the input line, so without the usual last line, "answer" is the one before.
  if grep -Eq '^• .*\([0-9hms ]+ • esc to interrupt\)' <<<"$answer" ||
    tail -n 1 <<<"$screen" | grep -q '· esc to interrupt'; then
    finished=0 other=0
  elif tail -n 1 <<<"$screen" | grep -q '? for shortcuts' && grep -q '^▸ Worked for ' <<<"$answer"; then
    finished=$((finished + 1)) other=0
  else
    finished=0 other=$((other + 1))
  fi

  # More than once in a row, because the screen can be half drawn.
  if [ $finished -ge 2 ]; then
    printf '%s\n' "$answer"
    exit 0
  fi
  if [ $other -ge 4 ]; then
    tail -n 25 <<<"$screen"
    exit 3
  fi
  sleep "$every"
done
echo "Codex is still working." >&2
exit 4
