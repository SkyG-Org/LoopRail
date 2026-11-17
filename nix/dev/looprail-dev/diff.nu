# Diffs of a checkout, uncommitted and untracked files included.
use shared.nu *

# Commands for the diff of a checkout.
export def "main diff" [] { help main diff }

# Write the checkout's change since BASE to .tmp/diff/changes.diff.
#
# BASE is a commit, tag or tree; empty or left out, it is the merge-base with
# origin/main (HEAD when there is none). --fetch fetches main and the tags
# first. The change holds uncommitted and untracked files. Prints
# {"file": <the diff's absolute path>, "files": [<the paths it changes>]}, and
# the diff's stat on stderr.
export def "main diff compute" [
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
