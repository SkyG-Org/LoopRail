use shared.nu [root git-locked]

# Print the checkout's patch since its merge base with the fetched remote branch.
export def "main diff" [
  remote_branch: string = "origin/main" # Remote and branch, e.g. upstream/release/v2
] {
  let top = root
  let remote = ^git -C $top remote | lines
    | where {|name| $remote_branch | str starts-with $"($name)/" }
    | sort-by --reverse {|name| $name | str length }
    | get --optional 0
  if $remote == null {
    error make --unspanned { msg: $"Expected a configured remote and branch, e.g. origin/main. Got '($remote_branch)'." }
  }
  let branch = $remote_branch | str substring (($remote | str length) + 1)..
  let source = $"refs/heads/($branch)"
  let target = $"refs/remotes/($remote_branch)"
  ^git check-ref-format $source
  git-locked -C $top fetch --quiet --no-tags --no-write-fetch-head -- $remote $"+($source):($target)" | ignore
  let base = ^git -C $top merge-base HEAD $target | str trim

  let tmp = ^mktemp -d -t looprail-diff.XXXXXX | str trim
  let tree = try {
    let real_index = ^git -C $top rev-parse --path-format=absolute --git-path index | str trim
    let index = $tmp | path join index
    if ($real_index | path exists) { cp $real_index $index }
    with-env { GIT_INDEX_FILE: $index } {
      ^git -C $top add --all
      ^git -C $top write-tree | str trim
    }
  } catch {|err| error make --unspanned { msg: $err.msg } } finally {
    rm --recursive $tmp
  }
  ^git -C $top diff --no-color --binary $base $tree --
}
