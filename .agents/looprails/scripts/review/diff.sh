#!/bin/sh
# usage: diff.sh <worktree>
set -e
cd "$1"
exclude=$(git rev-parse --git-path info/exclude)
for f in review.diff review-findings.md optional-findings.md; do
  grep -qx "$f" "$exclude" 2>/dev/null || echo "$f" >> "$exclude"
done
rm -f review-findings.md
git add -N .
git fetch origin main
git diff "$(git merge-base origin/main HEAD)" > review.diff
