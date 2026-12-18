# The open tickets of the Planned Next (Simple) column of the Looprails:
# Roadmap project triaged, planned into waves and landed on main, each on its
# own pull request, for .agents/looprails/planned-next-simple.toml and
# .agents/looprails/ticket-batch.toml; and the tickets of any column that need
# scoping settled with a person, for .agents/looprails/needs-scoping.toml.
use cli.nu [no-command]
use looprail_state_handlers.nu *
use followup.nu [project-status-issues status-issues project_owner project_number]
use scope.nu [text-of is-list shared-files]
use worktree.nu [add-detached-worktree]

# Commands for triaging, planning and landing the Planned Next (Simple) tickets.
export def --wrapped "main planned" [...words: string] { no-command planned $words }

# Commands for settling the tickets of any column that need scoping.
export def --wrapped "main planned scope" [...words: string] { no-command planned $words }

# The Looprails: Roadmap project's id, its Status field and the options of it
# the looprails set.
const project_id = "PVT_kwDOFQMrd84BsrHG"
const status_field = "PVTSSF_lADOFQMrd84BsrHGzhq4JF8"
const project_title = "Looprails: Roadmap"
export const simple_status = "Planned Next (Simple)"
export const complex_status = "Planned Next (Complex)"
export const done_status = "Done"
const status_options = {
  "Planned Next (Simple)": "47fc9ee4"
  "Planned Next (Complex)": "f0edd8ed"
  "Done": "98236657"
}

# The prefix of the title of a ticket the triage found needs scoping, which
# keeps it out of later runs while it stays in the column.
export const scoping_prefix = "[Needs Scoping]"

# The folder, under the worktrees folder, of the checkout of origin/main the
# agents read.
const checkout_name = "planned-main"

def sections [...parts: string] {
  $parts | where {|p| $p | is-not-empty } | str join "\n\n"
}

# The tickets of FOUND, as status-issues gives them, a run takes: those whose
# title does not start with [Needs Scoping] yet.
export def planned-tickets [found: list] {
  $found | where {|t| not ($t.title | str starts-with $scoping_prefix) }
}

# List the open tickets of the Planned Next (Simple) column, and check out
# origin/main for the agents to read.
#
# A ticket is an open issue of this repo whose Status on the Looprails:
# Roadmap project is Planned Next (Simple) and whose title does not start with
# [Needs Scoping]. Fetches origin/main and checks it out on a detached HEAD in
# ROOT/planned-main, or moves the checkout an earlier run left there to it.
# Prints {"items": [{"issue", "title"}], "worktree": <the checkout's path>,
# "main_sha": <the commit it is at>}.
export def "main planned list" [
  root: string = ".worktrees" # the folder the checkout of origin/main is made in
] {
  let found = planned-tickets (project-status-issues $simple_status)
  let path = add-detached-worktree ($root | path join $checkout_name)
  let sha = ^git -C $path rev-parse HEAD | str trim
  print --stderr $"($found | length) ticket\(s\) in ($simple_status); origin/main is at ($sha)."
  { items: $found, worktree: $path, main_sha: $sha } | to json --raw
}

# TICKETS, [{"issue", "title"}], sorted by the triage's VERDICTS,
# [{"issue", "verdict", "reason"}], as {"ready", "scoping", "complex"}, each
# [{"issue", "title", "reason"}] in the tickets' order. The last verdict of a
# ticket counts. Fails, naming them, when a ticket has no verdict or a verdict
# names no ticket.
export def triage-outcome [tickets: list, verdicts: list] {
  let known = $tickets | each {|t| $t.issue }
  let unknown = $verdicts | each {|v| $v.issue } | uniq | where {|n| $n not-in $known } | each {|n| $"a verdict names #($n), which is not a listed ticket" }
  let missing = $known | where {|n| $verdicts | all {|v| $v.issue != $n } } | each {|n| $"#($n) has no verdict" }
  let problems = $unknown ++ $missing
  if ($problems | is-not-empty) {
    error make --unspanned { msg: (["The triage is not complete:" ...($problems | each {|p| $"- ($p)" })] | str join "\n") }
  }
  let rated = $tickets | each {|t|
    let v = $verdicts | where issue == $t.issue | last
    { issue: $t.issue, title: $t.title, verdict: $v.verdict, reason: (text-of $v.reason) }
  }
  let pick = {|kind| $rated | where verdict == $kind | reject verdict }
  { ready: (do $pick ready), scoping: (do $pick needs-scoping), complex: (do $pick too-complex) }
}

# TITLE with the [Needs Scoping] prefix, which it keeps when it has it.
export def scoping-title [title: string] {
  if ($title | str starts-with $scoping_prefix) { $title } else { $"($scoping_prefix) ($title)" }
}

# The comment on a ticket the triage rated VERDICT, needs-scoping or
# too-complex, for REASON.
export def triage-comment [verdict: string, reason: string] {
  let head = match $verdict {
    "needs-scoping" => $"The Planned Next \(Simple\) looprail skipped this ticket: it needs scoping before an agent can implement it. It is retitled ($scoping_prefix) and stays in the column; later runs skip it until the prefix is removed."
    "too-complex" => $"The Planned Next \(Simple\) looprail moved this ticket to ($complex_status): it is too big for a single agent."
    _ => { error make --unspanned { msg: $"No comment for the verdict \"($verdict)\"." } }
  }
  sections $head $"**Why:** ($reason)"
}

# The Status of an issue on the Looprails: Roadmap project, from gh's JSON
# for its projectItems, or "" when it is not on it.
export def project-status [items: list] {
  $items | where {|p| $p.title? == $project_title } | get --optional 0.status.name | default ""
}

# The triage as Markdown, from OUTCOME as triage-outcome gives it, and SHA,
# the origin/main commit the tickets were read against.
export def triage-summary [outcome: record, sha: string] {
  let count = ($outcome.ready | length) + ($outcome.scoping | length) + ($outcome.complex | length)
  let lines = {|rows| if ($rows | is-empty) { "None." } else { $rows | each {|r| $"- #($r.issue) ($r.title): ($r.reason)" } | str join "\n" } }
  sections "# Planned Next (Simple) triage" $"Triaged ($count) ticket\(s\) against origin/main at ($sha): ($outcome.ready | length) ready, ($outcome.scoping | length) need scoping, ($outcome.complex | length) too complex." "## Ready" (do $lines $outcome.ready) $"## Needs scoping: retitled ($scoping_prefix), kept in the column" (do $lines $outcome.scoping) $"## Too complex: moved to ($complex_status)" (do $lines $outcome.complex)
}

# The items the batch step runs ticket-batch.toml on: one with the READY
# tickets' numbers, the triage SUMMARY, the worktrees folder ROOT and the
# CHECKOUT the planner reads, with check_main false, as planned-next-simple
# checked main-checks before its first agent, or none when no ticket is ready.
export def batch-items [ready: list, summary: string, root: string, checkout: string] {
  if ($ready | is-empty) { return [] }
  [{ tickets: ($ready | each {|r| $r.issue }), triage: $summary, worktrees_root: $root, checkout: $checkout, check_main: false }]
}

# The id of issue URL's item on the Looprails: Roadmap project, which adds it
# when it is not on it yet.
def project-item [url: string] {
  ^gh project item-add $project_number --owner $project_owner --url $url --format json | from json | get id
}

# Sets the Status of issue URL on the Looprails: Roadmap project to STATUS.
def set-status [url: string, status: string] {
  let item = project-item $url
  ^gh project item-edit --id $item --project-id $project_id --field-id $status_field --single-select-option-id ($status_options | get $status) | ignore
}

def issue-facts [number: int] {
  ^gh issue view $number --json number,title,url,state,projectItems | from json
}

# What applying VERDICT, needs-scoping or too-complex, for REASON changes on
# the issue FACTS, gh's JSON for its title and projectItems, describes: null
# when it is already retitled or already in Planned Next (Complex), else
# {"title"} or {"status"} with the "comment" that says why, so the comment goes
# with the retitle or the move and only with it.
export def triage-change [verdict: string, reason: string, facts: record] {
  let change = match $verdict {
    "needs-scoping" => (if not ($facts.title | str starts-with $scoping_prefix) { { title: (scoping-title $facts.title) } })
    "too-complex" => (if (project-status $facts.projectItems) != $complex_status { { status: $complex_status } })
    _ => { error make --unspanned { msg: $"No change for the verdict \"($verdict)\"." } }
  }
  if $change == null { return null }
  $change | insert comment (triage-comment $verdict $reason)
}

# Retitles a ticket that needs scoping, or moves one too big for one agent to
# Planned Next (Complex), and says why, unless it already is.
def apply-triage [verdict: string, ticket: record] {
  let facts = issue-facts $ticket.issue
  let change = triage-change $verdict $ticket.reason $facts
  if $change == null { return }
  if "title" in $change {
    ^gh issue edit $ticket.issue --title $change.title | ignore
    print --stderr $"Retitled #($ticket.issue) ($scoping_prefix)."
  }
  if "status" in $change {
    set-status $facts.url $change.status
    print --stderr $"Moved #($ticket.issue) to ($change.status)."
  }
  ^gh issue comment $ticket.issue --body $change.comment | ignore
}

const categories = { ready: "Ready", needs-scoping: "Needs Scoping", too-complex: "Complex" }

# Each option carries the verdict and the reason to use if it is picked.
# On retry even a completely empty selection is intentional.
export def triage-options [tickets: list, verdicts: list, previous: list, retry: bool] {
  triage-outcome $tickets $verdicts | ignore
  let ids = $previous | each {|p| $p.id }
  $tickets | each {|t|
    let proposed = $verdicts | where issue == $t.issue | last
    $categories | transpose verdict label | each {|c|
      let id = $"($t.issue)-($c.verdict)"
      let recommended = $c.verdict == $proposed.verdict
      {
        id: $id
        group: $"#($t.issue) ($t.title)"
        label: $c.label
        description: (if $recommended { $"Recommended — ($proposed.reason)" } else { "" })
        selected: (if $retry { $id in $ids } else { $recommended })
        issue: $t.issue
        verdict: $c.verdict
        reason: (if $recommended { $proposed.reason } else { $"The reviewer overrode the triage recommendation and chose ($c.label)." })
      }
    }
  } | flatten
}

# Prepare the human review of the proposed triage.
export def "main planned checklist" [] {
  let options = triage-options (lr-get-state tickets | default []) (lr-get-state verdicts | default []) (lr-get-state selections | default []) (lr-get-state review_error | is-not-empty)
  { options: $options } | to json --raw
}

export def review-problem [tickets: list, selections: list] {
  let problems = $tickets | each {|t|
    let count = $selections | where issue == $t.issue | length
    if $count == 0 { $"#($t.issue) has no category." } else if $count > 1 { $"#($t.issue) has multiple categories." }
  }
  $problems | str join " "
}

# Reject the review until every ticket has exactly one category.
export def "main planned check-review" [] {
  let problem = review-problem (lr-get-state tickets | default []) (lr-get-state selections | default [])
  print ({ problem: $problem } | to json --raw)
  if ($problem | is-not-empty) { error make --unspanned { msg: $problem } }
}

# Apply the reviewed decisions from the run state, and keep the ready tickets.
#
# The state's selections hold the approved verdict for each listed ticket.
# A needs-scoping ticket is retitled "[Needs Scoping]
# <title>" and stays in the column, with no label; a too-complex one gets the
# Status Planned Next (Complex). Each gets a comment that says why when it is
# retitled or moved. Safe to run again: a ticket already retitled or moved is
# left so, with no new comment. Fails, changing nothing, when a
# ticket has no verdict. Prints {"items": <one item for ticket-batch.toml
# with the ready tickets, or none>, "summary": <the triage as Markdown>,
# "ready", "scoping", "complex": <how many of each>}.
export def "main planned triage" [
  root: string = ".worktrees" # the folder the worktrees live in
  --checkout: string = "" # the checkout of origin/main the planner reads
  --sha: string = "" # the origin/main commit the tickets were read against
] {
  let tickets = lr-get-state tickets | default []
  let selections = lr-get-state selections | default []
  let problem = review-problem $tickets $selections
  if ($problem | is-not-empty) { error make --unspanned { msg: $problem } }
  let outcome = triage-outcome $tickets $selections
  for t in $outcome.scoping { apply-triage needs-scoping $t }
  for t in $outcome.complex { apply-triage too-complex $t }
  let summary = triage-summary $outcome $sha
  print --stderr $summary
  {
    items: (batch-items $outcome.ready $summary $root $checkout)
    summary: $summary
    ready: ($outcome.ready | length)
    scoping: ($outcome.scoping | length)
    complex: ($outcome.complex | length)
  } | to json --raw
}

# Everything wrong with PLAN, the planner's waves, against TICKETS, the ready
# tickets' numbers, empty when it is valid: waves numbered from 1 in order,
# each with tickets, each ticket one of TICKETS with the files it touches,
# every ticket in exactly one wave, and no two tickets of a wave touching one
# file, a folder counting as every file in it.
export def wave-plan-problems [tickets: list, plan: any] {
  if not (is-list $plan) or ($plan | is-empty) { return ["the plan has no waves"] }
  mut problems = []
  if ($plan | length) > 50 { $problems ++= ["the plan exceeds 50 waves"] }
  for w in ($plan | enumerate) {
    let n = $w.index + 1
    let wave = $w.item
    if ($wave | describe) !~ '^record' { $problems ++= [$"wave ($n) is not an object"]; continue }
    if ($wave | get --optional number) != $n { $problems ++= [$"wave ($n) is numbered ($wave | get --optional number); waves are numbered from 1 in order"] }
    let listed = $wave | get --optional tickets
    if not (is-list $listed) or ($listed | is-empty) { $problems ++= [$"wave ($n) has no tickets"]; continue }
    for t in $listed {
      let issue = $t | get --optional issue
      if $issue not-in $tickets {
        $problems ++= [$"wave ($n) names #($issue), which is not a ready ticket of this batch; plan only ($tickets | each {|x| $'#($x)' } | str join ', ')"]
      }
      let files = $t | get --optional files
      if not (is-list $files) or ($files | is-empty) or ($files | any {|f| text-of $f | is-empty }) {
        $problems ++= [$"wave ($n): #($issue) must name the files it touches, as a non-empty list of paths"]
      }
    }
    let valid = $listed | where {|t| let f = $t | get --optional files; (is-list $f) and ($f | all {|x| text-of $x | is-not-empty }) }
    for s in (shared-files ($valid | each {|t| { id: $"#($t.issue)", files: $t.files } })) {
      $problems ++= [$"wave ($n): ($s.a) and ($s.b) both touch ($s.files | str join ', '); two tickets of one wave must not touch one file, or a file in a folder the other names, so put one in a later wave"]
    }
  }
  let named = $plan | where {|w| ($w | describe) =~ '^record' and (is-list ($w | get --optional tickets)) } | each {|w| $w.tickets | each {|t| $t | get --optional issue } } | flatten
  for n in $tickets {
    let count = $named | where {|x| $x == $n } | length
    if $count == 0 { $problems ++= [$"#($n) is in no wave; put every ready ticket in exactly one"] }
    if $count > 1 { $problems ++= [$"#($n) is named ($count) times; put every ready ticket in exactly one wave"] }
  }
  $problems
}

# The ticket numbers of each wave in plan order.
export def plan-waves [plan: list] {
  $plan | each {|w| $w.tickets | get issue }
}

# PLAN as Markdown, with SUMMARY, the planner's: each wave with its tickets
# and the files each touches.
export def waves-markdown [plan: list, summary: string] {
  let waves = $plan | each {|w|
    let lines = $w.tickets | each {|t| $"- #($t.issue): ($t.files | each {|f| $'`($f)`' } | str join ', ')" } | str join "\n"
    sections $"### Wave ($w.number)" $lines
  }
  sections $"## Waves: ($plan | length)" $summary ...$waves
}

# Check the planner's waves in the run state against TICKETS, the ready
# tickets, for the gate of ticket-batch.
#
# Every ticket must be in exactly one wave, no other ticket in any, and no two
# tickets of a wave may touch one file. Prints {"waves": <the waves as
# ticket-waves.toml takes them, such as [[16,17],[19]]>, "summary": <the plan as
# Markdown>, "problems": []}. When the plan breaks a rule, it prints
# {"waves": [], "summary": "", "problems": [<one line per problem>]} first,
# for the gate to record, and fails naming them.
export def "main planned check" [
  ...tickets: int # the ready tickets' issue numbers
  --summary: string = "" # how the planner grouped the tickets
] {
  let plan = lr-get-state plan | default []
  let problems = wave-plan-problems $tickets $plan
  if ($problems | is-not-empty) {
    print ({ waves: [], summary: "", problems: $problems } | to json --raw)
    error make --unspanned { msg: (["The plan is not valid:" ...($problems | each {|p| $"- ($p)" })] | str join "\n") }
  }
  let waves = plan-waves $plan
  let text = waves-markdown $plan $summary
  print --stderr $text
  { waves: $waves, summary: $text, problems: [] } | to json --raw
}


# The tickets of FACTS, gh's JSON for each ticket's number, state and
# projectItems, that landed on main, as {"done": [<the closed tickets'
# numbers>], "open": [<the open ones'>], "mark": [<the closed ones whose Status
# is not Done yet>]}.
export def done-tickets [facts: list] {
  let closed = $facts | where state == "CLOSED"
  {
    done: ($closed | get number)
    open: ($facts | where state != "CLOSED" | get number)
    mark: ($closed | where {|f| (project-status $f.projectItems) != $done_status } | get number)
  }
}

# Set each ticket that landed on main to Done.
#
# Sets the Status on the Looprails: Roadmap project of each of TICKETS whose
# issue is closed to Done, and leaves the open ones alone. Comments on none:
# each ticket links its own merged pull request. Safe to run again. Prints
# {"done": [<the closed tickets>], "open": [<the open ones>]}.
export def "main planned done" [
  ...tickets: int # the tickets of the batch
] {
  let facts = $tickets | each {|n| issue-facts $n }
  let found = done-tickets $facts
  for f in ($facts | where number in $found.mark) {
    set-status $f.url $done_status
  }
  for n in $found.done { print --stderr $"#($n) is Done." }
  for n in $found.open { print --stderr $"#($n) is still open." }
  { done: $found.done, open: $found.open } | to json --raw
}

# The column of the Looprails: Roadmap project each key of `planned scope list`
# sweeps, by its Status on the project.
export const scope_statuses = {
  "planned-next": "Planned Next (Simple)"
  "backlog": "Backlog"
  "needs-scoping": "Needs Scoping"
  "follow-up": "Follow Up"
  "community": "Community"
}

# The Status of the ticket column KEY names, or an error naming the keys there
# are.
export def scope-status [key: string] {
  if $key not-in ($scope_statuses | columns) {
    error make --unspanned { msg: $"\"($key)\" is not a column to sweep; use one of ($scope_statuses | columns | str join ', ')" }
  }
  $scope_statuses | get $key
}

# The tickets KEY's column of ITEMS, the Looprails: Roadmap project's items,
# takes: one per open issue of REPO in that column, each with its issue number,
# its title and its column. Of Planned Next (Simple), only the tickets whose
# title starts with [Needs Scoping] count, since the others are work the
# planned-next-simple looprail already takes.
export def scope-tickets [items: list, open: list, repo: string, key: string] {
  let found = status-issues $items $open $repo (scope-status $key)
  let kept = if $key == "planned-next" {
    $found | where {|t| $t.title | str starts-with $scoping_prefix }
  } else {
    $found
  }
  $kept | each {|t| { issue: $t.issue, title: $t.title, column: $key } }
}

# TITLE without the [Needs Scoping] prefix, trimmed, when it has it.
export def scope-title [title: string] {
  let t = $title | str trim
  if ($t | str starts-with $scoping_prefix) {
    $t | str replace $scoping_prefix "" | str trim
  } else {
    $t
  }
}

# The comment on a ticket a person settled in the needs-scoping looprail, for
# ANSWER, the state's answer: the route they picked, what it costs, and what
# the description they are agreeing to holds.
export def scope-answer-comment [answer: record] {
  sections $"**Settled:** ($answer.label) \(`($answer.id)`\)" $"The route, as it was offered: ($answer.description | default '' | str trim)" "A person picked it in the Needs Scoping looprail. The description holds the change, its tests, and what this route accepts."
}

# List the tickets of the columns COLUMNS that need scoping, and check out
# origin/main for the agents to read.
#
# A ticket is an open issue of this repo in one of the columns, by its Status on
# the Looprails: Roadmap project. Of Planned Next (Simple), only those whose
# title starts with [Needs Scoping] count; every other column counts whole.
# Fetches origin/main and checks it out on a detached HEAD in ROOT/planned-main,
# or moves the checkout an earlier run left there to it. Fails, changing
# nothing, when it is given no column or one it does not know. Prints
# {"items": [{"issue", "title", "column"}], "worktree": <the checkout's path>,
# "main_sha": <the commit it is at>}.
export def "main planned scope list" [
  ...columns: string # the columns to sweep: planned-next, backlog, needs-scoping, follow-up or community
  --root: string = ".worktrees" # the folder the checkout of origin/main is made in
] {
  if ($columns | is-empty) {
    error make --unspanned { msg: $"Give at least one column to sweep; use one of ($scope_statuses | columns | str join ', ')" }
  }
  for c in $columns { scope-status $c | ignore }
  let repo = ^gh repo view --json nameWithOwner | from json | get nameWithOwner
  let items = ^gh project item-list $project_number --owner $project_owner --format json --limit 5000 | from json | get items
  let open = ^gh issue list --state open --limit 5000 --json number | from json | each {|i| $i.number }
  let found = $columns | uniq | each {|c| scope-tickets $items $open $repo $c } | flatten | sort-by issue | uniq-by issue
  let path = add-detached-worktree ($root | path join $checkout_name)
  let sha = ^git -C $path rev-parse HEAD | str trim
  print --stderr $"($found | length) ticket\(s) in ($columns | str join ', '); origin/main is at ($sha)."
  { items: $found, worktree: $path, main_sha: $sha } | to json --raw
}

# Settle the ticket a person answered, from the run state.
#
# The state's answer is the route the person picked, with the ticket it belongs
# to. The ticket gets a comment that records the route and its cost, loses the
# [Needs Scoping] prefix from its title when it has it, and takes BODY as its
# description. It stays in its column, no label changes, and nothing is
# implemented. Prints {"issue": <the ticket>, "pick": {"issue", "answer",
# "label"}}, the pick the looprail keeps.
export def "main planned scope apply" [
  --body: string # the file holding the ticket's new description, from the recorder
] {
  let answer = lr-get-state answer | default null
  if not (($answer | describe) =~ '^record') {
    error make --unspanned { msg: "The state has no answer: this runs after the human step of needs-scoping.toml." }
  }
  let issue = $answer.issue?
  if not (($issue | describe) == "int") or $issue < 1 {
    error make --unspanned { msg: "The answer names no ticket: a person has not answered the question yet." }
  }
  let id = text-of ($answer.id? | default "")
  let label = text-of ($answer.label? | default "")
  if ($id | is-empty) or ($label | is-empty) {
    error make --unspanned { msg: $"The answer for #($issue) names no route." }
  }
  if ($body | is-empty) or not ($body | path exists) {
    error make --unspanned { msg: "--body takes the file the recorder wrote, and there is none at ($body)" }
  }
  let facts = issue-facts $issue
  let title = scope-title $facts.title
  if $title != $facts.title {
    ^gh issue edit $issue --title $title | ignore
    print --stderr $"#($issue) is titled ($title)."
  }
  ^gh issue edit $issue --body-file $body | ignore
  ^gh issue comment $issue --body (scope-answer-comment { id: $id, label: $label, description: ($answer.description? | default "") }) | ignore
  print --stderr $"#($issue) is settled: ($label)."
  { issue: $issue, pick: { issue: $issue, answer: $id, label: $label } } | to json --raw
}
