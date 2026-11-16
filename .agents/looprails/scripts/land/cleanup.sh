#!/bin/sh
# usage: cleanup.sh <pr url> <worktree> <branch>
set -e
gh pr view "$1" --json state --jq .state | grep -qx MERGED
# A fetch, not a pull: the main checkout may hold uncommitted changes.
git fetch origin main
git worktree remove "$2"
git branch -d "$3"
