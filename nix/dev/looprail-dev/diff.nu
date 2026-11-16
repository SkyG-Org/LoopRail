# Diffs of a checkout, uncommitted and untracked files included.
use common.nu *

# The tree of the checkout as it is now, untracked files included and ignored
# ones left out. It goes through a copy of the index, so the real one is untouched.
export def snapshot [top: path] {
  let index = ^mktemp -t looprail-index.XXXXXX | str trim
  let real = ^git -C $top rev-parse --path-format=absolute --git-path index | str trim
  if ($real | path exists) { cp --force $real $index } else { rm --force $index }
  let tree = with-env { GIT_INDEX_FILE: $index } {
    ^git -C $top add --all
    ^git -C $top write-tree | str trim
  }
  rm --force $index
  $tree
}

# Write the checkout's change since BASE to .tmp/diff/changes.diff.
#
# BASE is a commit, tag or tree; empty or left out, it is the merge-base with
# origin/main (HEAD when there is none). --fetch fetches main and the tags
# first. The change holds uncommitted and untracked files. Prints
# {"file": <the diff's absolute path>, "files": [<the paths it changes>]}, and
# the diff's stat on stderr.
export def "main diff-compute" [
  base?: string # the commit, tag or tree to diff from
  --fetch # fetch main and the tags first
] {
  let top = root
  if $fetch { git-locked -C $top fetch --quiet --tags origin main | ignore }
  let from = if ($base | is-empty) { merge-base $top } else { $base }
  let from = $from | default (^git -C $top rev-parse HEAD | str trim)
  let tree = snapshot $top
  let dir = $top | path join .tmp diff
  mkdir $dir
  let file = $dir | path join changes.diff
  ^git -C $top diff $from $tree | save --raw --force $file
  print --stderr (^git -C $top diff --stat $from $tree)
  { file: $file, files: (git-files $top diff --name-only $from $tree) } | to json --raw
}
