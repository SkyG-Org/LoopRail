# A branch's pull request, from opening it to its merge.
use shared.nu *

# Commands for the branch's pull request.
export def "main pr" [] { help main pr }

# Push the branch and open a draft pull request that closes ISSUE.
#
# The push names the full refspec, so it can only reach the branch. A pull
# request the branch already has open is kept, and none is opened again. A
# branch with no commit beyond origin/main fails, since GitHub opens no pull
# request for it, unless --start commits an empty "Start work on #<issue>"
# first, for a pull request opened before the work. Prints {"url": ...}.
export def "main pr open" [
  issue: int # the issue the pull request closes
  title: string # the pull request's title
  --start # commit an empty commit first when the branch has none beyond origin/main
] {
  let top = root
  if $start and (^git -C $top rev-list --count origin/main..HEAD | str trim) == "0" {
    ^git -C $top commit --quiet --no-verify --allow-empty -m $"Start work on #($issue)"
  }
  { url: (open-draft-pr $top $title $"Closes #($issue)") } | to json --raw
}

# Push the branch, mark its pull request ready and merge it with a merge commit.
#
# The merge closes the pull request and, through "Closes #<issue>", the issue.
# Fails unless GitHub reports the pull request MERGED afterwards. Then deletes
# the branch on origin, unless GitHub already did, by its full ref so main is
# never touched. The local branch is kept for worktree remove.
export def "main pr merge" [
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
    git-locked -C $top push --quiet --no-verify origin --delete $ref | ignore
  }
  print $"Deleted ($branch) on origin."
}
