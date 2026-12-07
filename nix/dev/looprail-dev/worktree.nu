# Worktrees for changes, made from an up-to-date origin/main.
use cli.nu [no-command]
use shared.nu [git-locked sanitize-branch record-ticket drop-branch-config]

# Commands for the worktrees of changes.
export def --wrapped "main worktree" [...words: string] { no-command worktree $words }

# The worktrees of the repo, as { path, branch } records.
export def worktrees [] {
  ^git worktree list --porcelain | split row "\n\n" | where {|b| $b | str trim | is-not-empty } | each {|block|
    let fields = $block | lines | parse "{key} {value}"
    {
      path: ($fields | where key == worktree | get value.0)
      branch: ($fields | where key == branch | get value.0? | default "" | str replace "refs/heads/" "")
    }
  }
}

# The worktrees of the repo in the folder PATH, however PATH is spelled: both
# sides are compared with links resolved, as git reports the real path.
export def worktrees-at [path: string] {
  let target = $path | path expand
  worktrees | where {|w| ($w.path | path expand) == $target }
}

# Fetches main, and REF's branch too when REF is another origin/<branch>.
export def fetch-remote-ref [ref: string] {
  git-locked fetch --quiet origin main | ignore
  if ($ref | str starts-with "origin/") and $ref != "origin/main" {
    git-locked fetch --quiet origin ($ref | str replace "origin/" "") | ignore
  }
}

# Makes the worktree ROOT/<sanitized BRANCH> on a new branch BRANCH from BASE,
# or keeps the one an earlier run made, and returns its path. Fetches main, and
# BASE's branch too when it is another origin/<branch>.
export def add-worktree [branch: string, root: string, base: string] {
  let path = $root | path join (sanitize-branch $branch)
  fetch-remote-ref $base
  let target = $path | path expand
  if ($target | path exists) {
    let found = worktrees-at $target
    if ($found | is-empty) {
      error make --unspanned { msg: $"($path) exists and is not a worktree of this repo" }
    }
    if $found.0.branch != $branch {
      error make --unspanned { msg: $"($path) is a worktree on ($found.0.branch | default 'a detached HEAD'), not ($branch)" }
    }
    print --stderr $"Reusing ($path) on ($branch)."
  } else {
    git-locked worktree add --quiet --no-track -b $branch $path $base | ignore
  }
  $path
}

# Makes a checkout of REF at PATH on a detached HEAD, with no branch, or moves
# the one an earlier run made there to REF, and returns PATH. Fetches main, and
# REF's branch too when it is another origin/<branch>. Any other folder there,
# or a worktree on a branch, is an error. `main worktree remove` removes it.
export def add-detached-worktree [path: string, ref: string = "origin/main"] {
  fetch-remote-ref $ref
  let target = $path | path expand
  if ($target | path exists) {
    let found = worktrees-at $target
    if ($found | is-empty) {
      error make --unspanned { msg: $"($path) exists and is not a worktree of this repo" }
    }
    if ($found.0.branch | is-not-empty) {
      error make --unspanned { msg: $"($path) is a worktree on ($found.0.branch), not a detached checkout" }
    }
    git-locked -C $path checkout --quiet --detach $ref | ignore
    print --stderr $"Reusing ($path), now at ($ref)."
  } else {
    git-locked worktree add --quiet --detach $path $ref | ignore
  }
  $path
}

# Make the worktree ROOT/<sanitized BRANCH> on a new branch BRANCH from origin/main.
#
# Fetches main first. --base starts the branch from another commit or branch
# instead. The branch does not track it, so a plain push can never reach main.
# When the folder is already a worktree on BRANCH, from an earlier run on the
# same change, it is kept as it is; any other folder there is an error. With
# --issue and --title, it records the ticket on the branch, made or kept, for
# commit-message to prefix its commits with. Prints {"worktree": <path>}, the
# path relative to the directory it ran in, for a looprail step's outputs.
export def "main worktree add" [
  branch: string # the branch to make, such as feature/123/live-trace
  root: string = ".worktrees" # the folder the worktrees live in
  --base: string = "origin/main" # the commit or branch to start the branch from
  --issue: int # the issue the branch is for, recorded with --title
  --title: string = "" # the issue's full title
] {
  if ($issue == null) != ($title | is-empty) {
    error make --unspanned { msg: "--issue and --title go together." }
  }
  let path = add-worktree $branch $root $base
  if $issue != null { record-ticket $path $branch $issue $title }
  { worktree: $path } | to json --raw
}

# Remove the worktree PATH and its branch, once the branch is merged into origin/main.
#
# Fetches main, and refuses, touching nothing, while the branch's commit is not
# an ancestor of origin/main. --into checks another remote branch instead, such
# as the ticket branch a change was merged into, and fetches it too. The branch
# is then deleted only while it is still at that commit, so nothing unmerged is
# lost, and nothing is forced, and its settings, the recorded ticket with them,
# go with it. A checkout on a detached HEAD has no branch to check or delete,
# and is removed. The local main and the main checkout are never read or
# moved.
export def "main worktree remove" [
  path: string # the worktree's folder
  --into: string = "origin/main" # the remote branch the branch must be merged into
] {
  let found = worktrees-at $path
  if ($found | is-empty) {
    error make --unspanned { msg: $"($path) is not a worktree of this repo" }
  }
  fetch-remote-ref $into
  let branch = $found.0.branch
  let head = if ($branch | is-empty) { "" } else {
    ^git rev-parse --verify --quiet $"refs/heads/($branch)^{commit}" | str trim
  }
  if ($branch | is-not-empty) and (^git merge-base --is-ancestor $head $into | complete).exit_code != 0 {
    error make --unspanned { msg: $"($branch) is not merged into ($into); ($path) is kept." }
  }
  git-locked worktree remove $path | ignore
  if ($branch | is-not-empty) {
    git-locked update-ref -d $"refs/heads/($branch)" $head | ignore
    drop-branch-config (^git rev-parse --show-toplevel | str trim) $branch
  }
}
