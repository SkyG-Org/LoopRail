#!/bin/sh
# usage: report.sh
D=$NBOT_LR_RUN_DIR
R="$D/report.md"
B=$(cat "$D"/built-*.md 2>/dev/null); [ -n "$B" ] || B=none
U=$(cat "$D"/unaddressed-*.md 2>/dev/null); [ -n "$U" ] || U=none
{
  echo "# multi-ticket report"; echo
  echo "## Failed batches"; cat "$D/failed.txt"; echo
  echo "## Merged batches"; cat "$D/merged.txt"; echo
  echo "## Rejected as no longer needed"; cat "$D/rejected.txt"; echo
  echo "## Skipped"; cat "$D/skipped.txt"; echo
  echo "## What was built"; echo; echo "$B"; echo
  echo "## Issues not addressed, ranked by blast radius and risk in each batch"; echo; echo "$U"
} > "$R"
cat "$R"
FILE="$R" BUILT="$B" UNADDRESSED="$U" gh api 'repos/{owner}/{repo}' --jq '{file: env.FILE, built: env.BUILT, unaddressed: env.UNADDRESSED}' > "$NBOT_LR_OUTPUTS"
