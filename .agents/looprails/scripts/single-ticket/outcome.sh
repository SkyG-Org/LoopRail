#!/bin/sh
# usage: outcome.sh <worktree>
cd "$1" || exit
rm -f "$NBOT_LR_RUN_DIR/built.md" "$NBOT_LR_RUN_DIR/unaddressed.md" "$NBOT_LR_RUN_DIR/followup.txt"
[ ! -s built.md ] || cp built.md "$NBOT_LR_RUN_DIR/built.md"
if [ -s unaddressed.md ]; then
  cp unaddressed.md "$NBOT_LR_RUN_DIR/unaddressed.md"
  echo open=true >> "$NBOT_LR_OUTPUTS"
else
  echo open=false >> "$NBOT_LR_OUTPUTS"
fi
