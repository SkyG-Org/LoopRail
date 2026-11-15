#!/bin/sh
# usage: commit-docs.sh
set -e
git add -A
git diff --cached --quiet || nix develop --command git commit -m 'Sync the docs for the looprail release'
git push origin main:refs/heads/main
