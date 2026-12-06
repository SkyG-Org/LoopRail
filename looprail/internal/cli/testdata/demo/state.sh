#!/bin/sh
# The dummy work of the ship-tickets demo: each step waits a little and
# writes the state changes a real step would.
set -eu
cmd=$1; shift
up() { printf '%s\n' "$1" >> "$LOOPRAIL_STATE_UPDATES"; }
fail() { up "failures+={\"file\":\"$1\",\"message\":\"$2\"}"; }
# count keeps how many times lint ran for each ticket, in the folder of
# the ticket run's checks: each pass of checks runs in a fresh run folder
# under it, and each ticket run has its own.
count="$LOOPRAIL_CURRENT_RUN_DIR/../../demo-count"
pass() { cat "$count/$1" 2>/dev/null || echo 0; }

case $cmd in
plan)
  echo "Reading the board: 3 tickets in Planned Next"
  sleep 1
  up 'open_tickets+={"id":"412","title":"Round invoice totals to the cent"}'
  up 'open_tickets+={"id":"415","title":"Charge tax per line, not per invoice"}'
  up 'open_tickets+={"id":"419","title":"Add the currency column to invoices"}'
  up 'blocked=true'
  echo "#419 waits on the schema migration in #402"
  sleep 1
  up 'phase=build'
  ;;
code)
  echo "Coding ticket #$1 in $2 mode"
  case $1 in 412) sleep 2 ;; 415) sleep 3 ;; *) sleep 4 ;; esac
  echo "3 files changed"
  ;;
lint)
  mkdir -p "$count"
  n=$(( $(pass "$1") + 1 )); echo "$n" > "$count/$1"
  echo "golangci-lint run ./pkg/billing/... (pass $n)"
  sleep 1
  case "$1.$n" in
    412.1) fail "pkg/billing/handler.go" "ineffectual assignment to err" ;;
    415.1) fail "cmd/billing/main.go" "imported and not used: fmt" ;;
  esac
  up 'checked=1'
  ;;
test)
  n=$(pass "$1")
  echo "go test ./pkg/billing/... (pass $n, $2 check before it)"
  sleep 2
  case "$1.$n" in
    415.1) fail "pkg/billing/invoice_test.go" "TestRounding: expected 10.05, got 10.04"
           fail "pkg/billing/tax.go" "undefined: roundCents" ;;
    415.2) fail "pkg/billing/invoice_test.go" "TestRounding: expected 10.05, got 10.04"
           fail "pkg/billing/tax.go" "undefined: roundCents"
           fail "pkg/billing/currency.go" "cannot use float64 as int64 value" ;;
    415.3) fail "pkg/billing/currency.go" "cannot use float64 as int64 value" ;;
    419.1) fail "pkg/billing/migrate_test.go" "TestMigrate: column currency does not exist"
           fail "db/schema.sql" "invoices.currency has no default" ;;
    419.2) fail "db/schema.sql" "invoices.currency has no default" ;;
  esac
  up 'checked=2'
  ;;
pass)
  echo "Pass $(( $1 + 1 )) of the checks"
  up "passes=$(( $1 + 1 ))"
  up 'errors=[]'
  ;;
collect)
  echo "The checks handed back: $1: $2"
  up "errors+={\"file\":\"$1\",\"message\":\"$2\"}"
  ;;
fix)
  id=$1; p=$2; mode=$3
  n=$(jq '.errors | length' "$LOOPRAIL_STATE")
  echo "Fixing $n open errors of #$id in $mode mode (pass $p)"
  sleep 2
  case "$id.$p" in
    415.1) keep='.file != "cmd/billing/main.go"' ;;
    415.2) keep='.file == "pkg/billing/currency.go"'; up 'mode=deep'; echo "Two passes and still failing: switching to deep mode" ;;
    419.1) keep='.file == "db/schema.sql"' ;;
    *) keep='false' ;;
  esac
  up "errors=$(jq -c "[.errors[] | select($keep)]" "$LOOPRAIL_STATE")"
  ;;
pr)
  echo "gh pr create for #$1 after $2 passes of the checks"
  sleep 1
  up "pr_url=https://github.com/acme/shop/pull/$(( $1 + 100 ))"
  echo "Waiting for CI"
  sleep 2
  up 'ci_green=true'
  ;;
merge-start)
  echo "The migration in #402 landed: nothing is blocked"
  up 'phase=merge'
  up 'blocked=false'
  ;;
merge)
  echo "gh pr merge $(( $1 + 100 )) --merge"
  sleep 1
  m=$(jq .merged "$LOOPRAIL_STATE")
  up "merged=$((m + 1))"
  up "open_tickets=$(jq -c "[.open_tickets[] | select(.id != \"$1\")]" "$LOOPRAIL_STATE")"
  ;;
report)
  sleep 1
  up "summary=Merged $1 pull requests; #415 took 3 passes of the checks and a switch to deep mode."
  up 'phase=done'
  ;;
esac
