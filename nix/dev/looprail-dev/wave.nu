# Tickets taken in waves, each wave only once the ones before it are closed.

# Commands for running tickets in waves.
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

# Report every wave's tickets and their state to .tmp/waves/report.md.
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
  let dir = ^git rev-parse --show-toplevel | str trim | path join .tmp waves
  mkdir $dir
  let file = $dir | path join report.md
  $report | save --raw --force $file
  print --stderr $report
  { file: $file, open: $open } | to json --raw
}
