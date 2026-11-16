#!/bin/sh
# usage: prs.sh <issue>
N=$1
P=$(gh pr list --state open --limit 200 --json number,headRefName,title,body,closingIssuesReferences --jq "[.[] | select(((.closingIssuesReferences // []) | map(.number) | index($N)) or (.headRefName | test(\"/$N/\")) or ((.title + \" \" + (.body // \"\")) | test(\"#$N([^0-9]|\$)\")))] | .[0].number // \"\"")
if [ -n "$P" ]; then
  echo "#$N has the open pull request #$P" >> "$NBOT_LR_RUN_DIR/skipped.txt"
  echo skip=true >> "$NBOT_LR_OUTPUTS"
else
  echo skip=false >> "$NBOT_LR_OUTPUTS"
fi
