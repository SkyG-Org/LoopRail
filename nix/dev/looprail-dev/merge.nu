# Merging origin/main into the checkout's branch, for merge-main.toml.
use cli.nu [no-command]
use shared.nu [root git-files git-locked merging commit-message]
use looprail_state_handlers.nu [lr-get-state]

# Commands for merging origin/main into the branch.
export def --wrapped "main merge" [...words: string] { no-command merge $words }

const keep_both = "Keep the intent of both sides: read the branch's change (`git diff REMOTE...HEAD`) and what REMOTE changed (`git log HEAD..REMOTE`, `git diff HEAD...REMOTE`) before choosing. Never drop REMOTE's changes to make the merge pass, and never drop the branch's change."

def keep-both [remote: string] { $keep_both | str replace --all REMOTE $remote }

const leave_open = "Leave the merge open: do not commit, abort or redo it."

def conflict-feedback [files: list<string>, remote: string] {
  {
    title: $"Resolve the conflicts of the merge of ($remote)"
    body: ([
      $"A merge of ($remote) into this branch is open and stopped on conflicts in: ($files | str join ', '). Resolve them."
      (keep-both $remote)
      "Generated files are never merged by hand: take either side, then run `looprail-dev gen`."
      $"Stage each resolved file with `git add`. ($leave_open)"
    ] | str join "\n\n")
  }
}

def broken-feedback [names: list<string>, remote: string] {
  {
    title: $"Fix the checks the merge of ($remote) broke"
    body: ([
      $"A merge of ($remote) into this branch is open. It had no conflicts, but these checks fail on it: ($names | str join ', '). Fix what the merge broke; `looprail-dev check <name>` runs one and shows its output."
      (keep-both $remote)
      $leave_open
    ] | str join "\n\n")
  }
}

def commit-merge [top: path, remote: string] {
  ^git -C $top add --all
  ^git -C $top commit --quiet --no-verify --no-edit
  print --stderr $"Committed the merge of ($remote): (^git -C $top log -1 --oneline | str trim)."
}

const no_merge = { conflicted: false, clean: [] }

# Commit the work and merge origin/main into the branch, when main moved.
#
# With an empty MESSAGE it does nothing. An open merge is one the coder was
# sent back to finish and the checks passed on, so it is committed. Otherwise
# it fetches main, and when the branch does not hold origin/main, commits
# everything in the checkout with MESSAGE, through commit-message, and merges
# origin/main with --no-commit, whose commit keeps git's default message. --remote merges another origin/<branch> instead, such as the
# ticket branch a change leaves. Prints {"conflicted": <bool>, "clean": [...]}:
# clean holds one item, the checkout as `worktree`, when the merge went through
# and is open, for the auto-fixes and the checks to run on; otherwise it is empty.
export def "main merge start" [
  message: string = "" # the commit message for the work; empty merges nothing
  --remote: string = "origin/main" # the remote branch to merge in
] {
  if ($message | str trim | is-empty) { return ($no_merge | to json --raw) }
  let top = root
  if (merging $top) {
    commit-merge $top $remote
    return ($no_merge | to json --raw)
  }
  git-locked -C $top fetch --quiet origin ($remote | str replace "origin/" "") | ignore
  if (^git -C $top merge-base --is-ancestor $remote HEAD | complete).exit_code == 0 {
    print --stderr $"The branch already holds ($remote); nothing to merge."
    return ($no_merge | to json --raw)
  }
  ^git -C $top add --all
  if (^git -C $top diff --cached --quiet | complete).exit_code != 0 {
    ^git -C $top commit --quiet --no-verify -m (commit-message $top $message)
    print --stderr $"Committed the work: (^git -C $top log -1 --oneline | str trim)."
  }
  let merge = ^git -C $top merge --no-commit --no-edit $remote | complete
  print --stderr --no-newline $merge.stdout $merge.stderr
  let files = git-files $top diff --name-only --diff-filter=U
  if $merge.exit_code != 0 and ($files | is-empty) {
    error make --unspanned { msg: $"git merge ($remote) failed: exit status ($merge.exit_code)" }
  }
  let clean = if ($files | is-empty) and (merging $top) { [{ worktree: $top }] } else { [] }
  { conflicted: ($files | is-not-empty), clean: $clean } | to json --raw
}

# Settle the merge `merge start` opened: commit it, or hand back what the
# coder must fix.
#
# Prints {"feedback": [...]}, each entry a {"title", "body"} for the coder.
# With an empty MESSAGE, or no merge open, it is empty and nothing is
# committed. A merge that conflicted gives one entry to resolve it, and one
# that merged cleanly but failed a check in the run state's failures gives
# one entry to fix what it broke; both leave the merge open. A clean merge
# every check passed on is committed. Nothing is pushed. --remote names the
# branch `merge start` merged, in the messages.
export def "main merge settle" [
  message: string # the commit message `merge start` was given; empty does nothing
  conflicted: bool # whether the merge conflicted
  --remote: string = "origin/main" # the remote branch `merge start` merged in
] {
  let top = root
  if ($message | str trim | is-empty) or not (merging $top) {
    print --stderr $"No merge of ($remote) is open; nothing to settle."
    return ({ feedback: [] } | to json --raw)
  }
  let files = git-files $top diff --name-only --diff-filter=U
  if $conflicted or ($files | is-not-empty) {
    return ({ feedback: [(conflict-feedback $files $remote)] } | to json --raw)
  }
  let names = lr-get-state failures | where {|f| ($f.status? | default failed) == failed } | get name
  if ($names | is-not-empty) {
    return ({ feedback: [(broken-feedback $names $remote)] } | to json --raw)
  }
  commit-merge $top $remote
  { feedback: [] } | to json --raw
}
