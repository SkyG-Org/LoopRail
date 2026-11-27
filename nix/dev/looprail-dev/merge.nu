# Merging origin/main into the checkout's branch.
use shared.nu *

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

const no_task = "No task was given for this branch's change. This run only merges origin/main into it, so there is no task to check the change against."

# The task a merge's code run gets: TASK, the one the branch implements, so
# its review checks the branch against that and not against the merge.
def branch-task [task: string] { if ($task | str trim | is-empty) { $no_task } else { $task } }

# Merge origin/main into the current branch, leaving the merge uncommitted.
#
# Fails when the checkout has uncommitted or untracked changes, or a merge is
# already open. Fetches main, then merges origin/main with --no-commit. Prints
# {"conflicted": <bool>, "open": <bool>, "conflicts": [...], "clean": [...]}:
# open is whether clean holds the checkout, for a step's when, and the lists
# are for a looprail step's for_each:
# conflicts holds one item, with `task` (--task, the task the branch
# implements, or a line saying none was given), the resolution as `feedback`,
# the checkout as `worktree` and the conflicted `files`, when the merge
# conflicted; clean holds one item, with the checkout as `worktree`, when it
# merged cleanly and is open. A fast-forward or a branch already holding main
# leaves both empty.
export def "main merge main" [
  --task: string = "" # the task the branch implements, for the review of the resolution
] {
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
  let conflicts = if ($files | is-empty) { [] } else { [{ task: (branch-task $task), feedback: (conflict-task $files), worktree: $top, files: $files }] }
  let clean = if ($files | is-empty) and (merging $top) { [{ worktree: $top }] } else { [] }
  { conflicted: ($files | is-not-empty), open: ($clean | is-not-empty), conflicts: $conflicts, clean: $clean } | to json --raw
}

# List the fix for a clean merge that broke checks.
#
# The checks that failed on the clean merge are the run state's failures,
# which `check <name> --state` appends to, read from $LOOPRAIL_STATE. Prints
# {"broken": [...]}: one item, with `task` as `merge main` gives it, the fix
# as `feedback` and the checkout as `worktree`, when the merge had no
# conflicts, is open, and a check failed on it; empty otherwise. A
# conflicted merge was already checked by the code loop that resolved it.
export def "main merge broken" [
  conflicted: bool # whether the merge conflicted
  --task: string = "" # the task the branch implements, for the review of the fix
] {
  let top = root
  let names = check-failures (state-get failures) | get --optional name | default []
  let broken = if $conflicted or ($names | is-empty) or not (merging $top) { [] } else { [{ task: (branch-task $task), feedback: (broken-task $names), worktree: $top }] }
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
  ^git -C $top commit --no-verify --no-edit
}

def commit-merge [top: path] {
  ^git -C $top add --all
  ^git -C $top commit --quiet --no-verify --no-edit
  print --stderr $"Committed the merge of origin/main: (^git -C $top log -1 --oneline | str trim)."
}

const no_early = { conflicted: false, open: false, clean: [] }

# Merge origin/main into the branch before the review, when main moved.
#
# code.toml runs it between implement and review. With an empty MESSAGE it
# does nothing, so code.toml runs on its own, or for merge-main, merge no
# main and commit nothing. An open merge is one a coder was sent back to
# finish, and implement passed on it, so it is committed. Otherwise it
# fetches main, and when the branch does not hold origin/main, commits
# everything in the checkout with MESSAGE and merges origin/main with
# --no-commit. Prints {"conflicted": <bool>, "open": <bool>, "clean": [...]}:
# clean holds one item, the checkout as `worktree`, when the merge went
# through and is open, for auto-fixes.toml, and open is whether it does, for
# the checks' when; otherwise it is empty.
export def "main merge early" [
  message: string = "" # the commit message for the work; empty merges nothing
] {
  if ($message | str trim | is-empty) { return ($no_early | to json --raw) }
  let top = root
  if (merging $top) {
    commit-merge $top
    return ($no_early | to json --raw)
  }
  git-locked -C $top fetch --quiet origin main | ignore
  if (^git -C $top merge-base --is-ancestor origin/main HEAD | complete).exit_code == 0 {
    print --stderr "The branch already holds origin/main; nothing to merge."
    return ($no_early | to json --raw)
  }
  ^git -C $top add --all
  if (^git -C $top diff --cached --quiet | complete).exit_code != 0 {
    ^git -C $top commit --quiet --no-verify -m $message
    print --stderr $"Committed the work: (^git -C $top log -1 --oneline | str trim)."
  }
  let merge = ^git -C $top merge --no-commit --no-edit origin/main | complete
  print --stderr --no-newline $merge.stdout $merge.stderr
  let files = git-files $top diff --name-only --diff-filter=U
  if $merge.exit_code != 0 and ($files | is-empty) {
    error make --unspanned { msg: $"git merge origin/main failed: exit status ($merge.exit_code)" }
  }
  let clean = if ($files | is-empty) and (merging $top) { [{ worktree: $top }] } else { [] }
  { conflicted: ($files | is-not-empty), open: ($clean | is-not-empty), clean: $clean } | to json --raw
}

# Settle the merge `merge early` opened: commit it, or record the coder's
# task in the run state.
#
# With an empty MESSAGE, or no merge open, it commits nothing. A merge that
# conflicted, or that merged cleanly and broke a check (the run state's
# failures, as `merge broken` reads them), sets the run state's
# merge_feedback to one {"from": "merge", "text": <the task for the coder>}
# and leaves the merge open; `task feedback merge_feedback` then fails the
# gate, and `task round` hands it to implement.toml. A clean merge every
# check passed on is committed. Otherwise merge_feedback is emptied. It exits
# 0 either way, since a step that fails applies no change to the state.
# Nothing is pushed.
export def "main merge settle" [
  message: string # the commit message `merge early` was given; empty does nothing
  conflicted: bool # whether the merge conflicted
] {
  let top = root
  if ($message | str trim | is-empty) or not (merging $top) {
    state-set merge_feedback []
    print "No merge of origin/main is open; nothing to settle."
    return
  }
  let files = git-files $top diff --name-only --diff-filter=U
  let task = if $conflicted or ($files | is-not-empty) {
    conflict-task $files
  } else {
    let names = check-failures (state-get failures) | get --optional name | default []
    if ($names | is-empty) { null } else { broken-task $names }
  }
  if $task == null {
    state-set merge_feedback []
    commit-merge $top
    return
  }
  state-set merge_feedback [{ from: merge, text: $task }]
  print --stderr $"The merge of origin/main needs the coder:\n\n($task)"
}
