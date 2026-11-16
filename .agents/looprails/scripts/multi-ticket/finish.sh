#!/bin/sh
# usage: finish.sh <issue> <slug> <type> <children> <worktrees>
I=$1 S=$2 C=$4
B=$3/$1/$2
W=$5/$1-$2
D=$NBOT_LR_RUN_DIR
R=$(grep -l "\"issue\": $I," "$D"/steps/single/*/items/*/run/state.json 2>/dev/null | tail -1)
REC=${R%/state.json}
rm -f "$D/built-$I.md" "$D/unaddressed-$I.md"
if [ -n "$REC" ] && [ -s "$REC/built.md" ]; then
  { echo "### Batch #$I ($S)"; echo; cat "$REC/built.md"; echo; } > "$D/built-$I.md"
fi
if [ -n "$REC" ] && [ -s "$REC/unaddressed.md" ]; then
  {
    echo "### Batch #$I ($S)"; echo
    if [ -s "$REC/followup.txt" ]; then echo "Follow-up issue: $(cat "$REC/followup.txt")"; echo; fi
    cat "$REC/unaddressed.md"; echo
  } > "$D/unaddressed-$I.md"
fi
merged() { gh pr list --head "$B" --state merged --json number --jq length; }
if ! { M=$(merged) || { sleep 5; M=$(merged); }; } || [ -z "$M" ]; then
  echo "batch #$I ($S): merge state unknown (gh failed), nothing closed or removed; record ${REC:-none}" >> "$D/failed.txt"
elif [ "$M" != 0 ]; then
  [ ! -e "$W" ] || git worktree remove --force "$W"
  git worktree prune
  git branch -D "$B" 2>/dev/null || true
  git push origin --delete "$B" 2>/dev/null || true
  for c in $C; do gh issue close "$c" --reason completed --comment "Done in batch #$I."; done
  gh issue close "$I" --reason completed --comment "Merged."
  echo "batch #$I merged, closing $C" >> "$D/merged.txt"
else
  F=''
  [ -z "$REC" ] || F=$(grep -o '"step":"[^"]*","status":"failed"' "$REC/events.jsonl" 2>/dev/null | head -1 | cut -d'"' -f4)
  echo "batch #$I ($S) did not merge: failed at ${F:-no step, cancelled or never started}; record ${REC:-none}" >> "$D/failed.txt"
fi
