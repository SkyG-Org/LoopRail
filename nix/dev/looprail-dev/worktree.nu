# Worktrees for changes, made from an up-to-date origin/main.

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

# The branch as one folder name: every run of characters other than letters,
# digits, dots, dashes and underscores becomes a dash, with no dashes or dots
# at either end, so feature/123/live-trace becomes feature-123-live-trace.
export def sanitize-branch [branch: string] {
  let name = $branch | str replace --all --regex '[^A-Za-z0-9._-]+' '-' | str replace --all --regex '^[-.]+|[-.]+$' ''
  if ($name | is-empty) {
    error make --unspanned { msg: $"($branch) has no characters a folder name can use" }
  }
  $name
}

# Make the worktree ROOT/<sanitized BRANCH> on a new branch BRANCH from origin/main.
#
# Fetches main first. The branch does not track origin/main, so a plain push
# can never reach main. When the folder is already a worktree on BRANCH, from
# an earlier run on the same change, it is kept as it is; any other folder
# there is an error. Prints {"worktree": <path>}, the path relative to the
# directory it ran in, for a looprail step's outputs.
export def "main worktree-add" [
  branch: string # the branch to make, such as feature/123/live-trace
  root: string = ".worktrees" # the folder the worktrees live in
] {
  let path = $root | path join (sanitize-branch $branch)
  ^git fetch origin main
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
    let add = ^git worktree add --no-track -b $branch $path origin/main | complete
    print --stderr --no-newline $add.stdout $add.stderr
    if $add.exit_code != 0 {
      error make --unspanned { msg: $"git worktree add failed: exit status ($add.exit_code)" }
    }
  }
  { worktree: $path } | to json --raw
}
