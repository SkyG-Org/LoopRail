#!/bin/sh
# usage: regen.sh <worktree>
set -e
cd "$1"
nix develop --command looprail-dev gen all
