#!/bin/sh
# usage: pr.sh <branch>
gh pr view "$1" --json url --jq '"url=" + .url' >> "$NBOT_LR_OUTPUTS"
