# Merging origin/main into the checkout's branch.
use shared.nu *
use check.nu [failures]

# Commands for merging origin/main into the branch.
export def "main merge" [] { help main merge }

const keep_both = "Keep the intent of both sides: read the branch's change (`git diff origin/main...HEAD`) and what main changed (`git log HEAD..origin/main`, `git diff HEAD...origin/main`) before choosing. Never drop main's changes to make the merge pass, and never drop the branch's change."
const leave_open = "Leave the merge open: do not commit, abort or redo it."

def conflict-task [files: list<string>] {
  [
    $"A merge of origin/main into this branch is open and stopped on conflicts in: ($files | str join ', '). Resolve them."
    $keep_both
    "Generated files are never merged by hand: take either side, then run `looprail-dev gen`."
    $"Stage each resolved file with `git add`. ($leave_open)"
  ] | str join "\n\n"
}

def broken-task [names: list<string>] {
  [
    $"A merge of origin/main into this branch is open. It had no conflicts, but these checks fail on it: ($names | str join ', '). Fix what the merge broke; `looprail-dev check <name>` runs one and shows its output."
    $keep_both
    $leave_open
  ] | str join "\n\n"
}

# Merge origin/main into the current branch, leaving the merge uncommitted.
#
# Fails when the checkout has uncommitted or untracked changes, or a merge is
# already open. Fetches main, then merges origin/main with --no-commit. Prints
# {"conflicted": <bool>, "conflicts": [...], "clean": [...]}, the lists for a
# looprail step's for_each:
# conflicts holds one item, with the resolution `task`, the checkout as
# `worktree` and the conflicted `files`, when the merge conflicted; clean holds
# one item, with the checkout as `worktree`, when it merged cleanly and is
# open. A fast-forward or a branch already holding main leaves both empty.
export def "main merge main" [] {
  let top = root
  if (merging $top) {
    error make --unspanned { msg: "A merge is already open; finish it or run git merge --abort first." }
  }
  let dirty = ^git -C $top status --porcelain | str trim
  if ($dirty | is-not-empty) {
    error make --unspanned { msg: $"Commit or stash these changes before merging main:\n($dirty)" }
  }
  git-locked -C $top fetch --quiet origin main | ignore
  let merge = ^git -C $top merge --no-commit --no-edit origin/main | complete
  print --stderr --no-newline $merge.stdout $merge.stderr
  let files = git-files $top diff --name-only --diff-filter=U
  if $merge.exit_code != 0 and ($files | is-empty) {
    error make --unspanned { msg: $"git merge origin/main failed: exit status ($merge.exit_code)" }
  }
  let conflicts = if ($files | is-empty) { [] } else { [{ task: (conflict-task $files), worktree: $top, files: $files }] }
  let clean = if ($files | is-empty) and (merging $top) { [{ worktree: $top }] } else { [] }
  { conflicted: ($files | is-not-empty), conflicts: $conflicts, clean: $clean } | to json --raw
}

# List the fix for a clean merge that broke checks.
#
# Prints {"broken": [...]}: one item, with the fix `task` and the checkout as
# `worktree`, when the merge had no conflicts, is open, and a check failed on
# it (its .tmp/checks/<name>.failure exists); empty otherwise. A conflicted
# merge was already checked by the code loop that resolved it.
export def "main merge broken" [
  conflicted: bool # whether the merge conflicted
] {
  let top = root
  let names = failures $top | get name
  let broken = if $conflicted or ($names | is-empty) or not (merging $top) { [] } else { [{ task: (broken-task $names), worktree: $top }] }
  { broken: $broken } | to json --raw
}

# Commit the open merge with everything in the checkout. Nothing is pushed.
export def "main merge commit" [] {
  let top = root
  if not (merging $top) {
    print "No merge is open: main was already merged or fast-forwarded."
    return
  }
  ^git -C $top add --all
  ^git -C $top commit --no-edit
}
