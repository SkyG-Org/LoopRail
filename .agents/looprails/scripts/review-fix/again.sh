#!/bin/sh
# usage: again.sh <branch> <worktree>
# Lists the inputs of the second review when the first review left must_fix findings.
branch=$1 worktree=$2
cd "$worktree" || exit
if [ -s review-findings.md ]; then
  printf '{"again":[{"branch":"%s","worktree":"%s"}]}' "$branch" "$worktree" > "$NBOT_LR_OUTPUTS"
else
  printf '{"again":[]}' > "$NBOT_LR_OUTPUTS"
fi
