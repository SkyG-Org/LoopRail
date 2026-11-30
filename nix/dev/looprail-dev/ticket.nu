# A GitHub issue read as the work for single-ticket.
use shared.nu [sanitize-branch]

export def "main ticket" [] { help main ticket }

# An issue as task text, from gh's JSON for it: its title, its body and its comments.
export def issue-text [issue: record] {
  let comments = $issue.comments | each {|c| $"**($c.author.login)**: ($c.body)" }
  [
    $"# ($issue.title)"
    ($issue.body | default "")
    ...(if ($comments | is-empty) { [] } else { ["## Comments" ...$comments] })
  ] | where {|p| $p | is-not-empty } | str join "\n\n"
}

# The areas file-issue.toml takes, as `area: <name>` labels.
export const areas = [engine spec cli web mcp agents install telemetry docs repo-quality]

# The work an issue gives, from gh's JSON for it. REUSE, when given, is the
# branch of an earlier pull request the work continues on, instead of a new one.
export def ticket-of [issue: record, root: string, base: string = "main", prefix: string = "", reuse: string = ""] {
  let labels = $issue.labels | get name
  let type = if ($prefix | is-not-empty) { $prefix } else if "bug" in $labels { "bug" } else if "chore" in $labels { "chore" } else { "feature" }
  let area = $labels | where {|l| $l | str starts-with "area: " } | each {|l| $l | str replace "area: " "" } | where {|a| $a in $areas } | append "repo-quality" | first
  let slug = $issue.title | str lowercase | str replace --all --regex '[^a-z0-9]+' '-' | str substring 0..39 | str trim --char '-'
  let reusing = $reuse | is-not-empty
  let branch = if $reusing { $reuse } else { $"($type)/($issue.number)/($slug)" }
  let worktree = $root | path join (sanitize-branch $branch)
  let task = if $reusing {
    [(issue-text $issue) "## Earlier work" $"The branch ($branch) already holds work on this issue, from an earlier pull request. Its commits are part of the change: build on them and finish what is left."] | str join "\n\n"
  } else { issue-text $issue }
  let merge_main = $issue.title
  let remote = $"origin/($base)"
  let item = { task: $task, worktree: $worktree, merge_main: $merge_main, base: $remote, remote: $remote }
  {
    issue: $issue.number, title: $issue.title, area: $area, branch: $branch, worktree: $worktree, task: $task
    start: (if $reusing { $"origin/($branch)" } else { $remote })
    items: [$item]
    catch_up: (if $reusing { [($item | reject base | insert resolve true)] } else { [] })
  }
}

# Read an open GitHub issue as the work for single-ticket.
#
# The branch is <type>/<issue>/<slug>: the type is the issue's bug or chore
# label, feature otherwise, and the slug its title, lowercase, at most 40
# characters. The worktree is ROOT/<the branch as one folder name>, and the
# area the issue's `area: <name>` label when file-issue.toml knows it, else
# repo-quality. The task is the issue with its comments. Prints {"issue",
# "title", "area", "branch", "worktree", "task", "start", "items",
# "catch_up"}: start is the ref the worktree's branch starts from,
# "origin/<base>"; items holds one item with the task, the worktree,
# merge_main, the title, which commit-message prefixes with the ticket
# recorded on the branch, base, "origin/<base>", which code.toml reduces to the
# worktree's merge base with it, and remote, the same branch, which the merge
# and the diffs take, for the looprail steps that run on it. --base is the
# branch the change merges into, main by default, and --prefix replaces the
# branch's type, as in ticket/<issue>/<slug>.
#
# --reuse names the branch of an earlier pull request to continue instead:
# it is the branch, start is "origin/<that branch>", the task says the
# branch's commits are part of the change, and catch_up holds the item with
# resolve, for merge-main.toml to merge origin/<base> in and have the coder
# finish the merge before the work starts. Without it, catch_up is empty.
export def "main ticket read" [
  issue: int # the issue's number
  root: string = ".worktrees" # the folder the worktrees live in
  --base: string = "main" # the branch the change merges into
  --prefix: string = "" # the first part of the branch, instead of the issue's type
  --reuse: string = "" # the branch of an earlier pull request to continue on
] {
  let found = ^gh issue view $issue --json number,title,body,comments,labels,state | from json
  if $found.state != "OPEN" {
    error make --unspanned { msg: $"Issue #($issue) is ($found.state | str lowercase), not open." }
  }
  ticket-of $found $root $base $prefix $reuse | to json --raw
}

# The pull requests of PRS, from gh's JSON for them, that are for ISSUE: from
# this repo, not a fork, on a <type>/<issue>/<slug> branch, or with a body that
# names the issue after a closing keyword or "Part of", as `pr open` writes it.
export def prs-for [prs: list, issue: int] {
  let n = $issue | into string
  let branch = '^[^/]+/' + $n + '/'
  let named = '(?i)\b(close[sd]?|fix(e[sd])?|resolve[sd]?|part of)\s+#' + $n + '\b'
  $prs | where {|p| not $p.isCrossRepository and ($p.headRefName =~ $branch or ($p.body | default "") =~ $named) }
}

# Find the open pull request for an issue, into any branch.
#
# A pull request is for the issue when it comes from this repo, not a fork,
# and its branch is <type>/<issue>/<slug> or its body names the issue after a
# closing keyword or "Part of". When several are, the one updated last is
# given and the others are named on stderr. Prints {"found", "url", "number",
# "branch", "base"}, with found false, the strings empty and number 0 when
# there is none.
export def "main ticket pr" [
  issue: int # the issue's number
] {
  let prs = ^gh pr list --state open --limit 1000 --json number,url,headRefName,baseRefName,body,isCrossRepository,updatedAt | from json
  let found = prs-for $prs $issue | sort-by updatedAt --reverse
  if ($found | length) > 1 {
    print --stderr $"Issue #($issue) has ($found | length) open pull requests: ($found | get url | str join ', '). The one updated last is offered."
  }
  if ($found | is-empty) {
    { found: false, url: "", number: 0, branch: "", base: "" } | to json --raw
  } else {
    let pr = $found.0
    { found: true, url: $pr.url, number: $pr.number, branch: $pr.headRefName, base: $pr.baseRefName } | to json --raw
  }
}
