use cli.nu [no-command]
use shared.nu [root git-locked work-branch push-branch commit-message]

# Commands that update main, start a review base, or commit and push the work.
export def --wrapped "main branch" [...words: string] { no-command branch $words }

# Bring the local main branch up to origin/main, fast-forward only.
#
# Fetches main. When main is checked out here, it merges origin/main with
# --ff-only, which leaves unrelated uncommitted changes alone and fails rather
# than overwrite one; otherwise it moves the main ref. A local main with commits
# origin/main lacks fails either way.
export def "main branch update-main" [] {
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

# Commit everything in the checkout with MESSAGE, when anything changed.
#
# The message goes through commit-message: on a branch with a recorded
# ticket it starts with `(issue-N): <title>` and ends with `(#N)`. --issue is
# the fallback for a branch with none, and ends the message with " (#<issue>)".
# With --push, the branch is then pushed to its own name on origin, also when
# nothing was committed; on main it refuses before committing anything.
export def "main branch commit" [
  message: string # the commit message
  --issue: int # the issue to name when the branch has no recorded ticket
  --push # push the branch afterwards
] {
  let top = root
  if $push { work-branch $top | ignore }
  ^git -C $top add --all
  if (^git -C $top diff --cached --quiet | complete).exit_code == 0 {
    print "Nothing to commit."
  } else {
    ^git -C $top commit --quiet --no-verify -m (commit-message $top $message --issue=$issue)
    print (^git -C $top log -1 --oneline | str trim)
  }
  if $push { push-branch $top }
}

# Print {"base": "<sha>"}, the commit a review of the work diffs from.
#
# With a non-empty --base, it resolves the revision and prints its merge base
# with HEAD, committing nothing: a commit HEAD contains is its own merge base,
# and origin/main gives where the branch left main. Without one, it refuses on
# main, commits everything in the checkout with MESSAGE, through
# commit-message, when anything is staged, with no empty commit, and prints
# HEAD.
export def "main branch start" [
  --base: string = "" # the revision to diff from; empty commits the work first
  --message: string = "Work before the code loop" # the commit message of that commit
] {
  let top = root
  let sha = if $base != "" {
    let resolved = ^git -C $top rev-parse --verify --quiet $"($base)^{commit}" | complete
    if $resolved.exit_code != 0 {
      error make --unspanned { msg: $"'($base)' does not resolve to a commit." }
    }
    let merged = ^git -C $top merge-base HEAD ($resolved.stdout | str trim) | complete
    if $merged.exit_code != 0 {
      error make --unspanned { msg: $"HEAD and '($base)' have no merge base." }
    }
    $merged.stdout | str trim
  } else {
    work-branch $top | ignore
    ^git -C $top add --all
    if (^git -C $top diff --cached --quiet | complete).exit_code != 0 {
      ^git -C $top commit --quiet --no-verify -m (commit-message $top $message)
    }
    ^git -C $top rev-parse HEAD | str trim
  }
  {base: $sha} | to json --raw
}
