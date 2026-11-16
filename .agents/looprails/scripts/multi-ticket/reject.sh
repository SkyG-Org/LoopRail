#!/bin/sh
# usage: reject.sh <issue> <reason>
set -e
gh issue close "$1" --reason 'not planned' --comment "$2"
echo "#$1: $2" >> "$NBOT_LR_RUN_DIR/rejected.txt"
