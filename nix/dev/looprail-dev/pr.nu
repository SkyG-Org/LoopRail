# A branch's pull request, from opening it to its merge.
use shared.nu [root git-locked work-branch push-branch commit-message branch-ticket]

export def "main pr" [] { help main pr }

# Push the branch and open a draft pull request into BASE that closes ISSUE.
#
# The push names the full refspec, so it can only reach the branch. A pull
# request the branch already has open is kept. A branch with no commit beyond
# origin/<base> fails, since GitHub opens no pull request for it, unless --empty
# makes an empty commit first: `(issue-N): <title> - Start (#N)` on a branch
# with a recorded ticket, `Start <title> (#<issue>)` otherwise. Into main the body is `Closes #<issue>`; into
# another branch, whose merge closes no issue, it is `Part of #<issue>`, with
# no closing keyword. Prints {"url"}.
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
  push-branch $top
  let existing = ^gh pr view $branch --json url,state | complete
  let url = if $existing.exit_code == 0 and ($existing.stdout | from json | get state) == "OPEN" {
    $existing.stdout | from json | get url
  } else {
    let body = if $base == "main" { $"Closes #($issue)" } else { $"Part of #($issue)" }
    ^gh pr create --draft --base $base --head $branch --title $title --body $body | str trim | lines | last
  }
  { url: $url } | to json --raw
}

# Push the branch, mark its pull request ready and merge it with a merge commit.
#
# The merge commit's subject is commit-message of "Merge pull request #<M>":
# on a branch with a recorded ticket, `(issue-N): <title> - Merge pull request
# #<M> (#N)`. With no ticket recorded, GitHub's default subject is kept. Fails
# unless GitHub reports the pull request MERGED afterwards. Then deletes
# the branch on origin by its full ref, unless GitHub already did. The local
# branch is kept for `worktree remove`.
export def "main pr merge" [
  url: string # the pull request's URL
] {
  let top = root
  let branch = work-branch $top
  push-branch $top
  let pr = ^gh pr view $url --json isDraft,number | from json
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
  print $"Merged ($url)."
  let ref = $"refs/heads/($branch)"
  if (^git -C $top ls-remote --exit-code origin $ref | complete).exit_code == 0 {
    git-locked -C $top push --quiet --no-verify origin --delete $ref | ignore
    print $"Deleted ($branch) on origin."
  }
}
