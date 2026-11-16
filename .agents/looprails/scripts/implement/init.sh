#!/bin/sh
# usage: init.sh <worktree> <task>
set -e
cd "$1"
printf '%s\n' "$2" > task.md
exclude=$(git rev-parse --git-path info/exclude)
for f in task.md review.diff gates.log review-findings.md optional-findings.md unfixed-findings.md built.md unaddressed.md summary.txt; do
  grep -qx "$f" "$exclude" 2>/dev/null || echo "$f" >> "$exclude"
done
rm -f gates.log review-findings.md optional-findings.md unfixed-findings.md built.md unaddressed.md summary.txt
