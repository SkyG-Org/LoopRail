# Tickets taken in waves, for .agents/looprails/wave-tickets.toml.
use shared.nu [root]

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
