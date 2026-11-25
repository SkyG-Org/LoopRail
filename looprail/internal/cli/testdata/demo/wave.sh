#!/bin/sh
# wave.sh STAGE ARGS...: one stage of the wave demo's dummy single-ticket-wave.
# Each stage waits one to three seconds (a task's code two to five), prints what
# it did, and sets its outputs. It touches no git and runs no agent. The planner
# writes 3 waves of 3, 4 and 2 tasks into the wave-implement run's folder, which
# next and more walk. Wave 2's first merge conflicts, the ci of tasks 1.2 and
# 2.3 and the first review fail once on purpose, and count their tries in the
# run folder. WAVE_DEMO_FAST=1 skips the waits, for the tests.
stage=$1
shift
wait_ms() {
  ms=$1
  [ -n "$WAVE_DEMO_FAST" ] || sleep "$(awk -v ms="$ms" 'BEGIN { printf "%.3f", ms / 1000 }')"
}
rand() { echo $(( $(od -An -N2 -tu2 /dev/urandom) % $1 )); }
out() { printf '%s' "$1" > "$LOOPRAIL_OUTPUTS"; }
# tries NAME counts one more try of NAME in the run folder, and sets $tries.
tries() {
  counter="$LOOPRAIL_CURRENT_RUN_DIR/$1.tries"
  tries=$(( $(cat "$counter" 2>/dev/null || echo 0) + 1 ))
  echo "$tries" > "$counter"
}
# seen NAME is how many tries of NAME the run folder holds.
seen() { cat "$LOOPRAIL_CURRENT_RUN_DIR/$1.tries" 2>/dev/null || echo 0; }
# quoted TEXT is TEXT as the inside of a JSON string.
quoted() { printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'; }
plan="$LOOPRAIL_CURRENT_RUN_DIR/wave-plan"

if [ "$stage" = code ]; then
  # Later tasks of a wave take longer, so a wave's tasks finish apart.
  n=${1#*.}
  wait_ms $(( 2000 + (n - 1) * 700 + $(rand 900) ))
else
  wait_ms $(( 1000 + $(rand 2001) ))
fi

case $stage in
  # wave.toml, standing in for single-ticket-wave.toml.
  ticket)
    echo "ticket: read \"$1\" as the task (waited ${ms}ms)"
    out "{\"items\": [{\"task\": \"$(quoted "$1")\"}]}" ;;
  setup)
    echo "setup: made the worktree .worktrees/feature-show-the-wave from origin/main (waited ${ms}ms)" ;;
  pr)
    url=https://github.com/example/looprail/pull/1234
    echo "pr: opened the draft pull request $url (waited ${ms}ms)"
    out "{\"url\": \"$url\"}" ;;
  main-merge)
    echo "merge: origin/main had not moved, nothing to merge (waited ${ms}ms)" ;;
  land)
    echo "land: merged $1 into main and deleted the branch on origin (waited ${ms}ms)" ;;
  cleanup)
    echo "cleanup: removed .worktrees/feature-show-the-wave and its branch (waited ${ms}ms)" ;;

  # wave-implement.toml, standing in for the real wave-implement.toml.
  prepare)
    echo "prepare: named the scope folder for \"$1\" (waited ${ms}ms)" ;;
  scope)
    mkdir -p "$plan"
    printf '%s' '[{"id": "1.1", "title": "Add the wave label to next'"'"'s outputs"}, {"id": "1.2", "title": "Keep each wave'"'"'s number in the run record"}, {"id": "1.3", "title": "Name the wave in a looprail step'"'"'s item label"}]' > "$plan/wave-1.json"
    printf '%s' '[{"id": "2.1", "title": "Show the current wave in the run header"}, {"id": "2.2", "title": "Group the nested runs under their wave"}, {"id": "2.3", "title": "Show the step each task is on in its row"}, {"id": "2.4", "title": "Mark a wave done once more passes"}]' > "$plan/wave-2.json"
    printf '%s' '[{"id": "3.1", "title": "Describe the wave view in the web page doc"}, {"id": "3.2", "title": "Test the wave view with a three-wave run"}]' > "$plan/wave-3.json"
    echo 3 > "$plan/waves"
    echo 0 > "$plan/done"
    echo "scope: planned 3 waves of 3, 4 and 2 tasks (waited ${ms}ms)" ;;
  start)
    echo "start: works on feature/show-the-wave and saved the plan in it (waited ${ms}ms)" ;;
  next)
    waves=$(cat "$plan/waves")
    wave=$(( $(cat "$plan/done") + 1 ))
    if [ "$wave" -gt "$waves" ]; then
      echo "next: all $waves waves are merged (waited ${ms}ms)"
      out '{"wave": 0, "items": []}'
    else
      tasks=$(cat "$plan/wave-$wave.json")
      count=$(printf '%s' "$tasks" | grep -o '"id"' | wc -l | tr -d ' ')
      echo "next: wave $wave of $waves runs its $count tasks (waited ${ms}ms)"
      out "{\"wave\": $wave, \"items\": [{\"wave\": $wave, \"tasks\": \"$(quoted "$tasks")\"}]}"
    fi ;;
  more)
    waves=$(cat "$plan/waves")
    echo "$1" > "$plan/done"
    if [ "$1" -lt "$waves" ]; then
      echo "more: wave $1 of $waves is merged and wave $(( $1 + 1 )) is left, so the run goes back to next" >&2
      exit 1
    fi
    echo "more: wave $1 of $waves is merged, the last one (waited ${ms}ms)" ;;
  pending)
    if [ "$(seen review)" = 0 ]; then
      echo "pending: no review yet, so there is nothing to fix (waited ${ms}ms)"
    else
      echo "pending: the review left 2 must_fix findings for fix (waited ${ms}ms)"
    fi ;;
  fix)
    if [ "$(seen review)" = 0 ]; then
      echo "fix: nothing to fix (waited ${ms}ms)"
    else
      echo "fix: fixed the 2 must_fix findings, and the checks pass (waited ${ms}ms)"
    fi ;;
  review)
    tries review
    if [ "$tries" = 1 ]; then
      echo "review: found 2 must_fix findings in the branch (waited ${ms}ms)"
    else
      echo "review: found no must_fix findings on try $tries (waited ${ms}ms)"
    fi ;;
  reviewed)
    if [ "$(seen review)" = 1 ]; then
      echo "reviewed: the review left 2 must_fix findings, so the run goes back to pending" >&2
      exit 1
    fi
    echo "reviewed: the review left nothing to fix (waited ${ms}ms)" ;;
  commit)
    echo "commit: committed the review's fixes on feature/show-the-wave (waited ${ms}ms)" ;;

  # wave-tasks.toml, standing in for parallel-implement.toml.
  plan)
    count=$(printf '%s' "$2" | grep -o '"id"' | wc -l | tr -d ' ')
    echo "plan: wave $1 has $count tasks (waited ${ms}ms)"
    out "{\"count\": $count, \"items\": $2}" ;;
  worktree)
    echo "setup: made the worktree of task $1 from the branch (waited ${ms}ms)" ;;
  merge)
    tries "merge-wave-$1"
    if [ "$1" = 2 ] && [ "$tries" = 1 ]; then
      echo "merge: merged tasks 2.1 and 2.2, then task 2.3 conflicts in internal/web/page.go (waited ${ms}ms)"
      out '{"conflicted": true}'
    else
      echo "merge: merged every task of wave $1 on try $tries (waited ${ms}ms)"
      out '{"conflicted": false}'
    fi ;;
  resolve)
    echo "resolve: kept both sides of internal/web/page.go in wave $1 (waited ${ms}ms)" ;;
  merged)
    if [ "$1" = 2 ] && [ "$(seen "merge-wave-$1")" = 1 ]; then
      echo "merged: tasks 2.3 and 2.4 are left after the conflict, so the run goes back to merge" >&2
      exit 1
    fi
    echo "merged: every task of wave $1 is merged (waited ${ms}ms)" ;;
  remove)
    echo "cleanup: removed the worktrees of wave $1 (waited ${ms}ms)" ;;
  verify)
    echo "verify: the checks and the tests pass on the branch after wave $1 (waited ${ms}ms)" ;;
  wave-commit)
    echo "commit: nothing for wave $1 to commit after verify (waited ${ms}ms)" ;;

  # wave-task.toml, standing in for implement.toml.
  init)
    echo "init: task $1, \"$2\" (waited ${ms}ms)" ;;
  code)
    echo "code: implemented task $1 (waited ${ms}ms)" ;;
  auto-fixes)
    echo "auto-fixes: formatted task $1 (waited ${ms}ms)" ;;
  checks)
    echo "checks: every check passes for task $1 (waited ${ms}ms)" ;;
  tests)
    echo "tests: the tests pass for task $1 (waited ${ms}ms)" ;;
  failures)
    echo "failures: nothing failed for task $1 (waited ${ms}ms)" ;;
  ci)
    tries "ci-$1"
    if { [ "$1" = 1.2 ] || [ "$1" = 2.3 ]; } && [ "$tries" = 1 ]; then
      echo "ci: lint fails for task $1 on try $tries, so the run goes back to auto-fixes" >&2
      exit 1
    fi
    echo "ci: task $1 passes on try $tries (waited ${ms}ms)" ;;
  diff)
    echo "diff: task $1 changed $(( ms % 5 + 1 )) files (waited ${ms}ms)" ;;
  *)
    echo "wave.sh: unknown stage $stage" >&2
    exit 2 ;;
esac
