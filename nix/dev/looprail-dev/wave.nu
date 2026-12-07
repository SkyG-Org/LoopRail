# Tickets taken in waves, for .agents/looprails/wave-tickets.toml.
use cli.nu [no-command]
use shared.nu [root]

# Commands for running tickets in waves.
export def --wrapped "main wave" [...words: string] { no-command wave $words }

# WAVES as lists of issue numbers: commas between tickets, semicolons between
# waves, as in "16,17;19,20,21". A # before a number is allowed.
export def parse-waves [waves: string] {
  let parsed = $waves | split row ";" | each {|w| $w | split row "," | str trim | str trim --left --char "#" | where {|n| $n != "" } | into int }
  if ($parsed | length) > 50 {
    error make --unspanned { msg: $"At most 50 waves, got ($parsed | length)." }
  }
  $parsed
}

# WAVE_ISSUES as a list of issue numbers, one per wave, semicolons between
# them, as in "538;536". A # before a number is allowed, and an empty string is
# no wave issue.
export def parse-wave-issues [wave_issues: string] {
  $wave_issues | split row ";" | str trim | str trim --left --char "#" | where {|n| $n != "" } | into int
}

# The issue numbers of HEADS, branches named <type>/<issue>/<slug>.
export def head-tickets [heads: list] {
  $heads | each {|head|
    if $head =~ '^[^/]+/[0-9]+/' { $head | split row "/" | get 1 | into int }
  } | compact | uniq
}

# The issue numbers whose pull request, from a branch named <type>/<issue>/<slug>,
# is merged into BASE.
export def merged-tickets [base: string] {
  head-tickets (^gh pr list --state merged --base $base --limit 1000 --json headRefName | from json | get headRefName)
}

# The issues of NUMBERS as [{"number", "state", "title"}], state OPEN or
# CLOSED, from one GitHub query. An issue GitHub does not find is left out.
export def issues-of [numbers: list] {
  let wanted = $numbers | uniq
  if ($wanted | is-empty) { return [] }
  let fields = $wanted | each {|n| $"i($n): issue\(number: ($n)\) { number state title }" } | str join " "
  let query = $"query\($owner: String!, $name: String!\) { repository\(owner: $owner, name: $name\) { ($fields) } }"
  # GitHub answers an issue it does not find with an error and a null, and gh
  # then fails while it still prints what it found.
  let result = ^gh api graphql -F 'owner={owner}' -F 'name={repo}' -f $"query=($query)" | complete
  let found = try { $result.stdout | from json | get data.repository } catch {
    error make --unspanned { msg: $"GitHub did not give the issues ($wanted | str join ', '): ($result.stderr | str trim)" }
  }
  $found | values | compact
}

# The state of ticket N on BASE, the branch it merges into, from ISSUES, as
# issues-of gives them, and MERGED, the tickets whose pull request into BASE is
# merged: CLOSED when its issue is closed; MERGED when BASE is not main and its
# pull request is, which covers a merge whose close of the issue failed; else
# OPEN, or MISSING when GitHub has no such issue.
export def ticket-state [n: int, base: string, issues: list, merged: list] {
  let found = $issues | where number == $n
  if ($found | is-not-empty) and $found.0.state == "CLOSED" {
    "CLOSED"
  } else if $base != "main" and $n in $merged {
    "MERGED"
  } else if ($found | is-empty) { "MISSING" } else { "OPEN" }
}

# The tickets of TICKETS that are landed on BASE, from ISSUES and MERGED as
# ticket-state takes them: their issue is closed, or BASE is not main and
# their pull request into it is merged.
export def landed-tickets [tickets: list, base: string, issues: list, merged: list] {
  $tickets | where {|n| (ticket-state $n $base $issues $merged) in [CLOSED MERGED] }
}

# The tickets of PARSED, the waves, that are not landed, as {"number"} records.
# Into main a ticket lands when its issue is closed. Into another branch, for
# whose merges GitHub closes no issue, a ticket lands when its issue is closed,
# which `pr merge --close` does, or its pull request into that branch is merged.
export def open-tickets [parsed: list, base: string] {
  if $base == "main" {
    ^gh issue list --state open --limit 1000 --json number | from json
  } else {
    let tickets = $parsed | flatten | uniq
    let landed = landed-tickets $tickets $base (issues-of $tickets) (merged-tickets $base)
    $tickets | where {|n| $n not-in $landed } | each {|n| { number: $n } }
  }
}

# Print the tickets of WAVES that are not landed, as [{"number"}], in the shape
# of `gh issue list --json number`.
#
# --base is the branch the tickets merge into, main by default, where a ticket
# is landed once its issue is closed. For any other branch it is landed once
# its issue is closed or its pull request into that branch is merged.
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
# Into main a ticket's state is its issue's, OPEN or CLOSED. With --base, a
# branch other than main, it is CLOSED once its issue is, MERGED once its pull
# request into that branch is and its issue is still open, as `wave open`
# says, and OPEN until then.
export def "main wave report" [
  waves: string # issue numbers, commas between tickets and semicolons between waves
  --base: string = "main" # the branch the tickets merge into
] {
  let parsed = parse-waves $waves
  let tickets = $parsed | flatten | uniq
  let issues = issues-of $tickets
  let merged = if $base == "main" { [] } else { merged-tickets $base }
  let lines = $parsed | enumerate | each {|w|
    let rows = $w.item | each {|n|
      let found = $issues | where number == $n
      if ($found | is-empty) { $"- #($n) missing" } else { $"- #($n) (ticket-state $n $base $issues $merged): ($found.0.title)" }
    }
    [$"## Wave ($w.index + 1)" ...$rows ""]
  } | flatten
  # Into main an issue GitHub does not find holds nothing up, as `wave open`
  # lists only the open issues; into another branch it is not landed.
  let open = $tickets | where {|n|
    let state = ticket-state $n $base $issues $merged
    $state == "OPEN" or ($base != "main" and $state == "MISSING")
  } | length
  let status = if $open > 0 {
    $"INCOMPLETE: ($open) ticket\(s\) are still open, and the waves after the first open one did not run."
  } else if $base == "main" { "COMPLETE: every ticket is closed." } else { $"COMPLETE: every ticket is closed or merged into ($base)." }
  let report = ["# wave-tickets report" "" $status "" ...$lines] | str join "\n"
  let run = $env.LOOPRAIL_CURRENT_RUN_DIR? | default ""
  let dir = if ($run | is-not-empty) { $run } else { root | path join .tmp waves }
  mkdir $dir
  let file = $dir | path join report.md
  $report | save --raw --force $file
  print --stderr $report
  { file: $file, open: $open } | to json --raw
}

# The wave issues of WAVE_ISSUES, one per wave of PARSED in the same order, to
# close: each one still open in ISSUES whose tasks are all landed on BASE, as
# landed-tickets says from ISSUES and MERGED. Gives [{"number", "wave"}], the
# wave counted from 1. Fails when there are not as many wave issues as waves.
export def waves-to-close [parsed: list, wave_issues: list, base: string, issues: list, merged: list] {
  if ($wave_issues | length) != ($parsed | length) {
    error make --unspanned { msg: $"There are ($parsed | length) waves but ($wave_issues | length) wave issues; give one wave issue per wave, in wave order." }
  }
  $parsed | zip $wave_issues | enumerate | each {|w|
    let tasks = $w.item.0
    let number = $w.item.1
    let open = $issues | where number == $number and state == "OPEN" | is-not-empty
    let landed = landed-tickets $tasks $base $issues $merged
    let done = $tasks | all {|n| $n in $landed }
    if $open and $done { { number: $number, wave: ($w.index + 1) } }
  } | compact
}

# Close each wave issue whose tasks are all landed on --base, as `wave open`
# says, as completed, with a comment that says so.
#
# WAVE_ISSUES holds one wave issue per wave of WAVES, in wave order, as in
# "538;536". A wave issue already closed is left as it is, and an empty
# WAVE_ISSUES closes nothing. Fails, closing nothing, when there are not as
# many wave issues as waves. Prints {"closed": [<the wave issues it closed>]}.
export def "main wave close" [
  wave_issues: string # the wave issues, one per wave, semicolons between them
  waves: string # issue numbers, commas between tickets and semicolons between waves
  --base: string = "main" # the branch the tickets merge into
] {
  let numbers = parse-wave-issues $wave_issues
  if ($numbers | is-empty) { return ({ closed: [] } | to json --raw) }
  let parsed = parse-waves $waves
  let issues = issues-of ($parsed | flatten | append $numbers)
  let merged = if $base == "main" { [] } else { merged-tickets $base }
  let closing = waves-to-close $parsed $numbers $base $issues $merged
  for w in $closing {
    ^gh issue close $w.number --reason completed --comment $"Every task of wave ($w.wave) is closed or merged into ($base)." | ignore
    print --stderr $"Closed wave ($w.wave), #($w.number)."
  }
  { closed: ($closing | get --optional number) } | to json --raw
}
