#!/bin/sh
# usage: ready.sh <worktree> <pr url>
cd "$1" || exit
gh pr view "$2" --json isDraft --jq .isDraft | grep -qx false || gh pr ready "$2"
