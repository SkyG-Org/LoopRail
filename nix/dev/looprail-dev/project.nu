# The Status of issues on the Looprails: Roadmap project
# (https://github.com/orgs/SkyG-Org/projects/15), and the tickets that
# planned-next.toml triages and plans into waves.
use shared.nu *
use ticket.nu [issue-text]
use scope.nu [paths-overlap generated-problems is-list text-of]

# Commands for the Looprails: Roadmap project.
export def "main project" [] { help main project }

const project_org = "SkyG-Org"
const project_number = 15
const project_id = "PVT_kwDOFQMrd84BsrHG"
const status_field = "PVTSSF_lADOFQMrd84BsrHGzhq4JF8"

# Each Status the project has, with the id of its option.
export const statuses = {
  "Follow Up": "8f5ac150"
  "Needs Scoping": "078534ff"
  "Ready for Work": "f75ad846"
  "Planned Next (Simple)": "47fc9ee4"
  "Planned Next (Complex)": "f0edd8ed"
  "Done": "98236657"
}

# The Status an issue of each file-issue type is given when it is filed. The
# other types are given none.
export const type_statuses = {
  "follow-up": "Follow Up"
  "needs-scoping": "Needs Scoping"
}

# The Status each triage verdict puts a ticket in. A ticket already there
# stays put; any other is moved there with a comment that says why.
export const verdict_statuses = {
  simple: "Planned Next (Simple)"
  complex: "Planned Next (Complex)"
  "needs-scoping": "Needs Scoping"
  later: "Ready for Work"
}

# The Statuses planned-next reads its tickets from by default.
export const planned_statuses = ["Planned Next (Simple)" "Planned Next (Complex)"]

def fail [msg: string] { error make --unspanned { msg: $msg } }

# TEMPLATE with each @key@ replaced by the value of that key in VARS.
def fill [template: string, vars: record] {
  $vars | transpose key value | reduce --fold $template {|v, text| $text | str replace --all $"@($v.key)@" ($v.value | into string) }
}

def graphql [query: string] {
  let answer = ^gh api graphql -f $"query=($query)" | from json
  if ($answer | get --optional errors) != null { fail $"GitHub refused the query: ($answer.errors | to json --raw)" }
  $answer
}

def check-status [status: string] {
  if $status not-in ($statuses | columns) {
    fail $"The status \"($status)\" is not one of ($statuses | columns | str join ', ')."
  }
}

# Put issue NUMBER on the project when it is not on it, and give it STATUS.
# Prints {"issue", "status"}.
export def "main project set" [
  number: int # the issue's number
  status: string # a Status of the project, such as "Follow Up"
] {
  check-status $status
  let node = ^gh issue view $number --json id | from json | get id
  let added = graphql (fill 'mutation { addProjectV2ItemById(input: { projectId: "@project@", contentId: "@node@" }) { item { id } } }' { project: $project_id, node: $node })
  let item = $added.data.addProjectV2ItemById.item.id
  let option = $statuses | get $status
  graphql (fill 'mutation { updateProjectV2ItemFieldValue(input: { projectId: "@project@", itemId: "@item@", fieldId: "@field@", value: { singleSelectOptionId: "@option@" } }) { projectV2Item { id } } }' { project: $project_id, item: $item, field: $status_field, option: $option }) | ignore
  print --stderr $"Set #($number)'s project Status to ($status)."
  { issue: $number, status: $status } | to json --raw
}

# Give issue NUMBER the project Status its file-issue TYPE calls for:
# follow-up is Follow Up and needs-scoping is Needs Scoping. Any other type
# is left off the project's board. Prints {"issue", "status"}, the status ""
# when none was set.
export def "main project file" [
  number: int # the issue's number
  type: string # the file-issue type
] {
  if $type not-in ($type_statuses | columns) {
    print --stderr $"A ($type) issue gets no project Status."
    return ({ issue: $number, status: "" } | to json --raw)
  }
  main project set $number ($type_statuses | get $type)
}

# The open issues of this repository whose project Status is one of
# STATUSES, as [{"issue", "title", "status"}], from the answer pages of the
# items query.
export def status-items [pages: list, repo: string, statuses: list<string>] {
  $pages | each {|p| $p.data.organization.projectV2.items.nodes } | flatten
  | where {|n| ($n.content | get --optional number) != null }
  | where {|n| $n.content.state == "OPEN" and $n.content.repository.nameWithOwner == $repo }
  | where {|n| ($n | get --optional status.name) in $statuses }
  | each {|n| { issue: $n.content.number, title: $n.content.title, status: $n.status.name } }
  | sort-by issue
}

# The Statuses STATUSES names: each may hold several, separated by commas,
# and none at all is both Planned Next columns. Each must be a Status of the
# project.
export def read-statuses [statuses: list<string>] {
  let named = $statuses | each {|s| $s | split row "," } | flatten | str trim | where {|s| $s | is-not-empty } | uniq
  let named = if ($named | is-empty) { $planned_statuses } else { $named }
  for s in $named { check-status $s }
  $named
}

def item-pages [] {
  mut pages = []
  mut cursor = "null"
  loop {
    let query = fill '{ organization(login: "@org@") { projectV2(number: @number@) { items(first: 100, after: @cursor@) { pageInfo { hasNextPage endCursor } nodes { status: fieldValueByName(name: "Status") { ... on ProjectV2ItemFieldSingleSelectValue { name } } content { ... on Issue { number title state repository { nameWithOwner } } } } } } } }' { org: $project_org, number: $project_number, cursor: $cursor }
    let page = graphql $query
    $pages = $pages | append $page
    let info = $page.data.organization.projectV2.items.pageInfo
    if not $info.hasNextPage { break }
    $cursor = $'"($info.endCursor)"'
  }
  $pages
}

# The folder planned-next keeps its tickets and verdicts in: DIR when given,
# else planned-next in the run's folder, else .tmp/planned-next.
export def planned-dir [dir: string = ""] {
  if ($dir | is-not-empty) { return ($dir | path expand) }
  let run = $env.LOOPRAIL_CURRENT_RUN_DIR? | default ""
  if ($run | is-not-empty) { return ($run | path join planned-next) }
  root | path join .tmp planned-next
}

# Read every open issue whose project Status is one of STATUSES, for the
# triage agent.
#
# Each status argument may name several, separated by commas; with none, it
# reads Planned Next (Simple) and Planned Next (Complex). Writes each
# ticket's current Status and text to tickets/<n>.md and the list to
# tickets.json in the folder (--dir, else the run's own), clearing any
# earlier verdicts and waves. Prints {"dir", "count", "items": [{"issue",
# "title", "status"}]}.
export def "main project read" [
  ...statuses: string # the Statuses to read; none reads both Planned Next ones
  --dir: string = "" # the folder to write in; empty uses the run's own
] {
  let statuses = read-statuses $statuses
  let repo = ^gh repo view --json nameWithOwner | from json | get nameWithOwner
  let items = status-items (item-pages) $repo $statuses
  let dir = planned-dir $dir
  rm --recursive --force $dir
  mkdir ($dir | path join tickets)
  for i in $items {
    let found = ^gh issue view $i.issue --json number,title,body,comments | from json
    $"Project Status: ($i.status)\n\n(issue-text $found)" | save --force ($dir | path join tickets $"($i.issue).md")
  }
  $items | to json --raw | save --force ($dir | path join tickets.json)
  print --stderr $"($items | length) open issue\(s\) have the Status ($statuses | str join ' or ')."
  { dir: $dir, count: ($items | length), items: $items } | to json --raw
}

# Run BODY; when it fails, write what is wrong to NAME in DIR for the agent's next
# turn and fail the same way, and when it passes remove NAME.
def with-failure [dir: path, name: string, body: closure] {
  let file = $dir | path join $name
  let out = try { do $body } catch {|e|
    mkdir $dir
    $e.msg | save --raw --force $file
    error make --unspanned { msg: $e.msg }
  }
  rm --force $file
  $out
}

def load-json [file: path, what: string] {
  if not ($file | path exists) { fail $"($file) is missing: ($what)." }
  try { open --raw $file | from json } catch {|e| fail $"($file) is not valid JSON: ($e.msg)" }
}

# What is wrong with VERDICTS, the triage agent's answer, for the TICKETS
# read, each {"issue", "status"}: each ticket needs exactly one verdict, and
# every verdict but `simple` needs the reason it gives, as does a `simple`
# one that moves the ticket.
export def verdict-problems [verdicts: any, tickets: list] {
  let list = $verdicts | get --optional tickets | default []
  if ($list | describe) !~ '^(list|table)' { return ["`tickets` must be a list."] }
  let known = $verdict_statuses | columns
  let read = $tickets | get --optional issue | default []
  let per = $list | each {|v|
    let n = $v | get --optional issue
    let verdict = $v | get --optional verdict
    let reason = $v | get --optional reason | default "" | into string | str trim
    let current = $tickets | where {|t| $t.issue == $n } | get --optional 0.status
    let moves = $verdict in $known and $current != ($verdict_statuses | get $verdict)
    [
      ...(if $n == null or $n not-in $read { [$"#($n | default '?') is not one of the tickets read."] } else { [] })
      ...(if $verdict not-in $known { [$"#($n | default '?') has the verdict \"($verdict | default '')\", not one of ($known | str join ', ')."] } else { [] })
      ...(if $verdict in $known and $verdict != "simple" and ($reason | is-empty) { [$"#($n | default '?') is ($verdict) and needs a reason."] } else { [] })
      ...(if $verdict == "simple" and $moves and ($reason | is-empty) { [$"#($n | default '?') is simple and moves from ($current | default 'no Status') to ($verdict_statuses.simple), so it needs a reason."] } else { [] })
    ]
  } | flatten
  let given = $list | each {|v| $v | get --optional issue } | where {|n| $n != null }
  let missing = $read | where {|n| $n not-in $given } | each {|n| $"#($n) has no verdict." }
  let twice = $given | uniq --repeated | each {|n| $"#($n) has more than one verdict." }
  [...$per ...$missing ...$twice]
}

# The simple tickets, the complex ones and the moves, from the verdicts in
# DIR. A ticket whose verdict's Status is not its current one moves there,
# with a comment that says where and why; one already there is not moved.
# With no ticket read, all three are empty. A ticket with a problem fails.
export def verdict-plan [dir: path] {
  let tickets = load-json ($dir | path join tickets.json) "read did not run"
  if ($tickets | is-empty) { return { simple: [], complex: [], moves: [] } }
  let verdicts = load-json ($dir | path join verdicts.json) "the triage agent did not write its verdicts"
  let problems = verdict-problems $verdicts $tickets
  if ($problems | is-not-empty) {
    fail ([$"The verdicts are not valid:" ...($problems | each {|p| $"- ($p)" })] | str join "\n")
  }
  let list = $verdicts.tickets | sort-by issue
  let moves = $list | each {|v|
    let from = $tickets | where issue == $v.issue | get --optional 0.status
    let to = $verdict_statuses | get $v.verdict
    if $from == $to { [] } else {
      let was = if $from == null { "" } else { $" from ($from)" }
      [{ issue: $v.issue, status: $to, comment: $"The planned-next looprail moved this issue($was) to ($to).\n\n($v.reason | into string | str trim)" }]
    }
  } | flatten
  {
    simple: ($list | where verdict == "simple" | get issue)
    complex: ($list | where verdict == "complex" | get issue)
    moves: $moves
  }
}

# Check the triage agent's verdicts.json against tickets.json and print what
# to do with each ticket.
#
# Prints {"simple_count", "moves": [{"issue", "status", "comment"}],
# "complex": [{"issue", "worktrees_root"}]}: how many tickets are to be
# planned into waves, the tickets whose Status changes, with the comment that
# says where they move and why, and the complex tickets, one item each for
# single-ticket-wave. A set of verdicts with a problem fails the step, so the
# agent is sent back with what is wrong.
export def "main project verdicts" [
  worktrees_root: string = ".worktrees" # the folder the worktrees live in
  --dir: string = "" # the folder read wrote in; empty uses the run's own
] {
  let dir = planned-dir $dir
  let plan = with-failure $dir verdicts.failure { verdict-plan $dir }
  let complex = $plan.complex | each {|n| { issue: $n, worktrees_root: $worktrees_root } }
  { simple_count: ($plan.simple | length), moves: $plan.moves, complex: $complex } | to json --raw
}

# What is wrong with PLAN, the planner's waves.json, for the SIMPLE tickets:
# every ticket is in exactly one wave, names its files as a list of paths,
# none of them generated, and no two tickets of a wave have files in common.
export def wave-problems [plan: any, simple: list<int>] {
  let waves = $plan | get --optional waves | default []
  if ($waves | describe) !~ '^(list|table)' or (($waves | is-empty) and ($simple | is-not-empty)) { return ["`waves` must be a non-empty list."] }
  let entries = $waves | enumerate | each {|w|
    $w.item | get --optional tickets | default [] | each {|t|
      let raw = $t | get --optional files | default []
      let ok = (is-list $raw) and ($raw | all {|f| text-of $f | is-not-empty })
      { wave: ($w.index + 1), issue: ($t | get --optional issue), raw: $raw, ok: $ok, files: (if $ok { $raw } else { [] }) }
    }
  } | flatten
  let unknown = $entries | where {|e| $e.issue == null or $e.issue not-in $simple } | each {|e| $"Wave ($e.wave) holds #($e.issue | default '?'), which is not a simple ticket." }
  let nofiles = $entries | where {|e| $e.ok and ($e.files | is-empty) } | each {|e| $"#($e.issue | default '?') names no files." }
  let badfiles = $entries | where {|e| not $e.ok } | each {|e| $"#($e.issue | default '?') must name its files as a list of paths." }
  let generated = $entries | each {|e| generated-problems $e.files $"#($e.issue | default '?')" } | flatten
  let missing = $simple | where {|n| $n not-in ($entries | get issue) } | each {|n| $"#($n) is in no wave." }
  let twice = $entries | get issue | uniq --repeated | each {|n| $"#($n) is in more than one wave." }
  let empty = $waves | enumerate | where {|w| ($w.item | get --optional tickets | default []) | is-empty } | each {|w| $"Wave ($w.index + 1) has no tickets." }
  let clash = $entries | group-by wave | items {|wave, es|
    $es | enumerate | each {|x|
      $es | skip ($x.index + 1) | each {|y|
        let shared = $x.item.files | where {|f| $y.files | any {|g| paths-overlap $f $g } }
        if ($shared | is-empty) { [] } else { [$"Wave ($wave): #($x.item.issue) and #($y.issue) both touch ($shared | str join ', ')."] }
      } | flatten
    } | flatten
  } | flatten
  [...$unknown ...$nofiles ...$badfiles ...$generated ...$missing ...$twice ...$empty ...$clash]
}

# Check the planner's waves.json and print it as the waves string
# wave-tickets takes.
#
# Prints {"items": [{"waves", "worktrees_root"}]}: one item, or none when no
# ticket is simple. A plan with a problem fails the step, so the planner is
# sent back with what is wrong.
export def "main project waves" [
  worktrees_root: string = ".worktrees" # the folder the worktrees live in
  --dir: string = "" # the folder read wrote in; empty uses the run's own
] {
  let dir = planned-dir $dir
  let simple = (verdict-plan $dir).simple
  if ($simple | is-empty) {
    print --stderr "No ticket is simple, so there are no waves."
    return ({ items: [] } | to json --raw)
  }
  let plan = with-failure $dir waves.failure {
    let plan = load-json ($dir | path join waves.json) "the planner did not write the waves"
    let problems = wave-problems $plan $simple
    if ($problems | is-not-empty) {
      fail ([$"The waves are not valid:" ...($problems | each {|p| $"- ($p)" })] | str join "\n")
    }
    $plan
  }
  let waves = $plan.waves | each {|w| $w.tickets | get issue | sort | str join "," } | str join ";"
  print --stderr $"Waves: ($waves)"
  { items: [{ waves: $waves, worktrees_root: $worktrees_root }] } | to json --raw
}

# Move issue NUMBER to the project Status STATUS and comment why.
#
# Prints {"issue", "status"}.
export def "main project move" [
  number: int # the issue's number
  status: string # the Status to move it to
  comment: string # the comment that says why, posted on the issue
] {
  if ($comment | str trim | is-empty) { fail "Give the comment that says why the issue moves." }
  let moved = main project set $number $status
  ^gh issue comment $number --body $comment | ignore
  $moved
}
