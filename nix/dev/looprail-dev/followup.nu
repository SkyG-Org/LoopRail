# The open follow-up issues of the Looprails: Roadmap project merged into
# fewer, grouped issues, for .agents/looprails/merge-followups.toml.
use looprail_state_handlers.nu *
use shared.nu [root]
use ticket.nu [areas]
use scope.nu [text-of is-list]
use worktree.nu [add-detached-worktree]

# Commands for merging the open follow-up issues into grouped ones.
export def "main followup" [] { help main followup }

# The Looprails: Roadmap project (https://github.com/orgs/SkyG-Org/projects/15).
const project_owner = "SkyG-Org"
const project_number = 15
const followup_status = "Follow Up"

# The label every issue the follow-ups were merged into gets.
export const merged_label = "merged-followup"

# The folder, under the worktrees folder, of the checkout of origin/main the
# findings are verified against.
const checkout_name = "followups-main"

# The open issues of REPO whose project Status is Follow Up, as [{"issue",
# "title"}] sorted by number. ITEMS is gh's JSON for the project's items, and
# OPEN the numbers of the repo's open issues.
export def followup-issues [items: list, open: list, repo: string] {
  $items | where {|i|
    let c = $i.content? | default {}
    let from = $c.repository? | default "" | str lowercase
    $i.status? == $followup_status and $c.type? == "Issue" and $from == ($repo | str lowercase) and $c.number? in $open
  } | each {|i| { issue: $i.content.number, title: $i.content.title } } | sort-by issue
}

# List the open follow-ups on the Looprails: Roadmap project, and check out
# origin/main to verify them against.
#
# A follow-up is an open issue of this repo whose project Status is Follow Up.
# Fetches origin/main and checks it out on a detached HEAD in
# ROOT/followups-main, or moves the checkout an earlier run left there to it.
# Prints {"items": [{"issue", "title"}], "worktree": <the checkout's path>,
# "main_sha": <the commit it is at>}.
export def "main followup list" [
  root: string = ".worktrees" # the folder the checkout of origin/main is made in
] {
  let repo = ^gh repo view --json nameWithOwner | from json | get nameWithOwner
  let items = ^gh project item-list $project_number --owner $project_owner --format json --limit 5000 | from json | get items
  let open = ^gh issue list --state open --limit 5000 --json number | from json | each {|i| $i.number }
  let found = followup-issues $items $open $repo
  let path = add-detached-worktree ($root | path join $checkout_name)
  let sha = ^git -C $path rev-parse HEAD | str trim
  print --stderr $"($found | length) open follow-up\(s\); origin/main is at ($sha)."
  { items: $found, worktree: $path, main_sha: $sha } | to json --raw
}

# A finding as one line that names it: its issue and its text.
def finding-id [f: record] { $"#($f.issue): (text-of ($f | get --optional finding))" }

# The issues the findings of FINDINGS come from, sorted, each once.
def issues-of [findings: list] { $findings | each {|f| $f.issue } | uniq | sort }

def refs [numbers: list] { $numbers | each {|n| $"#($n)" } | str join ", " }

def sections [...parts: string] {
  $parts | where {|p| $p | is-not-empty } | str join "\n\n"
}

# Everything wrong with GROUPS, the grouper's, against FINDINGS, empty when
# they are valid: each group has a key, a title, a summary, an area
# file-issue.toml takes and findings, each one of FINDINGS, no two groups
# share a key, and every finding is in exactly one group.
export def group-problems [findings: list, groups: list] {
  let ids = $findings | each {|f| finding-id $f } | uniq
  mut problems = []
  for g in ($groups | enumerate) {
    let key = text-of ($g.item | get --optional key)
    let where = if ($key | is-empty) { $"group ($g.index + 1)" } else { $"group ($key)" }
    for f in [key title summary] {
      if (text-of ($g.item | get --optional $f) | is-empty) { $problems ++= [$"($where) has no ($f)"] }
    }
    let area = text-of ($g.item | get --optional area)
    if $area not-in $areas {
      $problems ++= [$"($where) has the area \"($area)\"; use one of ($areas | str join ', ')"]
    }
    let listed = $g.item | get --optional findings
    if not (is-list $listed) or ($listed | is-empty) {
      $problems ++= [$"($where) has no findings"]
    } else {
      for f in $listed {
        let id = finding-id $f
        if $id not-in $ids {
          $problems ++= [$"($where) lists \"($id)\", which is not in findings; copy the issue and the finding exactly as findings holds them"]
        }
      }
    }
  }
  let keys = $groups | each {|g| text-of ($g | get --optional key) } | where {|k| $k | is-not-empty }
  for k in ($keys | uniq --count | where count > 1) {
    $problems ++= [$"($k.count) groups have the key \"($k.value)\"; keys must be unique"]
  }
  for id in $ids {
    let holders = $groups | where {|g|
      let listed = $g | get --optional findings
      (is-list $listed) and ($listed | any {|f| (finding-id $f) == $id })
    } | each {|g| text-of ($g | get --optional key) }
    if ($holders | is-empty) {
      $problems ++= [$"\"($id)\" is in no group; put every finding in exactly one"]
    } else if ($holders | length) > 1 {
      $problems ++= [$"\"($id)\" is in more than one group, ($holders | str join ', '); put every finding in exactly one"]
    }
  }
  $problems
}

# The issues whose every finding was dropped: in DROPPED and not in FINDINGS.
export def obsolete-issues [findings: list, dropped: list] {
  let kept = issues-of $findings
  issues-of $dropped | where {|n| $n not-in $kept }
}

# The dropped findings of issue ISSUE, one list line each with its reason.
def dropped-lines [dropped: list, issue: int, indent: string = ""] {
  $dropped | where issue == $issue | each {|d| $"($indent)- ($d.finding): ($d.reason)" }
}

# Each issue of ISSUES, a list line, with the findings DROPPED holds for it
# under it.
def obsolete-list [dropped: list, issues: list] {
  $issues | each {|n| [$"- #($n)" ...(dropped-lines $dropped $n "  ")] } | flatten | str join "\n"
}

# The plan as Markdown: each group with the issues it merges and its
# findings, then the issues whose findings were all dropped, which are closed
# as obsolete.
export def plan-summary [findings: list, dropped: list, groups: list, sha: string] {
  let obsolete = obsolete-issues $findings $dropped
  let head = $"Verified against origin/main at ($sha). ($groups | length) group\(s\) merge the (issues-of $findings | length) follow-up\(s\) that still apply; ($obsolete | length) follow-up\(s\) whose findings no longer apply are closed as obsolete."
  let parts = $groups | each {|g|
    let lines = $g.findings | each {|f| $"- #($f.issue): ($f.finding)" } | str join "\n"
    sections $"## ($g.title)" $"Key `($g.key)`, area ($g.area). Merges (refs (issues-of $g.findings))." $g.summary $lines
  }
  let closed = if ($obsolete | is-empty) { [] } else { ["## Closed as obsolete" (obsolete-list $dropped $obsolete)] }
  sections "# Merge follow-ups" $head ...$parts ...$closed
}

# Check the grouper's groups in the run state against its findings, for the
# gate of merge-followups.
#
# Every finding must be in exactly one group, the keys unique and every area
# one file-issue.toml takes. Prints {"summary": <the plan as Markdown>,
# "problems": []}. When the groups break a rule, it prints {"summary": "",
# "problems": [<one line per problem>]} first, for the gate to record, and
# fails naming them.
export def "main followup check" [
  --sha: string = "" # the origin/main commit the findings were verified against
] {
  let findings = lr-get-state findings
  let groups = lr-get-state groups
  let problems = group-problems $findings $groups
  if ($problems | is-not-empty) {
    print ({ summary: "", problems: $problems } | to json --raw)
    error make --unspanned { msg: (["The groups are not valid:" ...($problems | each {|p| $"- ($p)" })] | str join "\n") }
  }
  let text = plan-summary $findings (lr-get-state dropped) $groups $sha
  print --stderr $text
  { summary: $text, problems: [] } | to json --raw
}

# GROUP as the inputs file-issue.toml takes, with its key: a needs-scoping
# issue that asks no person about the open issues it overlaps. FINDINGS gives
# each finding its evidence, SHA is the origin/main commit they were verified
# against and REPO_URL the repo's link, which the source issues' links start
# with.
export def group-item [group: record, findings: list, sha: string, repo_url: string] {
  let full = $group.findings | each {|f|
    $findings | where {|x| (finding-id $x) == (finding-id $f) } | get --optional 0 | default ($f | insert evidence "")
  }
  let sources = issues-of $group.findings
  let where = $full | each {|f| text-of $f.evidence } | where {|e| $e | is-not-empty } | uniq | each {|e| $"- ($e)" } | str join "\n"
  let listed = $full | each {|f| $"- ($f.finding) \([#($f.issue)]\(($repo_url)/issues/($f.issue)\)\)" } | str join "\n"
  let why = $"Merges the follow-ups (refs $sources), which reviews left and which still apply on origin/main at ($sha). They can be done together in one pass, and one pull request, instead of one each."
  {
    key: $group.key
    title: $group.title
    area: $group.area
    type: "needs-scoping"
    ask_on_duplicates: false
    body: (sections "## Summary" $group.summary "## Why" $why "## Where" (if ($where | is-empty) { "See the findings." } else { $where }) "## Findings" $listed "## Proposal" "Not scoped yet.")
  }
}

# Turn each group in the run state into the inputs file-issue.toml takes,
# once a person has answered file, and empty the state's filed, filed_urls
# and filed_related.
#
# Fails, filing nothing, unless ANSWER is file. Each group becomes a
# needs-scoping issue with ask_on_duplicates false, whose body holds the
# Summary, Why and Where sections, the findings with links to the issues they
# came from, and a Proposal that says it is not scoped yet. The items keep
# the groups' order, which the numbers, links and related issues
# file-issue.toml appends to filed, filed_urls and filed_related follow. Prints {"items": [{"key", "title", "body", "area", "type",
# "ask_on_duplicates"}]}.
export def "main followup items" [
  answer: string # the person's answer to the plan, which must be file
  --sha: string = "" # the origin/main commit the findings were verified against
] {
  if $answer != "file" {
    error make --unspanned { msg: $"The answer was \"($answer)\", not file: nothing is filed or closed." }
  }
  let groups = lr-get-state groups
  let findings = lr-get-state findings
  let repo_url = ^gh repo view --json url | from json | get url
  for name in [filed filed_urls filed_related] { lr-set-state $name "[]" }
  { items: ($groups | each {|g| group-item $g $findings $sha $repo_url }) } | to json --raw
}

# Each group of GROUPS with the entry of FILED at its place, as [{"group",
# "filed"}]: file-issue.toml files the items in the groups' order. Fails,
# naming WHAT, unless there is one entry per group, and an entry that holds a
# key holds its group's.
export def filed-groups [groups: list, filed: list, what: string] {
  if ($filed | length) != ($groups | length) {
    error make --unspanned { msg: $"There are ($groups | length) group\(s\), but ($filed | length) issue\(s\) were filed; ($what)." }
  }
  let pairs = $groups | zip $filed | each {|p| { group: $p.0, filed: $p.1 } }
  for p in $pairs {
    let key = if ($p.filed | describe | str starts-with record) { $p.filed | get --optional key } else { null }
    if $key != null and $key != $p.group.key {
      error make --unspanned { msg: $"The issue filed for the group ($p.group.key) is the one of ($key); ($what)." }
    }
  }
  $pairs
}

# The new issues the findings of each source issue went into, as [{"issue",
# "into": [<numbers>]}] sorted by issue, from GROUPS and NUMBERS, the issues
# filed for them in their order. Fails unless each group has its number.
export def merged-into [groups: list, numbers: list] {
  let pairs = filed-groups $groups $numbers "nothing is closed" | each {|p|
    issues-of $p.group.findings | each {|n| { issue: $n, into: $p.filed } }
  } | flatten
  issues-of $pairs | each {|n| { issue: $n, into: ($pairs | where issue == $n | each {|p| $p.into } | uniq | sort) } }
}

# Makes the merged-followup label when the repo lacks it.
def ensure-label [] {
  let has = {|| ^gh label list --limit 1000 --json name | from json | any {|l| $l.name == $merged_label } }
  if (do $has) { return }
  let made = ^gh label create $merged_label --description "An issue several follow-ups were merged into" --color c5def5 | complete
  if $made.exit_code != 0 and not (do $has) {
    error make --unspanned { msg: $"Could not make the label ($merged_label): ($made.stderr | str trim)" }
  }
}

# Closes issue NUMBER with COMMENT for REASON, unless it is closed already.
def close-issue [number: int, comment: string, reason: string] {
  let state = ^gh issue view $number --json state | from json | get state
  if $state != "OPEN" {
    print --stderr $"#($number) is closed already; skipped."
    return
  }
  ^gh issue close $number --reason $reason --comment $comment | ignore
  print --stderr $"Closed #($number) as ($reason)."
}

# The comment on an issue whose findings all no longer apply on SHA.
export def obsolete-comment [dropped: list, issue: int, sha: string] {
  [$"Verified obsolete on main@($sha)." "" ...(dropped-lines $dropped $issue)] | str join "\n"
}

# Label the new issues and close the follow-ups they merge, and those found
# obsolete, from the run state.
#
# The state's filed holds the number of the issue filed for each group, in
# the groups' order. Makes the merged-followup label when the repo lacks it
# and adds it to every one. Each source issue with findings that still apply
# is commented "Merged into #N", naming every new issue its findings went
# into, and closed as not planned. Each issue whose findings were all dropped
# is commented "Verified obsolete on main@<sha>" with the dropped findings
# and their reasons, and closed as completed. Safe to run again: it skips the
# issues closed already and the labels already there. Fails, closing
# nothing, unless one issue was filed per group. Prints {"closed": <the
# follow-ups closed, now or by an earlier attempt>}.
export def "main followup close" [
  --sha: string = "" # the origin/main commit the findings were verified against
] {
  let dropped = lr-get-state dropped
  let filed = lr-get-state filed | default []
  let merged = merged-into (lr-get-state groups) $filed
  let obsolete = obsolete-issues (lr-get-state findings) $dropped
  if ($filed | is-not-empty) { ensure-label }
  for n in ($filed | uniq) {
    let labels = ^gh issue view $n --json labels | from json | get labels | each {|l| $l.name }
    if $merged_label not-in $labels { ^gh issue edit $n --add-label $merged_label | ignore }
  }
  for m in $merged { close-issue $m.issue $"Merged into (refs $m.into)." "not planned" }
  for n in $obsolete { close-issue $n (obsolete-comment $dropped $n $sha) completed }
  { closed: (($merged | length) + ($obsolete | length)) } | to json --raw
}

# The lines of RELATED, a new issue's overlapping open issues as
# file-issue.toml lists them, that do not name one of SOURCES first: the
# follow-ups merged in this run, which are open while it files and always
# overlap.
export def filter-related [related: string, sources: list] {
  $related | lines | where {|l| $l | str trim | is-not-empty } | where {|l|
    let n = $l | parse --regex '(?:#|/issues/)(?<n>[0-9]+)' | get --optional 0.n
    $n == null or ($n | into int) not-in $sources
  }
}

def cell [text: string] { $text | str replace --all "|" "\\|" | str replace --all "\n" " " }

# The report as Markdown: the origin/main commit, each new issue with the
# follow-ups merged into it, the follow-ups closed as obsolete with why, and
# each new issue's potential duplicates, the follow-ups of this run left out.
# FILED holds file-issue.toml's outputs for each group, in the groups' order:
# its number, url and related, and the item's key when it has one.
export def report-markdown [findings: list, dropped: list, groups: list, filed: list, sha: string] {
  let obsolete = obsolete-issues $findings $dropped
  let sources = (issues-of $findings) ++ (issues-of $dropped) | uniq
  let rows = filed-groups $groups $filed "the report cannot match them" | each {|p|
    let f = $p.filed
    { number: $f.number, url: $f.url, title: $p.group.title, merges: (issues-of $p.group.findings), related: (text-of ($f | get --optional related)) }
  }
  let table = if ($rows | is-empty) { "No issue was filed." } else {
    ["| New issue | Title | Merges |" "| --- | --- | --- |" ...($rows | each {|r| $"| [#($r.number)]\(($r.url)\) | (cell $r.title) | (refs $r.merges) |" })] | str join "\n"
  }
  let duplicates = $rows | each {|r|
    let lines = filter-related $r.related $sources
    if ($lines | is-not-empty) { sections $"### [#($r.number)]\(($r.url)\) ($r.title)" ($lines | str join "\n") }
  } | compact
  sections "# merge-followups report" $"Verified against origin/main at `($sha)`." "## Filed" $table "## Closed as obsolete" (if ($obsolete | is-empty) { "None." } else { obsolete-list $dropped $obsolete }) "## Potential duplicates" "The open issues each new issue overlaps, as file-issue.toml found them, with the follow-ups this run merged left out." (if ($duplicates | is-empty) { "None." } else { $duplicates | str join "\n\n" })
}

# Write the report of the run to .tmp/merge-followups/<UTC timestamp>.md.
#
# The report, from the run state, holds the origin/main commit, a table of
# each new issue with the follow-ups merged into it, the follow-ups closed as
# obsolete with why, and the potential duplicates: each new issue's related
# issues from file-issue.toml, with this run's follow-ups left out. The
# state's filed, filed_urls and filed_related hold the number, link and
# related issues of the issue file-issue.toml filed for each group, in the
# groups' order. Fails unless they have one entry per group. Prints the
# report on stderr and {"file": <its path>, "filed": <how many issues were
# filed>}.
export def "main followup report" [
  --sha: string = "" # the origin/main commit the findings were verified against
] {
  let numbers = lr-get-state filed | default []
  let urls = lr-get-state filed_urls | default []
  let related = lr-get-state filed_related | default []
  if ($urls | length) != ($numbers | length) or ($related | length) != ($numbers | length) {
    error make --unspanned { msg: $"The state holds ($numbers | length) filed number\(s\), ($urls | length) link\(s\) and ($related | length) related list\(s\); the report cannot match them." }
  }
  let filed = $numbers | zip $urls | zip $related | each {|p| { number: $p.0.0, url: $p.0.1, related: $p.1 } }
  let text = report-markdown (lr-get-state findings) (lr-get-state dropped) (lr-get-state groups) $filed $sha
  let dir = root | path join .tmp merge-followups
  mkdir $dir
  let file = $dir | path join $"(date now | date to-timezone UTC | format date '%Y%m%dT%H%M%SZ').md"
  $text | save --raw --force $file
  print --stderr $text
  { file: $file, filed: ($filed | length) } | to json --raw
}
