#!/bin/sh
# usage: check.sh <waves> <wave>
# Writes more=true when every ticket up to this wave is closed and a later
# wave still has an open ticket. One gh call reads the open tickets.
A=$1 W=$2 MORE=false
if [ "$W" -gt 0 ]; then
  OPEN_NOW=$(gh issue list --state open --limit 1000 --json number --jq '.[].number') || exit 1
  N=$(printf '%s' "$A" | awk -F';' '{print NF}')
  i=1 OPEN=0
  while [ "$i" -le "$N" ]; do
    for n in $(printf '%s' "$A" | awk -F';' -v i="$i" '{print $i}' | tr -d '#' | tr ',' ' '); do
      if printf '%s\n' "$OPEN_NOW" | grep -qx "$n"; then
        if [ "$i" -le "$W" ]; then OPEN=1; else MORE=true; fi
      fi
    done
    i=$((i+1))
  done
  [ "$OPEN" = 0 ] || MORE=false
fi
echo "more=$MORE" >> "$NBOT_LR_OUTPUTS"
