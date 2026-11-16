# A GitHub issue taken from a branch and pull request to its merge.
use common.nu *
use worktree.nu [sanitize-branch]
use branch.nu [push-branch work-branch]

# The work an issue gives, from gh's JSON for it: its branch, worktree, title
# and the task text, with every field the looprails it runs take as inputs.
export def ticket-of [issue: record, root: string] {
  let labels = $issue.labels | get name
  let type = if "bug" in $labels { "bug" } else if "chore" in $labels { "chore" } else { "feature" }
  let slug = $issue.title | str lowercase | str replace --all --regex '[^a-z0-9]+' '-' | str substring 0..39 | str trim --char '-'
  let branch = $"($type)/($issue.number)/($slug)"
  let worktree = $root | path join (sanitize-branch $branch)
  let comments = $issue.comments | each {|c| $"**($c.author.login)**: ($c.body)" }
  let task = [
    $"# ($issue.title)"
    ($issue.body | default "")
    ...(if ($comments | is-empty) { [] } else { ["## Comments" ...$comments] })
  ] | where {|p| $p | is-not-empty } | str join "\n\n"
  {
    issue: $issue.number, title: $issue.title, branch: $branch, worktree: $worktree
    items: [{ branch: $branch, worktrees_root: $root, worktree: $worktree, task: $task, against: "" }]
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
# the looprail steps that run on it.
export def "main ticket" [
  issue: int # the issue's number
  root: string = ".worktrees" # the folder the worktrees live in
] {
  let found = ^gh issue view $issue --json number,title,body,comments,labels,state | from json
  if $found.state != "OPEN" {
    error make --unspanned { msg: $"Issue #($issue) is ($found.state | str lowercase), not open." }
  }
  ticket-of $found $root | to json --raw
}

# Push the branch and open a draft pull request that closes ISSUE.
#
# The push names the full refspec, so it can only reach the branch. A pull
# request the branch already has open is kept, and none is opened again. A
# branch with no commit beyond origin/main fails, since GitHub opens no pull
# request for it. Prints {"url": ...}.
export def "main pr-open" [
  issue: int # the issue the pull request closes
  title: string # the pull request's title
] {
  let top = root
  let branch = ^git -C $top branch --show-current | str trim
  if $branch in ["" "main"] {
    error make --unspanned { msg: $"($top) is not on a work branch." }
  }
  if (^git -C $top rev-list --count origin/main..HEAD | str trim) == "0" {
    error make --unspanned { msg: $"($branch) has no commit beyond origin/main, so there is nothing for a pull request." }
  }
  push-branch $top
  let existing = ^gh pr view $branch --json url,state | complete
  let url = if $existing.exit_code == 0 and ($existing.stdout | from json | get state) == "OPEN" {
    $existing.stdout | from json | get url
  } else {
    ^gh pr create --draft --base main --head $branch --title $title --body $"Closes #($issue)" | str trim | lines | last
  }
  { url: $url } | to json --raw
}

# Push the branch, mark its pull request ready and merge it with a merge commit.
#
# The merge closes the pull request and, through "Closes #<issue>", the issue.
# Fails unless GitHub reports the pull request MERGED afterwards. Then deletes
# the branch on origin, unless GitHub already did, by its full ref so main is
# never touched. The local branch is kept for worktree-remove.
export def "main pr-merge" [
  url: string # the pull request's URL
] {
  let top = root
  let branch = work-branch $top
  push-branch $top
  if (^gh pr view $url --json isDraft | from json | get isDraft) { ^gh pr ready $url }
  ^gh pr merge $url --merge
  let state = ^gh pr view $url --json state | from json | get state
  if $state != "MERGED" {
    error make --unspanned { msg: $"($url) is ($state | str lowercase) after the merge, not merged." }
  }
  print $"Merged ($url)."
  let ref = $"refs/heads/($branch)"
  if (^git -C $top ls-remote --exit-code origin $ref | complete).exit_code == 0 {
    git-locked -C $top push --quiet origin --delete $ref | ignore
  }
  print $"Deleted ($branch) on origin."
}
