# A branch's pull request, from opening it to its merge.
use cli.nu [no-command]
use shared.nu [root git-locked work-branch push-branch commit-message branch-ticket drop-branch-config]
use worktree.nu [worktrees]

# Commands that open, merge or scrap the pull request of the branch.
export def --wrapped "main pr" [...words: string] { no-command pr $words }

# BODY with ISSUE named the way `pr open` names it for a pull request into
# BASE: `Closes #<issue>` into main, `Part of #<issue>` into another branch,
# whose merge closes no issue. The other way of naming it is swapped for that
# one, and it is added when the body names the issue neither way.
export def body-for-base [body: string, issue: int, base: string] {
  let n = $issue | into string
  let closes = '(?i)\b(close[sd]?|fix(e[sd])?|resolve[sd]?)\s+#' + $n + '\b'
  let part = '(?i)\bpart of\s+#' + $n + '\b'
  let want = if $base == "main" { $"Closes #($issue)" } else { $"Part of #($issue)" }
  let other = if $base == "main" { $part } else { $closes }
  let swapped = $body | str replace --all --regex $other $want
  if ($swapped =~ (if $base == "main" { $closes } else { $part })) { $swapped } else {
    [$swapped $want] | where {|p| $p | str trim | is-not-empty } | str join "\n\n"
  }
}

# Push the branch and open a draft pull request into BASE that closes ISSUE.
#
# The push names the full refspec, so it can only reach the branch. A pull
# request the branch already has open is kept; when it goes into another
# branch than BASE, it is moved to BASE, and its body names the issue the
# way a new one into BASE would. A branch with no commit beyond
# origin/<base> fails, since GitHub opens no pull request for it, unless --empty
# makes an empty commit first: `(issue-N): <title> - Start (#N)` on a branch
# with a recorded ticket, `Start <title> (#<issue>)` otherwise. Into main the body is `Closes #<issue>`; into
# another branch, for whose merge GitHub closes no issue, it is `Part of
# #<issue>`, with no closing keyword: `pr merge --close` closes the issue then.
# Into another branch, link-branch also links the branch to the issue before
# its first push, so the pull request shows in the issue's Development box.
# Prints {"url"}.
export def "main pr open" [
  issue: int # the issue the pull request is for
  title: string # the pull request's title
  --base: string = "main" # the branch the pull request merges into
  --empty # make an empty commit when the branch has none beyond the base
] {
  let top = root
  let branch = work-branch $top
  git-locked -C $top fetch --quiet origin $base | ignore
  if (^git -C $top rev-list --count $"origin/($base)..HEAD" | str trim) == "0" {
    if not $empty {
      error make --unspanned { msg: $"($branch) has no commit beyond origin/($base), so there is nothing for a pull request." }
    }
    # A recorded ticket's prefix already names the title, so the message is
    # only "Start" there, which avoids the title twice.
    let start = if (branch-ticket $top) == null { $"Start ($title)" } else { "Start" }
    ^git -C $top commit --quiet --no-verify --allow-empty -m (commit-message $top $start --issue=$issue)
  }
  if $base != "main" { link-branch $top $issue $branch $base }
  push-branch $top
  let existing = ^gh pr view $branch --json url,state,baseRefName,body | complete
  let url = if $existing.exit_code == 0 and ($existing.stdout | from json | get state) == "OPEN" {
    let pr = $existing.stdout | from json
    if $pr.baseRefName != $base {
      ^gh pr edit $pr.url --base $base --body (body-for-base ($pr.body | default "") $issue $base) | ignore
      print --stderr $"Moved ($pr.url) from ($pr.baseRefName) to ($base)."
    }
    $pr.url
  } else {
    let body = if $base == "main" { $"Closes #($issue)" } else { $"Part of #($issue)" }
    ^gh pr create --draft --base $base --head $branch --title $title --body $body | str trim | lines | last
  }
  { url: $url } | to json --raw
}

# Link BRANCH to ISSUE on GitHub, through the createLinkedBranch mutation `gh
# issue develop` uses, so a pull request from it into BASE, which names the
# issue with no closing keyword, shows in the issue's Development box.
#
# The mutation makes the branch on origin, at the commit HEAD left
# origin/<base> from, so the first push of the branch fast-forwards it. A
# branch the issue already has linked is kept. A branch already on origin and
# not linked is left alone, and a failed lookup or mutation only warns, since
# none of them stops the pull request.
def link-branch [top: path, issue: int, branch: string, base: string] {
  let query = 'query($owner: String!, $name: String!, $number: Int!) { repository(owner: $owner, name: $name) { issue(number: $number) { id linkedBranches(first: 100) { nodes { ref { name } } } } } }'
  let looked = ^gh api graphql -F 'owner={owner}' -F 'name={repo}' -F $"number=($issue)" -f $"query=($query)" | complete
  let found = if $looked.exit_code == 0 {
    try {
      let got = $looked.stdout | from json | get data.repository.issue
      { id: ($got.id | into string), linked: ($got.linkedBranches.nodes | get --optional ref.name | compact) }
    } catch { null }
  }
  if $found == null {
    let why = if $looked.exit_code != 0 { $looked.stderr | str trim } else { "GitHub's answer has no issue in the shape expected" }
    print --stderr $"Could not look up the branches linked to #($issue), so ($branch) is not linked: ($why)"
    return
  }
  if $branch in $found.linked {
    print --stderr $"($branch) is already linked to #($issue)."
    return
  }
  if (^git -C $top ls-remote --exit-code origin $"refs/heads/($branch)" | complete).exit_code == 0 {
    print --stderr $"($branch) is already on origin, so it is not linked to #($issue)."
    return
  }
  let oid = ^git -C $top merge-base HEAD $"origin/($base)" | str trim
  let mutation = 'mutation($issueId: ID!, $oid: GitObjectID!, $name: String!) { createLinkedBranch(input: {issueId: $issueId, oid: $oid, name: $name}) { linkedBranch { id } } }'
  let made = ^gh api graphql -f $"issueId=($found.id)" -f $"oid=($oid)" -f $"name=($branch)" -f $"query=($mutation)" | complete
  if $made.exit_code == 0 {
    print --stderr $"Linked ($branch) to #($issue)."
  } else {
    print --stderr $"Could not link ($branch) to #($issue): ($made.stderr | str trim)"
  }
}

# Push the branch, mark its pull request ready and merge it with a merge commit.
#
# The merge commit's subject is commit-message of "Merge pull request #<M>":
# on a branch with a recorded ticket, `(issue-N): <title> - Merge pull request
# #<M> (#N)`. With no ticket recorded, GitHub's default subject is kept. Fails
# unless GitHub reports the pull request MERGED afterwards. Then deletes
# the branch on origin by its full ref, unless GitHub already did. The local
# branch is kept for `worktree remove`.
#
# --close names the issue to close when the pull request merges into another
# branch than main, which GitHub closes no issue for: it is closed as
# completed, with a comment naming the branch and the pull request. 0, the
# default, closes nothing, and so does a merge into main. --close-if false
# leaves that issue open too, for a change whose issue a later pull request
# into main closes. A pull request already merged is not merged again, and an
# issue already closed is left as it is, so a rerun only finishes what is left.
export def "main pr merge" [
  url: string # the pull request's URL
  --close: int = 0 # the issue to close when the pull request merges into another branch than main
  --close-if: oneof<bool, string> = "true" # true closes the issue of --close, false leaves it open
] {
  let top = root
  let branch = work-branch $top
  let closing = issue-to-close $close ($close_if | into string)
  let pr = ^gh pr view $url --json isDraft,number,state,baseRefName | from json
  if $pr.state != "MERGED" {
    push-branch $top
    if $pr.isDraft { ^gh pr ready $url }
    if (branch-ticket $top) == null {
      ^gh pr merge $url --merge
    } else {
      ^gh pr merge $url --merge --subject (commit-message $top $"Merge pull request #($pr.number)")
    }
    let state = ^gh pr view $url --json state | from json | get state
    if $state != "MERGED" {
      error make --unspanned { msg: $"($url) is ($state | str lowercase) after the merge, not merged." }
    }
  }
  print $"Merged ($url)."
  let ref = $"refs/heads/($branch)"
  if (^git -C $top ls-remote --exit-code origin $ref | complete).exit_code == 0 {
    git-locked -C $top push --quiet --no-verify origin --delete $ref | ignore
    print $"Deleted ($branch) on origin."
  }
  if $close != 0 and $closing == 0 and $pr.baseRefName != "main" {
    print $"#($close) is left open: --close-if is false."
  }
  if $closing != 0 and $pr.baseRefName != "main" {
    if (^gh issue view $closing --json state | from json | get state) == "CLOSED" {
      print $"#($closing) is already closed."
    } else {
      ^gh issue close $closing --reason completed --comment $"Merged into ($pr.baseRefName) by ($url)."
      print $"Closed #($closing)."
    }
  }
}

# The issue `pr merge` closes after a merge into another branch than main:
# CLOSE, or 0, none, when CLOSE_IF is false. Fails, before anything is
# merged, on a CLOSE_IF other than true or false.
export def issue-to-close [close: int, close_if: string] {
  match $close_if {
    "true" => $close
    "false" => 0
    _ => { error make --unspanned { msg: $"--close-if is \"($close_if)\"; give true or false." } }
  }
}

# Close a pull request a person chose not to reuse and delete its branch, on
# origin and here.
#
# Closes the pull request with --comment when it is open, deletes its branch
# on origin by its full ref, removes every worktree of this repo on that
# branch, with what is uncommitted in it, and deletes the local branch and its
# settings, the recorded ticket with them. Refuses, touching nothing, a branch
# from a fork, main, and a branch the main checkout is on.
export def "main pr scrap" [
  url: string # the pull request's URL
  --comment: string = "" # the comment to close it with
] {
  let top = root
  let pr = ^gh pr view $url --json state,headRefName,isCrossRepository | from json
  let branch = $pr.headRefName
  if $pr.isCrossRepository {
    error make --unspanned { msg: $"($url) comes from a fork; its branch is not this repo's to delete." }
  }
  let found = worktrees | where branch == $branch
  if $branch == "main" or ($found | any {|w| ($w.path | path expand) == ($top | path expand) }) {
    error make --unspanned { msg: $"($url) is on ($branch), which this checkout is on or is main; nothing is scrapped." }
  }
  if $pr.state == "OPEN" {
    if ($comment | is-empty) { ^gh pr close $url } else { ^gh pr close $url --comment $comment }
    print --stderr $"Closed ($url)."
  }
  let ref = $"refs/heads/($branch)"
  if (^git -C $top ls-remote --exit-code origin $ref | complete).exit_code == 0 {
    git-locked -C $top push --quiet --no-verify origin --delete $ref | ignore
    print --stderr $"Deleted ($branch) on origin."
  }
  for w in $found {
    git-locked -C $top worktree remove --force $w.path | ignore
    print --stderr $"Removed the worktree ($w.path)."
  }
  if (^git -C $top rev-parse --verify --quiet $ref | complete).exit_code == 0 {
    git-locked -C $top branch --quiet -D $branch | ignore
    print --stderr $"Deleted the local ($branch)."
  }
  drop-branch-config $top $branch
}
