# A GitHub issue read as the work for single-ticket.
use shared.nu *

# Commands for GitHub issues.
export def "main ticket" [] { help main ticket }

# An issue as task text, from gh's JSON for it: its title, its body and its
# comments.
export def issue-text [issue: record] {
  let comments = $issue.comments | each {|c| $"**($c.author.login)**: ($c.body)" }
  [
    $"# ($issue.title)"
    ($issue.body | default "")
    ...(if ($comments | is-empty) { [] } else { ["## Comments" ...$comments] })
  ] | where {|p| $p | is-not-empty } | str join "\n\n"
}

# The work an issue gives, from gh's JSON for it: its branch, worktree, title
# and the task text, with every field the looprails it runs take as inputs.
export def ticket-of [issue: record, root: string] {
  let labels = $issue.labels | get name
  let type = if "bug" in $labels { "bug" } else if "chore" in $labels { "chore" } else { "feature" }
  let slug = $issue.title | str lowercase | str replace --all --regex '[^a-z0-9]+' '-' | str substring 0..39 | str trim --char '-'
  let branch = $"($type)/($issue.number)/($slug)"
  let worktree = $root | path join (sanitize-branch $branch)
  {
    issue: $issue.number, title: $issue.title, branch: $branch, worktree: $worktree
    items: [{ branch: $branch, worktrees_root: $root, worktree: $worktree, task: (issue-text $issue), against: "" }]
  }
}

# Read an open GitHub issue as the work for single-ticket.
#
# The branch is <type>/<issue>/<slug>: the type is the issue's bug or chore
# label, feature otherwise, and the slug its title, lowercase, at most 40
# characters. The worktree is ROOT/<the branch as one folder name>. Prints
# {"issue", "title", "branch", "worktree", "items": [...]}: one item holding
# the branch, the root, the worktree, the issue with its comments as the task
# and an empty against, so docs-sync takes everything since the merge-base, for
# the looprail steps that run on it. Without --wave, the item also holds
# merge_main, "<title> (#<issue>)", the message code.toml commits the work
# with before it merges origin/main in ahead of the review. With --wave, it
# holds instead what wave-implement takes to work on the branch for
# single-ticket-wave: base origin/main, push_remote true and land false.
export def "main ticket read" [
  issue: int # the issue's number
  root: string = ".worktrees" # the folder the worktrees live in
  --wave # add wave-implement's inputs to the item
] {
  let found = ^gh issue view $issue --json number,title,body,comments,labels,state | from json
  if $found.state != "OPEN" {
    error make --unspanned { msg: $"Issue #($issue) is ($found.state | str lowercase), not open." }
  }
  let ticket = ticket-of $found $root
  if not $wave {
    let message = $"($found.title) \(#($found.number)\)"
    return ($ticket | update items {|t| $t.items | each {|i| $i | merge { merge_main: $message } } } | to json --raw)
  }
  $ticket | update items {|t| $t.items | each {|i| $i | merge { base: "origin/main", push_remote: true, land: false } } } | to json --raw
}
