# Work taken in waves: tickets, each wave only once the ones before it are
# closed (wave-tickets), and planned tasks, each wave merged into one branch
# before the next starts from it (wave-implement).
use shared.nu *
use worktree.nu [add-worktree]
use scope.nu [load-plan scope-dir]

# Commands for running tickets or planned tasks in waves.
export def "main wave" [] { help main wave }

# WAVES as lists of issue numbers: commas between tickets, semicolons between
# waves, as in "16,17;19,20,21". A # before a number is allowed.
export def parse-waves [waves: string] {
  let parsed = $waves | split row ";" | each {|w| $w | split row "," | str trim | str trim --left --char "#" | where {|n| $n != "" } | into int }
  if ($parsed | length) > 50 {
    error make --unspanned { msg: $"At most 50 waves, got ($parsed | length)." }
  }
  $parsed
}

def open-issues [] {
  ^gh issue list --state open --limit 1000 --json number | from json | get number
}

# The first wave, from 1, that holds an open ticket, with those tickets; wave 0
# and no tickets when none is open.
export def plan-wave [waves: list, open: list<int>] {
  for i in 0..<($waves | length) {
    let tickets = $waves | get $i | where {|n| $n in $open }
    if ($tickets | is-not-empty) { return { wave: ($i + 1), tickets: $tickets } }
  }
  { wave: 0, tickets: [] }
}

# Whether the next wave should run: every ticket up to WAVE is closed and a
# later wave still has an open one.
export def more-waves [waves: list, wave: int, open: list<int>] {
  if $wave == 0 { return false }
  let done = $waves | first $wave | flatten | all {|n| $n not-in $open }
  let later = $waves | skip $wave | flatten | any {|n| $n in $open }
  $done and $later
}

# Plan the first wave of WAVES that still has an open ticket.
#
# Prints {"wave": <n, 0 when no ticket is open>, "items": [{"issue", "worktrees_root"}]},
# the wave's open tickets as single-ticket inputs.
export def "main wave plan" [
  waves: string # issue numbers, commas between tickets and semicolons between waves
  root: string = ".worktrees" # the folder the worktrees live in
] {
  let plan = plan-wave (parse-waves $waves) (open-issues)
  { wave: $plan.wave, items: ($plan.tickets | each {|n| { issue: $n, worktrees_root: $root } }) } | to json --raw
}

# Exit 1 when the next wave should run, after WAVE: every ticket up to it is
# closed and a later wave has an open one. Exits 0 when there is nothing left to
# run, or when a ticket up to WAVE is still open, so no wave builds on a change
# that is not on main.
export def "main wave done" [
  waves: string # issue numbers, commas between tickets and semicolons between waves
  wave: int # the wave that just ran
] {
  if (more-waves (parse-waves $waves) $wave (open-issues)) {
    print $"Wave ($wave) is closed; the next one runs."
    exit 1
  }
  print "No wave is left to run."
}

# Report every wave's tickets and their state to report.md in the run's folder,
# or in .tmp/waves outside a run.
#
# Prints the report on stderr and {"file": <path>, "open": <tickets still open>}.
export def "main wave report" [
  waves: string # issue numbers, commas between tickets and semicolons between waves
] {
  let parsed = parse-waves $waves
  let all = ^gh issue list --state all --limit 1000 --json number,state,title | from json
  let lines = $parsed | enumerate | each {|w|
    let rows = $w.item | each {|n|
      let found = $all | where number == $n
      if ($found | is-empty) { $"- #($n) missing" } else { $"- #($n) ($found.0.state): ($found.0.title)" }
    }
    [$"## Wave ($w.index + 1)" ...$rows ""]
  } | flatten
  let open = $parsed | flatten | where {|n| ($all | where number == $n and state == "OPEN" | is-not-empty) } | length
  let status = if $open > 0 {
    $"INCOMPLETE: ($open) ticket\(s\) are still open, and the waves after the first open one did not run."
  } else { "COMPLETE: every ticket is closed." }
  let report = ["# wave-tickets report" "" $status "" ...$lines] | str join "\n"
  let run = $env.LOOPRAIL_CURRENT_RUN_DIR? | default ""
  let dir = if ($run | is-not-empty) { $run } else { root | path join .tmp waves }
  mkdir $dir
  let file = $dir | path join report.md
  $report | save --raw --force $file
  print --stderr $report
  { file: $file, open: $open } | to json --raw
}

def implement-dir [worktree: string] { $worktree | path join .tmp wave-implement }

def implement-state [worktree: string] {
  let dir = implement-dir $worktree
  let file = $dir | path join plan.json
  if not ($file | path exists) {
    error make --unspanned { msg: $"($file) is missing: run looprail-dev wave start first." }
  }
  let done = $dir | path join done.json
  { plan: (open --raw $file | from json), done: (if ($done | path exists) { open --raw $done | from json } else { [] }) }
}

# Name the scope folder plan-waves plans TASK in for wave-implement.
#
# The folder is scope in the run's folder, so wave-implement runs started at
# the same time each plan and build their own task, and a resumed run finds
# its plan again. Prints {"dir": <its absolute path>, "items": [{"task",
# "scope_dir"}]}, one item holding plan-waves' inputs.
export def "main wave prepare" [
  task: string # the task to plan
] {
  let dir = scope-dir
  { dir: $dir, items: [{ task: $task, scope_dir: $dir }] } | to json --raw
}

# Start wave-implement on the plan plan-waves wrote to plan.json in --scope.
#
# The branch is --branch, or feature/<the plan's title as a slug> without it,
# and its worktree ROOT/<the branch as one folder name>, made from BASE's
# branch on origin (main or origin/main both name origin/main), after it is
# fetched, or kept when it is there already. The plan goes to the worktree's
# .tmp/wave-implement/plan.json, keeping which waves are merged when it is the
# plan an earlier run saved there. Prints {"branch", "worktree", "items":
# [{"worktree", "task"}]}, one item for the looprail steps that run on the
# branch: review.toml and merge-main.toml take --task as the task it implements.
export def "main wave start" [
  base: string = "main" # the branch on origin to start from
  root: string = ".worktrees" # the folder the worktrees live in
  --branch: string = "" # the branch to work on; empty names it from the plan's title
  --scope: string = "" # the scope folder plan-waves planned in; empty uses the run's own
  --task: string = "" # the task the branch implements, handed on to its review
] {
  let scope = scope-dir $scope
  let plan = load-plan $scope
  let slug = $plan.title | str lowercase | str replace --all --regex '[^a-z0-9]+' '-' | str substring 0..39 | str trim --char '-'
  let branch = if ($branch | str trim | is-empty) { $"feature/($slug)" } else { $branch }
  let worktree = add-worktree $branch $root $"origin/($base | str replace --regex '^origin/' '')"
  let dir = implement-dir $worktree
  mkdir $dir
  let file = $dir | path join plan.json
  let same = ($file | path exists) and ((open --raw $file | from json) == $plan)
  if not $same {
    $plan | to json | save --raw --force $file
    rm --force ($dir | path join done.json)
  }
  { branch: $branch, worktree: $worktree, items: [{ worktree: $worktree, task: $task }] } | to json --raw
}

# The first wave of the plan in WORKTREE that is not merged yet, as parallel-implement inputs.
#
# Prints {"wave": <n, 0 when every wave is merged>, "items": [{"tasks",
# "branch", "worktrees_root", "push_remote"}]}: one item, holding the wave's
# tasks as the JSON list parallel-implement takes, each with its id, its title
# and body as the task, its category and its files, or none when every wave
# is merged.
export def "main wave next" [
  worktree: string # the worktree of the branch the waves merge into
  root: string = ".worktrees" # the folder the worktrees live in
  push_remote: bool = false # whether parallel-implement pushes the branch after the wave
] {
  let state = implement-state $worktree
  let left = $state.plan.waves | where {|w| $w.number not-in $state.done }
  if ($left | is-empty) { return ({ wave: 0, items: [] } | to json --raw) }
  let wave = $left.0
  let tasks = $wave.tasks | each {|t| { id: $t.id, task: $"# ($t.title)\n\n($t.body)", category: $t.category, files: $t.files } }
  let branch = ^git -C $worktree branch --show-current | str trim
  print --stderr $"Wave ($wave.number) of ($state.plan.waves | length): ($wave.title), ($tasks | length) tasks."
  { wave: $wave.number, items: [{ tasks: ($tasks | to json --raw), branch: $branch, worktrees_root: $root, push_remote: $push_remote }] } | to json --raw
}

# Append what parallel-implement recorded for WAVE to the run state's strays
# and conflicts, each entry tagged {"wave": WAVE}.
#
# ENTRIES are parallel-implement's overlaps output, one per entry of the w
# step, each a JSON object holding its strays and conflicts, lists of
# {"task", "files"}. An entry that is not JSON fails. Prints how many it appended.
export def "main wave overlaps" [
  wave: int # the wave that just ran
  ...entries: string # the w step's entries, each as JSON
] {
  let parsed = $entries | each {|e|
    try { $e | from json } catch {|err| error make --unspanned { msg: $"An entry is not valid JSON: ($err.msg)" } }
  }
  let tag = {|name| $parsed | each {|e| $e | get --optional $name | default [] } | flatten | each {|x| { wave: $wave } | merge $x } }
  let strays = do $tag strays
  let conflicts = do $tag conflicts
  state-append strays $strays
  state-append conflicts $conflicts
  $"Wave ($wave): ($strays | length) tasks changed files outside their files, ($conflicts | length) merges conflicted."
}

# Record WAVE as merged, and exit 1 while a later wave is left to run.
export def "main wave finish" [
  worktree: string # the worktree of the branch the waves merge into
  wave: int # the wave that just merged, 0 for none
] {
  let state = implement-state $worktree
  let done = if $wave == 0 { $state.done } else { $state.done | append $wave | uniq }
  $done | to json | save --raw --force (implement-dir $worktree | path join done.json)
  let left = $state.plan.waves | where {|w| $w.number not-in $done }
  if ($left | is-not-empty) {
    print $"Wave ($wave) is merged; wave ($left.0.number) runs next."
    exit 1
  }
  print "Every wave is merged."
}
