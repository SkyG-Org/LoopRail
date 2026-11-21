# Worktrees for changes, made from an up-to-date origin/main.
use shared.nu [git-locked sanitize-branch]

# Commands for the worktrees of changes.
export def "main worktree" [] { help main worktree }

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

# Makes the worktree ROOT/<sanitized BRANCH> on a new branch BRANCH from BASE,
# or keeps the one an earlier run made, and returns its path. Fetches main, and
# BASE's branch too when it is another origin/<branch>.
export def add-worktree [branch: string, root: string, base: string] {
  let path = $root | path join (sanitize-branch $branch)
  git-locked fetch --quiet origin main | ignore
  if ($base | str starts-with "origin/") and $base != "origin/main" {
    git-locked fetch --quiet origin ($base | str replace "origin/" "") | ignore
  }
  let target = $path | path expand
  if ($target | path exists) {
    let found = worktrees | where path == $target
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

# Make the worktree ROOT/<sanitized BRANCH> on a new branch BRANCH from origin/main.
#
# Fetches main first. --base starts the branch from another commit or branch
# instead. The branch does not track it, so a plain push can never reach main.
# When the folder is already a worktree on BRANCH, from an earlier run on the
# same change, it is kept as it is; any other folder there is an error. Prints
# {"worktree": <path>}, the path relative to the directory it ran in, for a
# looprail step's outputs.
export def "main worktree add" [
  branch: string # the branch to make, such as feature/123/live-trace
  root: string = ".worktrees" # the folder the worktrees live in
  --base: string = "origin/main" # the commit or branch to start the branch from
] {
  { worktree: (add-worktree $branch $root $base) } | to json --raw
}

# Remove the worktree PATH and its branch, once the branch is merged into origin/main.
#
# Fetches main, and refuses, touching nothing, while the branch is not merged
# into origin/main. The branch is deleted only while it is still at the commit
# found merged, so nothing unmerged is lost. The local main and the main
# checkout are never moved, so no run working there is moved under; it says
# when the local main is behind origin/main.
export def "main worktree remove" [
  path: string # the worktree's folder
] {
  let target = $path | path expand
  let found = worktrees | where path == $target
  if ($found | is-empty) {
    error make --unspanned { msg: $"($path) is not a worktree of this repo" }
  }
  git-locked fetch --quiet origin main | ignore
  let branch = $found.0.branch
  let head = if ($branch | is-empty) { "" } else { ^git rev-parse --verify $"refs/heads/($branch)" | str trim }
  if ($branch | is-not-empty) and (^git merge-base --is-ancestor $head origin/main | complete).exit_code != 0 {
    error make --unspanned { msg: $"($branch) is not merged into origin/main; ($path) is kept." }
  }
  git-locked worktree remove $path | ignore
  if ($branch | is-not-empty) { git-locked update-ref -d $"refs/heads/($branch)" $head | ignore }
  let local = ^git rev-parse --verify --quiet main | complete
  if $local.exit_code == 0 and (^git rev-list --count main..origin/main | str trim) != "0" {
    print --stderr $"The local main is behind origin/main \(at (^git rev-parse --short origin/main | str trim)\); run looprail-dev branch update-main to bring it up."
  }
}
