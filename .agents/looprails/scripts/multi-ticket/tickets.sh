#!/bin/sh
# usage: tickets.sh <issues, comma-separated>
git fetch origin || exit
D=$NBOT_LR_RUN_DIR
for f in skipped rejected kept merged failed; do : > "$D/$f.txt"; done
OUT=''
for n in $(echo "$1" | tr -d '#' | tr ',' ' '); do
  err=$(mktemp)
  J=$(gh api "repos/{owner}/{repo}/issues/$n" --jq 'select(.state=="open" and (.pull_request | not)) | {number,title}' 2>"$err") || {
    grep -q 'HTTP 404' "$err" || { cat "$err" >&2; rm -f "$err"; exit 1; }
    J=''
  }
  rm -f "$err"
  if [ -n "$J" ]; then
    OUT="$OUT${OUT:+,}$J"
  else
    echo "#$n is closed, missing or a pull request" >> "$D/skipped.txt"
  fi
done
printf '{"tickets":[%s]}' "$OUT" > "$NBOT_LR_OUTPUTS"
