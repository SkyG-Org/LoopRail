#!/bin/sh
# usage: result.sh <worktree> <built> <must_fix> <optional_fix> <unaddressed>
set -e
cd "$1"
built=$2 must=$3 optional=$4 unaddressed=$5
printf '%s\n' "$built" > built.md
if [ "$must" != 0 ] || [ "$optional" != 0 ]; then
  printf '%s\n' "$unaddressed" > unaddressed.md
  echo open=true >> "$NBOT_LR_OUTPUTS"
else
  rm -f unaddressed.md
  echo open=false >> "$NBOT_LR_OUTPUTS"
fi
echo '# What was built'; echo; cat built.md; echo
echo '# Issues not addressed'; echo
if [ -s unaddressed.md ]; then cat unaddressed.md; else echo none; fi
