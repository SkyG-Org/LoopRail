#!/bin/sh
# usage: red.sh <worktree> <message>
cd "$1" || exit
echo "$2 Last of gates.log:" >&2
tail -n 40 gates.log >&2
exit 1
