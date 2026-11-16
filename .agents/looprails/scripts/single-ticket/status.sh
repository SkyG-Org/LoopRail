#!/bin/sh
# usage: status.sh <issue> <comment>
gh issue comment "$1" --body "$2"
