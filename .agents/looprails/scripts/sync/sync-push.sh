#!/bin/sh
# usage: sync-push.sh <worktree> <branch>
set -e
cd "$1"
if [ -f "$(git rev-parse --git-path MERGE_HEAD)" ]; then
  git add -A
  nix develop --command git commit --no-edit
fi
git push origin "$2:refs/heads/$2"
