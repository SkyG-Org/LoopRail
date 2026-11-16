#!/bin/sh
# usage: fresh.sh <worktree>
set -e
cd "$1"
git fetch origin main
git merge-base --is-ancestor origin/main HEAD
