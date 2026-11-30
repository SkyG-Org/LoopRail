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

# The work an issue gives, from gh's JSON for it.
export def ticket-of [issue: record, root: string, base: string = "main", prefix: string = ""] {
  let labels = $issue.labels | get name
  let type = if ($prefix | is-not-empty) { $prefix } else if "bug" in $labels { "bug" } else if "chore" in $labels { "chore" } else { "feature" }
  let area = $labels | where {|l| $l | str starts-with "area: " } | each {|l| $l | str replace "area: " "" } | where {|a| $a in $areas } | append "repo-quality" | first
  let slug = $issue.title | str lowercase | str replace --all --regex '[^a-z0-9]+' '-' | str substring 0..39 | str trim --char '-'
  let branch = $"($type)/($issue.number)/($slug)"
  let worktree = $root | path join (sanitize-branch $branch)
  let task = issue-text $issue
  let merge_main = $issue.title
  {
    issue: $issue.number, title: $issue.title, area: $area, branch: $branch, worktree: $worktree, task: $task
    items: [{ task: $task, worktree: $worktree, merge_main: $merge_main, base: $"origin/($base)", remote: $"origin/($base)" }]
  }
}

# Read an open GitHub issue as the work for single-ticket.
#
# The branch is <type>/<issue>/<slug>: the type is the issue's bug or chore
# label, feature otherwise, and the slug its title, lowercase, at most 40
# characters. The worktree is ROOT/<the branch as one folder name>, and the
# area the issue's `area: <name>` label when file-issue.toml knows it, else
# repo-quality. The task is the issue with its comments. Prints {"issue",
# "title", "area", "branch", "worktree", "task", "items"}: items holds one
# item with the task, the worktree, merge_main, the title, which
# commit-message prefixes with the ticket recorded on the branch, base,
# "origin/<base>", which code.toml reduces to the worktree's merge base with it,
# and remote, the same branch, which the merge and the diffs take, for the
# looprail steps that run on it. --base is the branch the change merges into,
# main by default, and --prefix replaces the branch's type, as in
# ticket/<issue>/<slug>.
export def "main ticket read" [
  issue: int # the issue's number
  root: string = ".worktrees" # the folder the worktrees live in
  --base: string = "main" # the branch the change merges into
  --prefix: string = "" # the first part of the branch, instead of the issue's type
] {
  let found = ^gh issue view $issue --json number,title,body,comments,labels,state | from json
  if $found.state != "OPEN" {
    error make --unspanned { msg: $"Issue #($issue) is ($found.state | str lowercase), not open." }
  }
  ticket-of $found $root $base $prefix | to json --raw
}
