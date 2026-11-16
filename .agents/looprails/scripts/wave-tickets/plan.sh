#!/bin/sh
# usage: plan.sh <waves> <worktrees> <where>
# Writes the first wave that still has an open ticket, and its open tickets
# as single-ticket inputs. One gh call reads every open ticket.
A=$1 WT=$2 WH=$3
N=$(printf '%s' "$A" | awk -F';' '{print NF}')
[ "$N" -le 50 ] || { echo "at most 50 waves, got $N" >&2; exit 1; }
LINES=$(gh issue list --state open --limit 1000 --json number,title,labels --jq '.[] | "\(.number) \(if any(.labels[]; .name=="bug") then "bug" elif any(.labels[]; .name=="chore") then "chore" else "feature" end) \(.title | ascii_downcase | gsub("[^a-z0-9]+";"-") | .[0:40] | gsub("^-+|-+$";""))"') || exit 1
i=1 OUT='' WAVE=0
while [ "$i" -le "$N" ]; do
  for n in $(printf '%s' "$A" | awk -F';' -v i="$i" '{print $i}' | tr -d '#' | tr ',' ' '); do
    line=$(printf '%s\n' "$LINES" | awk -v n="$n" '$1 == n')
    [ -n "$line" ] || continue
    set -- $line
    J="{\"issue\":$n,\"type\":\"$2\",\"slug\":\"$3\",\"worktrees\":\"$WT\",\"where\":\"$WH\"}"
    OUT="$OUT${OUT:+,}$J"
  done
  if [ -n "$OUT" ]; then
    WAVE=$i
    break
  fi
  i=$((i + 1))
done
printf '{"wave":%s,"items":[%s]}' "$WAVE" "$OUT" >"$NBOT_LR_OUTPUTS"
