#!/bin/sh
# usage: unresolved.sh <worktree>
cd "$1" || exit
if [ -s unfixed-findings.md ]; then
  echo unresolved=true >> "$NBOT_LR_OUTPUTS"
else
  echo unresolved=false >> "$NBOT_LR_OUTPUTS"
fi
