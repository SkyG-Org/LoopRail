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

# The Status a triage verdict moves a ticket to. `ready` stays where it is.
export const verdict_statuses = {
  "needs-scoping": "Needs Scoping"
  complex: "Planned Next (Complex)"
}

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

# The open issues of this repository whose project Status is STATUS, as
# [{"issue", "title"}], from the answer pages of the items query.
export def status-items [pages: list, repo: string, status: string] {
  $pages | each {|p| $p.data.organization.projectV2.items.nodes } | flatten
  | where {|n| ($n.content | get --optional number) != null }
  | where {|n| $n.content.state == "OPEN" and $n.content.repository.nameWithOwner == $repo }
  | where {|n| ($n | get --optional status.name) == $status }
  | each {|n| { issue: $n.content.number, title: $n.content.title } }
  | sort-by issue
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

# Read every open issue whose project Status is STATUS, for the triage agent.
#
# Writes each ticket's text to tickets/<n>.md and the list to tickets.json in
# the folder (--dir, else the run's own), clearing any earlier verdicts and
# waves. Prints {"dir", "count", "items": [{"issue", "title"}]}.
export def "main project read" [
  status: string = "Planned Next (Simple)" # the Status to read
  --dir: string = "" # the folder to write in; empty uses the run's own
] {
  check-status $status
  let repo = ^gh repo view --json nameWithOwner | from json | get nameWithOwner
  let items = status-items (item-pages) $repo $status
  let dir = planned-dir $dir
  rm --recursive --force $dir
  mkdir ($dir | path join tickets)
  for i in $items {
    let found = ^gh issue view $i.issue --json number,title,body,comments | from json
    issue-text $found | save --force ($dir | path join tickets $"($i.issue).md")
  }
  $items | to json --raw | save --force ($dir | path join tickets.json)
  print --stderr $"($items | length) open issue\(s\) have the Status ($status)."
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
# read: each ticket needs exactly one verdict, and one that is not `ready`
# needs the reason it gives.
export def verdict-problems [verdicts: any, tickets: list<int>] {
  let list = $verdicts | get --optional tickets | default []
  if ($list | describe) !~ '^(list|table)' { return ["`tickets` must be a list."] }
  let known = ["ready" "needs-scoping" "complex"]
  let per = $list | each {|v|
    let n = $v | get --optional issue
    let verdict = $v | get --optional verdict
    let reason = $v | get --optional reason | default "" | into string | str trim
    [
      ...(if $n == null or $n not-in $tickets { [$"#($n | default '?') is not one of the tickets read."] } else { [] })
      ...(if $verdict not-in $known { [$"#($n | default '?') has the verdict \"($verdict | default '')\", not one of ($known | str join ', ')."] } else { [] })
      ...(if $verdict in ["needs-scoping" "complex"] and ($reason | is-empty) { [$"#($n | default '?') is ($verdict) and needs a reason."] } else { [] })
    ]
  } | flatten
  let given = $list | each {|v| $v | get --optional issue } | where {|n| $n != null }
  let missing = $tickets | where {|n| $n not-in $given } | each {|n| $"#($n) has no verdict." }
  let twice = $given | uniq --repeated | each {|n| $"#($n) has more than one verdict." }
  [...$per ...$missing ...$twice]
}

# The tickets that are ready and the moves of the others, from the verdicts in
# DIR. With no ticket read, both are empty. A ticket with a problem fails.
export def verdict-plan [dir: path] {
  let tickets = load-json ($dir | path join tickets.json) "read did not run" | get --optional issue | default []
  if ($tickets | is-empty) { return { ready: [], moves: [] } }
  let verdicts = load-json ($dir | path join verdicts.json) "the triage agent did not write its verdicts"
  let problems = verdict-problems $verdicts $tickets
  if ($problems | is-not-empty) {
    fail ([$"The verdicts are not valid:" ...($problems | each {|p| $"- ($p)" })] | str join "\n")
  }
  let list = $verdicts.tickets
  let ready = $list | where verdict == "ready" | get issue | sort
  let moves = $list | where verdict != "ready" | sort-by issue | each {|v|
    let status = $verdict_statuses | get $v.verdict
    let why = if $v.verdict == "complex" { "too complex or too wide in scope for the automatic waves" } else { "not ready to be worked on as it is" }
    { issue: $v.issue, status: $status, comment: $"Moved to ($status) by the planned-next looprail: ($why).\n\n($v.reason | str trim)" }
  }
  { ready: $ready, moves: $moves }
}

# Check the triage agent's verdicts.json against tickets.json and print what
# to do with each ticket.
#
# Prints {"ready_count", "moves": [{"issue", "status", "comment"}]}: how many
# tickets are to be planned into waves, and the tickets to move to Needs
# Scoping or Planned Next (Complex) with the comment that says why. A set of
# verdicts with a problem fails the step, so the agent is sent back with what
# is wrong.
export def "main project verdicts" [
  --dir: string = "" # the folder read wrote in; empty uses the run's own
] {
  let dir = planned-dir $dir
  let plan = with-failure $dir verdicts.failure { verdict-plan $dir }
  { ready_count: ($plan.ready | length), moves: $plan.moves } | to json --raw
}

# What is wrong with PLAN, the planner's waves.json, for the READY tickets:
# every ticket is in exactly one wave, names its files as a list of paths,
# none of them generated, and no two tickets of a wave have files in common.
export def wave-problems [plan: any, ready: list<int>] {
  let waves = $plan | get --optional waves | default []
  if ($waves | describe) !~ '^(list|table)' or (($waves | is-empty) and ($ready | is-not-empty)) { return ["`waves` must be a non-empty list."] }
  let entries = $waves | enumerate | each {|w|
    $w.item | get --optional tickets | default [] | each {|t|
      let raw = $t | get --optional files | default []
      let ok = (is-list $raw) and ($raw | all {|f| text-of $f | is-not-empty })
      { wave: ($w.index + 1), issue: ($t | get --optional issue), raw: $raw, ok: $ok, files: (if $ok { $raw } else { [] }) }
    }
  } | flatten
  let unknown = $entries | where {|e| $e.issue == null or $e.issue not-in $ready } | each {|e| $"Wave ($e.wave) holds #($e.issue | default '?'), which is not a ready ticket." }
  let nofiles = $entries | where {|e| $e.ok and ($e.files | is-empty) } | each {|e| $"#($e.issue | default '?') names no files." }
  let badfiles = $entries | where {|e| not $e.ok } | each {|e| $"#($e.issue | default '?') must name its files as a list of paths." }
  let generated = $entries | each {|e| generated-problems $e.files $"#($e.issue | default '?')" } | flatten
  let missing = $ready | where {|n| $n not-in ($entries | get issue) } | each {|n| $"#($n) is in no wave." }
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
# ticket is ready. A plan with a problem fails the step, so the planner is
# sent back with what is wrong.
export def "main project waves" [
  worktrees_root: string = ".worktrees" # the folder the worktrees live in
  --dir: string = "" # the folder read wrote in; empty uses the run's own
] {
  let dir = planned-dir $dir
  let ready = (verdict-plan $dir).ready
  if ($ready | is-empty) {
    print --stderr "No ticket is ready, so there are no waves."
    return ({ items: [] } | to json --raw)
  }
  let plan = with-failure $dir waves.failure {
    let plan = load-json ($dir | path join waves.json) "the planner did not write the waves"
    let problems = wave-problems $plan $ready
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
