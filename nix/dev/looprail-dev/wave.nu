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

# The issue numbers whose pull request, from a branch named <type>/<issue>/<slug>,
# is merged into BASE.
export def landed-tickets [base: string] {
  ^gh pr list --state merged --base $base --limit 1000 --json headRefName | from json | get headRefName | each {|head|
    if $head =~ '^[^/]+/[0-9]+/' { $head | split row "/" | get 1 | into int }
  } | compact | uniq
}

# The tickets of PARSED, the waves, that are not landed, as {"number"} records.
# Into main a ticket lands when its issue is closed. A pull request into another
# branch closes no issue, so then a ticket lands when its pull request is merged.
export def open-tickets [parsed: list, base: string] {
  if $base == "main" {
    ^gh issue list --state open --limit 1000 --json number | from json
  } else {
    let landed = landed-tickets $base
    $parsed | flatten | uniq | where {|n| $n not-in $landed } | each {|n| { number: $n } }
  }
}

# Print the tickets of WAVES that are not landed, as [{"number"}], in the shape
# of `gh issue list --json number`.
#
# --base is the branch the tickets merge into, main by default, where a ticket
# is landed once its issue is closed. For any other branch it is landed once
# its pull request into that branch is merged, whatever its issue says.
export def "main wave open" [
  waves: string # issue numbers, commas between tickets and semicolons between waves
  --base: string = "main" # the branch the tickets merge into
] {
  open-tickets (parse-waves $waves) $base | to json --raw
}

# Report every wave's tickets and their state to report.md in the run's folder,
# or in .tmp/waves outside a run.
#
# Prints the report on stderr and {"file": <path>, "open": <tickets still open>}.
# With --base, a branch other than main, a ticket is merged once its pull
# request into that branch is, as `wave open` says, and open until then.
export def "main wave report" [
  waves: string # issue numbers, commas between tickets and semicolons between waves
  --base: string = "main" # the branch the tickets merge into
] {
  let parsed = parse-waves $waves
  let all = ^gh issue list --state all --limit 1000 --json number,state,title | from json
  let pending = if $base == "main" { [] } else { open-tickets $parsed $base | get number }
  let state_of = {|n, found|
    if $base == "main" { $found.state } else if $n in $pending { "OPEN" } else { "MERGED" }
  }
  let lines = $parsed | enumerate | each {|w|
    let rows = $w.item | each {|n|
      let found = $all | where number == $n
      if ($found | is-empty) { $"- #($n) missing" } else { $"- #($n) (do $state_of $n $found.0): ($found.0.title)" }
    }
    [$"## Wave ($w.index + 1)" ...$rows ""]
  } | flatten
  let open = if $base == "main" {
    $parsed | flatten | where {|n| ($all | where number == $n and state == "OPEN" | is-not-empty) } | length
  } else {
    $parsed | flatten | uniq | where {|n| $n in $pending } | length
  }
  let status = if $open > 0 {
    $"INCOMPLETE: ($open) ticket\(s\) are still open, and the waves after the first open one did not run."
  } else if $base == "main" { "COMPLETE: every ticket is closed." } else { $"COMPLETE: every ticket is merged into ($base)." }
  let report = ["# wave-tickets report" "" $status "" ...$lines] | str join "\n"
  let run = $env.LOOPRAIL_CURRENT_RUN_DIR? | default ""
  let dir = if ($run | is-not-empty) { $run } else { root | path join .tmp waves }
  mkdir $dir
  let file = $dir | path join report.md
  $report | save --raw --force $file
  print --stderr $report
  { file: $file, open: $open } | to json --raw
}
