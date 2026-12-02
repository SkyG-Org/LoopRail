use shared.nu [root git-locked]

# Print the checkout's patch since its merge base with the fetched remote branch.
#
# With --base, it prints the patch since that revision instead, not reduced to a
# merge base. When HEAD holds commits of the fetched remote branch that the
# revision lacks, as after a merge of origin/main, the patch starts from the
# revision with those commits merged in, so the remote's changes stay out of it.
# A merge that conflicts falls back to the revision, with a warning on stderr.
export def "main diff" [
  remote_branch: string = "origin/main" # Remote and branch, e.g. upstream/release/v2
  --base: string = "" # the revision to diff from, instead of the merge base with the remote branch
] {
  let top = root
  let remote = ^git -C $top remote | lines
    | where {|name| $remote_branch | str starts-with $"($name)/" }
    | sort-by --reverse {|name| $name | str length }
    | get --optional 0
  if $remote == null and $base == "" {
    error make --unspanned { msg: $"Expected a configured remote and branch, e.g. origin/main. Got '($remote_branch)'." }
  }
  let target = $"refs/remotes/($remote_branch)"
  if $remote != null {
    let source = $"refs/heads/($remote_branch | str substring (($remote | str length) + 1)..)"
    ^git check-ref-format $source
    git-locked -C $top fetch --quiet --no-tags --no-write-fetch-head -- $remote $"+($source):($target)" | ignore
  }
  let start = if $base == "" {
    ^git -C $top merge-base HEAD $target | str trim
  } else {
    let rev = ^git -C $top rev-parse --verify --quiet $"($base)^{commit}" | complete
    if $rev.exit_code != 0 {
      error make --unspanned { msg: $"'($base)' does not resolve to a commit." }
    }
    let rev = $rev.stdout | str trim
    if $remote == null { $rev } else { with-remote-merged $top $rev $target }
  }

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
  ^git -C $top diff --no-color --binary $start $tree --
}

# REV, or when HEAD holds commits of TARGET that REV lacks, the tree of REV with
# those commits merged in. A conflict gives REV and a warning. A HEAD that TARGET
# holds, as main itself is, has no work of its own: every commit since REV is the
# change, so it gives REV.
def with-remote-merged [top: path, rev: string, target: string] {
  let joint = ^git -C $top merge-base HEAD $target | complete
  if $joint.exit_code != 0 { return $rev }
  let joint = $joint.stdout | str trim
  if $joint == (^git -C $top rev-parse HEAD | str trim) { return $rev }
  if (^git -C $top merge-base --is-ancestor $joint $rev | complete).exit_code == 0 { return $rev }
  let merged = ^git -C $top merge-tree --write-tree $rev $joint | complete
  if $merged.exit_code != 0 {
    print --stderr $"Warning: merging ($joint | str substring 0..9) of ($target) into ($rev | str substring 0..9) conflicts, so the diff may hold changes from ($target)."
    return $rev
  }
  $merged.stdout | lines | first
}
