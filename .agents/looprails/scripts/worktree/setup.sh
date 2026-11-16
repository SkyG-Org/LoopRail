#!/bin/sh
# usage: setup.sh <branch> <worktree>
set -e
branch=$1 worktree=$2
git fetch origin
# Reuses the worktree of an earlier run on the same change.
[ -d "$worktree" ] || git worktree add --no-track -b "$branch" "$worktree" origin/main
