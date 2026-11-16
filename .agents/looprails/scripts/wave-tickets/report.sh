#!/bin/sh
# usage: report.sh <waves>
# One gh call reads every ticket's state.
A=$1
R="$NBOT_LR_RUN_DIR/report.md"
OPENN=0
ALL=$(gh issue list --state all --limit 1000 --json number,state,title --jq '.[] | "\(.number) \(.state): \(.title)"') || exit 1
N=$(printf '%s' "$A" | awk -F';' '{print NF}')
{
  i=1
  while [ "$i" -le "$N" ]; do
    echo "## Wave $i"
    for n in $(printf '%s' "$A" | awk -F';' -v i="$i" '{print $i}' | tr -d '#' | tr ',' ' '); do
      L=$(printf '%s\n' "$ALL" | awk -v n="$n" '$1 == n { sub(/^[0-9]+ /, ""); print "- #" n " " $0 }')
      [ -n "$L" ] || L="- #$n missing"
      echo "$L"
      case "$L" in *" OPEN: "*) OPENN=$((OPENN+1)) ;; esac
    done
    echo
    i=$((i+1))
  done
} > "$R.body"
{
  echo "# wave-tickets report"; echo
  if [ "$OPENN" -gt 0 ]; then
    echo "INCOMPLETE: $OPENN ticket(s) are still open, and the waves after the first open one did not run."
  else
    echo "COMPLETE: every ticket is closed."
  fi
  echo
  cat "$R.body"
} > "$R"
cat "$R"
printf '{"file":"%s","open":%s}\n' "$R" "$OPENN" > "$NBOT_LR_OUTPUTS"
