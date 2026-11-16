#!/bin/sh
# usage: commit.sh <worktree>
set -e
cd "$1"
git add -A
git diff --cached --quiet || nix develop --command git commit -m 'Implement the task' -m "$(cat summary.txt)"
