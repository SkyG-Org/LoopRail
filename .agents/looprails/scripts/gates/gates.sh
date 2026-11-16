#!/bin/sh
# usage: gates.sh <worktree> [report]
# Runs the local gates: lint, generated files and the tests. Their output
# stays in gates.log while they are red. Without report it exits 1 when they
# are red; with report it never fails, and writes green.
cd "$1" || exit
if nix develop --command sh -c 'looprail-dev lint all && looprail-dev gen --check && looprail-dev test affected' >gates.log 2>&1; then
  cat gates.log
  rm -f gates.log
  [ "$2" != report ] || echo green=true >>"$NBOT_LR_OUTPUTS"
else
  cat gates.log
  [ "$2" = report ] || exit 1
  echo green=false >>"$NBOT_LR_OUTPUTS"
fi
