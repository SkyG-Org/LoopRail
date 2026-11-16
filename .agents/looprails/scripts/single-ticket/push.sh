#!/bin/sh
# usage: push.sh <worktree> <branch>
set -e
cd "$1"
git add -A
git diff --cached --quiet || nix develop --command git commit -m 'Address the review and sync the docs'
git push origin "$2:refs/heads/$2"
