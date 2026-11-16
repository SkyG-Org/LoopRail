#!/bin/sh
# usage: report.sh <pr url>
pr=$1
B=$(cat "$NBOT_LR_RUN_DIR/built.md" 2>/dev/null); [ -n "$B" ] || B='The review looprail left no summary.'
U=$(cat "$NBOT_LR_RUN_DIR/unaddressed.md" 2>/dev/null); [ -n "$U" ] || U=none
F=$(cat "$NBOT_LR_RUN_DIR/followup.txt" 2>/dev/null); [ -n "$F" ] || F=none
printf '# Merged\n\n%s\n\n# What was built\n\n%s\n\n# Issues not addressed\n\n%s\n\nFollow-up issue: %s\n' "$pr" "$B" "$U" "$F"
BUILT="$B" UNADDRESSED="$U" FOLLOWUP="$F" gh pr view "$pr" --json url --jq '{pr: .url, built: env.BUILT, unaddressed: env.UNADDRESSED, followup: env.FOLLOWUP}' > "$NBOT_LR_OUTPUTS"
