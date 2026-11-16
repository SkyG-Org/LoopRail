# The local main branch, and commits on the current one.
use common.nu *

# Bring the local main branch up to origin/main, fast-forward only.
#
# Fetches main. When main is checked out here, it merges origin/main with
# --ff-only, which leaves unrelated uncommitted changes alone and fails rather
# than overwrite one; otherwise it moves the main ref. A local main with commits
# origin/main lacks fails either way.
export def "main main-update" [] {
  let top = root
  git-locked -C $top fetch --quiet origin main | ignore
  let current = ^git -C $top branch --show-current | str trim
  if $current == "main" {
    git-locked -C $top merge --ff-only --quiet origin/main | ignore
  } else {
    git-locked -C $top fetch --quiet origin main:main | ignore
  }
  print --stderr $"main is at (^git -C $top rev-parse --short main | str trim)."
}

export def work-branch [top: path] {
  let branch = ^git -C $top branch --show-current | str trim
  if $branch in ["" "main"] {
    error make --unspanned { msg: $"($top) is not on a work branch; nothing is pushed." }
  }
  $branch
}

# Push the current branch to its own name on origin, never to main.
export def push-branch [top: path] {
  let branch = work-branch $top
  git-locked -C $top push --quiet origin $"($branch):refs/heads/($branch)" | ignore
  print --stderr $"Pushed ($branch)."
}

# Commit everything in the checkout with MESSAGE, when anything changed.
# With --issue, the message ends with " (#<issue>)". With --push, the branch
# is then pushed to its own name on origin, also when nothing was committed; on
# main it refuses before committing anything.
export def "main commit" [
  message: string # the commit message
  --issue: int # the issue the commit is for
  --push # push the branch afterwards
] {
  let top = root
  if $push { work-branch $top | ignore }
  let message = if $issue == null { $message } else { $"($message) \(#($issue)\)" }
  ^git -C $top add --all
  if (^git -C $top diff --cached --quiet | complete).exit_code == 0 {
    print "Nothing to commit."
  } else {
    ^git -C $top commit --quiet -m $message
    print (^git -C $top log -1 --oneline | str trim)
  }
  if $push { push-branch $top }
}
