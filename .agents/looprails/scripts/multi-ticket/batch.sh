#!/bin/sh
# usage: batch.sh <worktrees> <where>
printf 'worktrees=%s\nwhere=%s\n' "$1" "$2" >> "$NBOT_LR_OUTPUTS"
