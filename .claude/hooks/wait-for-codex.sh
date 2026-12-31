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

# Only programs of the system and Rex itself, so that no other folder can slip one in.
PATH=/usr/bin:/bin
rex="$HOME/Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"

pane=${1:-}
if [ $# -ne 1 ] || ! [[ $pane =~ ^[0-9a-f]+$ ]]; then
  echo "usage: wait-for-codex.sh <pane>" >&2
  exit 2
fi

every=${WAIT_EVERY:-4}
finished=0
other=0
for _ in $(seq 150); do
  if ! screen=$("$rex" capture -b "$pane" --trim --unwrap); then
    exit 1
  fi
  # Requests and the input line start with "› ". What Codex did is between the last two.
  turn=$(awk '
    /^› / { start = last; last = NR }
    { line[NR] = $0 }
    END { for (i = start + 1; i < last; i++) print line[i] }' <<<"$screen")
  # The answer comes after the line "▸ Worked for 1m 7s".
  answer=$(awk '/^▸ Worked for / { text = ""; found = 1 } found { text = text $0 "\n" } END { printf "%s", text }' <<<"$turn")
  input=$(grep '^› ' <<<"$screen" | tail -n 1)
  footer=$(tail -n 1 <<<"$screen")

  # While it works there is a line "• Working (32s • esc to interrupt)", or the last line of the
  # screen says so. It has finished only if the input line is empty too: a request that still
  # stands there was not sent, and a permission prompt takes its place. In both cases "answer"
  # is the one before.
  if grep -Eq '^• .*\([0-9hms ]+ • esc to interrupt\)' <<<"$turn" || [[ $footer == *"· esc to interrupt"* ]]; then
    finished=0 other=0
  elif [[ $input == "› Ask Codex to do anything"* && $footer == *"? for shortcuts"* && -n $answer ]]; then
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
