# Work taken in waves: tickets, each wave only once the ones before it are
# closed (wave-tickets), and planned tasks, each wave merged into one branch
# before the next starts from it (wave-implement).
use shared.nu *
use worktree.nu [add-worktree]
use scope.nu [checked-plan]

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

# The plan `wave start` set in the run state, and the waves merged so far.
def implement-state [] {
  { plan: (state-need plan "wave start sets it"), done: (state-get done | default []) }
}

# Start wave-implement on the plan plan-waves handed back.
#
# WAVES are plan-waves' plan output, one word per wave, each a JSON object,
# so no argument holds the whole plan: checked as `scope print` checks them
# with --title and --summary, the plan's. The branch is
# --branch, or feature/<the title as a slug> without it, and its worktree
# ROOT/<the branch as one folder name>, made from BASE's branch on origin
# (main or origin/main both name origin/main), after it is fetched, or kept
# when it is there already. The plan goes to the run state's plan; which
# waves are merged is the state's done, so a resumed run goes on from there
# and a fresh one starts from the first wave. Prints {"branch", "worktree",
# "items": [{"worktree", "task"}]}, one item for the looprail steps that run
# on the branch: review.toml and merge-main.toml take --task as the task it
# implements.
export def "main wave start" [
  base: string = "main" # the branch on origin to start from
  root: string = ".worktrees" # the folder the worktrees live in
  ...waves: string # plan-waves' plan output, each wave as JSON
  --title: string = "" # the plan's title
  --summary: string = "" # the plan's summary
  --branch: string = "" # the branch to work on; empty names it from the plan's title
  --task: string = "" # the task the branch implements, handed on to its review
] {
  mut parsed = []
  for w in ($waves | enumerate) {
    let wave = try { $w.item | from json --strict } catch {|e| error make --unspanned { msg: $"The wave ($w.index) of the plan is not valid JSON: ($e.msg)" } }
    $parsed = $parsed | append [$wave]
  }
  let waves = $parsed
  let checked = checked-plan { title: $title, summary: $summary, waves: $waves }
  let slug = $checked.title | str lowercase | str replace --all --regex '[^a-z0-9]+' '-' | str substring 0..39 | str trim --char '-'
  let branch = if ($branch | str trim | is-empty) { $"feature/($slug)" } else { $branch }
  let worktree = add-worktree $branch $root $"origin/($base | str replace --regex '^origin/' '')"
  state-set plan $checked.waves
  { branch: $branch, worktree: $worktree, items: [{ worktree: $worktree, task: $task }] } | to json --raw
}

# The first wave of the plan in the run state that is not merged yet, as
# parallel-implement inputs.
#
# Prints {"wave": <n, 0 when every wave is merged>, "items": [{"tasks",
# "branch", "worktrees_root", "push_remote"}]}: one item, holding the wave's
# tasks as the JSON list parallel-implement takes, each with its id, its title
# and body as the task, its category and its files, or none when every wave
# is merged. The branch is WORKTREE's.
export def "main wave next" [
  worktree: string # the worktree of the branch the waves merge into
  root: string = ".worktrees" # the folder the worktrees live in
  push_remote: bool = false # whether parallel-implement pushes the branch after the wave
] {
  let state = implement-state
  let left = $state.plan | where {|w| $w.number not-in $state.done }
  if ($left | is-empty) { return ({ wave: 0, items: [] } | to json --raw) }
  let wave = $left.0
  let tasks = $wave.tasks | each {|t| { id: $t.id, task: $"# ($t.title)\n\n($t.body)", category: $t.category, files: $t.files } }
  let branch = ^git -C $worktree branch --show-current | str trim
  print --stderr $"Wave ($wave.number) of ($state.plan | length): ($wave.title), ($tasks | length) tasks."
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

# Record WAVE as merged: append it to the run state's done.
export def "main wave finish" [
  wave: int # the wave that just merged
] {
  state-append done [$wave]
  print $"Wave ($wave) is merged."
}

# Exit 1 while a wave of the plan in the run state is not in its done, for
# the gate that sends the run back to the next wave.
export def "main wave more" [] {
  let state = implement-state
  let left = $state.plan | where {|w| $w.number not-in $state.done }
  if ($left | is-not-empty) {
    print $"Wave ($left.0.number) runs next."
    exit 1
  }
  print "Every wave is merged."
}
