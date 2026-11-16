#!/bin/sh
# usage: merge.sh <pr url>
gh pr merge "$1" --merge
