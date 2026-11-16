#!/bin/sh
# usage: check.sh <worktree>
cd "$1" || exit
if [ -s review-findings.md ]; then
  echo must_fix=true >> "$NBOT_LR_OUTPUTS"
else
  echo must_fix=false >> "$NBOT_LR_OUTPUTS"
fi
