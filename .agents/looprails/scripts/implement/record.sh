#!/bin/sh
# usage: record.sh <worktree> <summary>
set -e
cd "$1"
printf '%s\n' "$2" > summary.txt
