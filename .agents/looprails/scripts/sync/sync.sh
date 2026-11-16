#!/bin/sh
# usage: sync.sh <worktree>
# Merges origin/main, and writes whether it left conflicts and in which files.
set -e
cd "$1"
rm -f resolve.log
git fetch origin main
if git merge --no-edit origin/main; then
  printf '{"conflicted":false,"files":[]}' > "$NBOT_LR_OUTPUTS"
  exit 0
fi
files=$(git diff --name-only --diff-filter=U)
[ -n "$files" ] || exit 1
list=$(printf '%s\n' "$files" | sed 's/\\/\\\\/g; s/"/\\"/g; s/.*/"&"/' | paste -sd, -)
printf '{"conflicted":true,"files":[%s]}' "$list" > "$NBOT_LR_OUTPUTS"
