# The open tickets of the Planned Next (Simple) column of the Looprails:
# Roadmap project triaged, planned into waves and landed on main as one pull
# request, for .agents/looprails/planned-next-simple.toml and
# .agents/looprails/ticket-batch.toml.
use looprail_state_handlers.nu *
use followup.nu [project-status-issues project_owner project_number]
use scope.nu [text-of is-list shared-files]
use wave.nu [parse-waves]
use ticket.nu [ticket-of]
use pr.nu [body-for-base]
use worktree.nu [add-detached-worktree]

# Commands for triaging, planning and landing the Planned Next (Simple) tickets.
export def "main planned" [] { help main planned }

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

def refs [numbers: list] { $numbers | each {|n| $"#($n)" } | str join ", " }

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

# The hidden line that marks a comment of these looprails of the kind KIND, so
# a rerun finds it and does not comment again.
def marker [kind: string] { $"<!-- looprail planned-next-simple: ($kind) -->" }

# Whether COMMENTS, gh's JSON for an issue's comments, hold one marked KIND.
export def has-comment [comments: list, kind: string] {
  $comments | any {|c| ($c.body? | default "") | str contains (marker $kind) }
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
# CHECKOUT the planner reads, or none when no ticket is ready.
export def batch-items [ready: list, summary: string, root: string, checkout: string] {
  if ($ready | is-empty) { return [] }
  [{ tickets: ($ready | each {|r| $r.issue }), triage: $summary, worktrees_root: $root, checkout: $checkout }]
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
  ^gh issue view $number --json number,title,url,comments,projectItems | from json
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

# Apply the triage's verdicts from the run state, and keep the ready tickets.
#
# The state's tickets holds the listed tickets and its verdicts the triage's
# verdict on each. A needs-scoping ticket is retitled "[Needs Scoping]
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
  let outcome = triage-outcome (lr-get-state tickets | default []) (lr-get-state verdicts | default [])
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

# PLAN's waves as wave-tickets.toml takes them: commas between tickets and
# semicolons between waves, as in "16,17;19".
export def plan-waves [plan: list] {
  $plan | each {|w| $w.tickets | each {|t| $t.issue | into string } | str join "," } | str join ";"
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
# wave-tickets.toml takes them, such as 16,17;19>, "summary": <the plan as
# Markdown>, "problems": []}. When the plan breaks a rule, it prints
# {"waves": "", "summary": "", "problems": [<one line per problem>]} first,
# for the gate to record, and fails naming them.
export def "main planned check" [
  ...tickets: int # the ready tickets' issue numbers
  --summary: string = "" # how the planner grouped the tickets
] {
  let plan = lr-get-state plan | default []
  let problems = wave-plan-problems $tickets $plan
  if ($problems | is-not-empty) {
    print ({ waves: "", summary: "", problems: $problems } | to json --raw)
    error make --unspanned { msg: (["The plan is not valid:" ...($problems | each {|p| $"- ($p)" })] | str join "\n") }
  }
  let waves = plan-waves $plan
  parse-waves $waves | ignore
  let text = waves-markdown $plan $summary
  print --stderr $text
  { waves: $waves, summary: $text, problems: [] } | to json --raw
}

# The batch issue as the inputs file-issue.toml takes them, from TICKETS,
# [{"issue", "title", "area"}], PLAN, the checked waves, and SUMMARY, the
# planner's: a chore of the tickets' one area, else repo-quality, that asks no
# person about the open issues it overlaps, which the tickets always are.
export def umbrella-item [tickets: list, plan: list, summary: string] {
  let numbers = $tickets | each {|t| $t.issue }
  let areas = $tickets | each {|t| $t.area } | uniq
  let area = if ($areas | length) == 1 { $areas.0 } else { "repo-quality" }
  let files = $plan | each {|w| $w.tickets } | flatten
  let where = $tickets | each {|t|
    let named = $files | where issue == $t.issue | get --optional 0.files | default []
    $"- #($t.issue) ($t.title): ($named | each {|f| $'`($f)`' } | str join ', ')"
  } | str join "\n"
  let proposal = $plan | each {|w| $"($w.number). Wave ($w.number): (refs ($w.tickets | each {|t| $t.issue }))." } | str join "\n"
  let body = sections "## Summary" $"Implements the ($tickets | length) tickets of the ($simple_status) column below together: each on its own pull request into one shared branch, wave by wave, and the branch lands on main as one pull request that closes them all." $summary "## Why" "One branch and one pull request into main for the batch, instead of one each: the tickets land together, and main is merged in once." "## Where" $where "## Proposal" $"Each wave runs its tickets at the same time, as separate single-ticket runs into the shared branch, and starts once every ticket of the wave before it has landed there.\n\n($proposal)" "## Acceptance criteria" $"- Every ticket of (refs $numbers) lands on the shared branch through its own pull request.\n- The pull request into main closes this issue and every ticket above."
  { title: $"Planned Next \(Simple\) batch: (refs $numbers)", body: $body, area: $area, type: "chore", ask_on_duplicates: false }
}

# Turn the checked plan in the run state into the batch issue file-issue.toml
# files, once a person has answered run.
#
# Fails, filing nothing, unless ANSWER is run. Reads each ticket's title and
# area label from GitHub. Prints {"items": [{"title", "body", "area", "type",
# "ask_on_duplicates"}]}, the one batch issue.
export def "main planned umbrella" [
  answer: string # the person's answer to the plan, which must be run
  ...tickets: int # the ready tickets' issue numbers
  --summary: string = "" # how the planner grouped the tickets
] {
  if $answer != "run" {
    error make --unspanned { msg: $"The answer was \"($answer)\", not run: nothing is branched, filed or coded." }
  }
  let found = $tickets | each {|n|
    let t = ticket-of (^gh issue view $n --json number,title,labels,body,comments | from json) ".worktrees"
    { issue: $t.issue, title: $t.title, area: $t.area }
  }
  { items: [(umbrella-item $found (lr-get-state plan) $summary)] } | to json --raw
}

# BODY with a `Closes #<n>` line for each of ISSUES it does not close yet, a
# `Part of #<n>` among them swapped for one, so GitHub closes every one when
# the pull request merges into main.
export def closes-body [body: string, issues: list] {
  $issues | reduce --fold $body {|n, b| body-for-base $b $n main }
}

# Add a `Closes #<n>` line for each of ISSUES to the pull request URL's body.
#
# The lines go beside those it holds, so its merge into main closes every
# one. A body that closes them all already is left as it is. Prints {"body":
# <the new body>}.
export def "main planned closes" [
  url: string # the master pull request's URL
  ...issues: int # the tickets its merge must close
] {
  let body = ^gh pr view $url --json body | from json | get body | default ""
  let want = closes-body $body $issues
  if $want != $body {
    ^gh pr edit $url --body $want | ignore
    print --stderr $"($url) now closes (refs $issues)."
  }
  { body: $want } | to json --raw
}

# The comment on a ticket that landed on main in URL with the batch UMBRELLA.
export def done-comment [url: string, umbrella: int] {
  sections $"Landed on main in ($url), with the other tickets of #($umbrella)." (marker done)
}

# Tell each ticket where it landed and set it and the batch issue to Done.
#
# Fails, changing nothing, unless the pull request URL is merged. Comments on
# each of TICKETS with its link, once, and sets the Status of each ticket and
# of UMBRELLA on the Looprails: Roadmap project to Done. Safe to run again.
# Prints {"done": [<the tickets and the umbrella>]}.
export def "main planned done" [
  url: string # the merged master pull request's URL
  umbrella: int # the batch issue
  ...tickets: int # the tickets it landed
] {
  let state = ^gh pr view $url --json state | from json | get state
  if $state != "MERGED" {
    error make --unspanned { msg: $"($url) is ($state | str lowercase), not merged; no ticket is updated." }
  }
  for n in $tickets {
    let facts = issue-facts $n
    if not (has-comment $facts.comments done) {
      ^gh issue comment $n --body (done-comment $url $umbrella) | ignore
    }
    if (project-status $facts.projectItems) != $done_status { set-status $facts.url $done_status }
    print --stderr $"#($n) is Done."
  }
  let batch = issue-facts $umbrella
  if (project-status $batch.projectItems) != $done_status { set-status $batch.url $done_status }
  { done: ($tickets | append $umbrella) } | to json --raw
}
