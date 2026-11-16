#!/bin/sh
# usage: red.sh <worktree>
cd "$1" || exit
echo "The conflict resolution with main is still rejected after Opus's 2 tries, so nothing was committed or pushed. Last of resolve.log:" >&2
tail -n 40 resolve.log >&2
exit 1
