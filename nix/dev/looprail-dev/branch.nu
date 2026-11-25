# The local main branch, commits on the current one, and landing it on main.
use shared.nu *

# Commands for the local main branch, and commits on the current one and landing it.
export def "main branch" [] { help main branch }

# Bring the local main branch up to origin/main, fast-forward only.
#
# Fetches main. When main is checked out here, it merges origin/main with
# --ff-only, which leaves unrelated uncommitted changes alone and fails rather
# than overwrite one; otherwise it moves the main ref. A local main with commits
# origin/main lacks fails either way.
export def "main branch update-main" [] {
  update-main
}

# Commit everything in the checkout with MESSAGE, when anything changed.
# With --issue, the message ends with " (#<issue>)". With --push, the branch
# is then pushed to its own name on origin, also when nothing was committed; on
# main it refuses before committing anything.
export def "main branch commit" [
  message: string # the commit message
  --issue: int # the issue the commit is for
  --push # push the branch afterwards
] {
  commit-all $message --issue=$issue --push=$push
}

# Push the current branch to its own name on origin, never to main.
export def "main branch push" [] {
  push-branch (root)
}

# Merge the current branch into main with a merge commit and push main.
#
# The branch must already hold origin/main, as merge-main leaves it, and have
# nothing uncommitted. The merge commit is made without touching any checkout,
# with origin/main and the branch as its parents and the branch's tree, and
# pushed to main, which fails rather than overwrite main when it moved. The
# local main is left alone: only `branch update-main` and `release check`
# bring it up. A copy of the branch on origin is then deleted. A branch with
# nothing beyond origin/main lands nothing.
export def "main branch land" [] {
  let top = root
  let branch = work-branch $top
  if (merging $top) or (^git -C $top status --porcelain | str trim | is-not-empty) {
    error make --unspanned { msg: $"($branch) has a merge open or uncommitted changes; commit them before landing it." }
  }
  git-locked -C $top fetch --quiet origin main | ignore
  if (^git -C $top merge-base --is-ancestor origin/main HEAD | complete).exit_code != 0 {
    error make --unspanned { msg: $"($branch) does not hold origin/main, which moved since it was merged in; merge main into it again." }
  }
  if (^git -C $top rev-list --count origin/main..HEAD | str trim) == "0" {
    print $"($branch) has nothing beyond origin/main; nothing lands."
    return
  }
  let commit = ^git -C $top commit-tree "HEAD^{tree}" -p origin/main -p HEAD -m $"Merge branch '($branch)'" | str trim
  git-locked -C $top push --quiet --no-verify origin $"($commit):refs/heads/main" | ignore
  print $"Merged ($branch) into main and pushed it."
  let ref = $"refs/heads/($branch)"
  if (^git -C $top ls-remote --exit-code origin $ref | complete).exit_code == 0 {
    git-locked -C $top push --quiet --no-verify origin --delete $ref | ignore
    print $"Deleted ($branch) on origin."
  }
}
