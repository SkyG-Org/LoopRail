# Tasks worked on at once, each in its own worktree, then merged in order into one branch.
use shared.nu *
use worktree.nu [add-worktree worktrees-at]
use scope.nu [paths-overlap generated-file]

# Commands for tasks worked on at once and merged into one branch.
export def "main parallel" [] { help main parallel }

const categories = [easy hard]

def tasks-file [top: path] { $top | path join .tmp parallel tasks.json }

def first-line [text: string] {
  $text | lines | where {|l| $l | str trim | is-not-empty } | first | str replace --regex '^#+\s*' '' | str trim | str substring 0..71
}

# TASKS, a JSON list of {"task", "category", "id"?, "files"?}, as the items
# the parallel-implement steps take: each with its own branch BRANCH--<id>
# from BRANCH, and its worktree under ROOT. A task with no id gets its place in
# the list, from 1. A task with files, the paths it owns (a folder ending in
# / for every file in it), has them listed after its text, with the files the
# other tasks own, which it is not to change.
export def parse-tasks [tasks: string, branch: string, root: string] {
  let parsed = try { $tasks | from json } catch {|e|
    error make --unspanned { msg: $"tasks is not valid JSON: ($e.msg)" }
  }
  if ($parsed | describe) !~ '^(list|table)' or ($parsed | is-empty) {
    error make --unspanned { msg: "tasks must be a non-empty JSON list of {\"task\", \"category\"}." }
  }
  if ($parsed | length) > 50 {
    error make --unspanned { msg: $"At most 50 tasks, got ($parsed | length)." }
  }
  let items = $parsed | enumerate | each {|t|
    let where = $"task ($t.index + 1)"
    if ($t.item | describe) !~ '^record' { error make --unspanned { msg: $"($where) is not an object" } }
    let text = $t.item | get --optional task | default ""
    if ($text | describe) != "string" or ($text | str trim | is-empty) {
      error make --unspanned { msg: $"($where) has no task" }
    }
    let category = $t.item | get --optional category
    if $category not-in $categories {
      error make --unspanned { msg: $"($where) has the category \"($category)\"; use one of ($categories | str join ', ')" }
    }
    let files = $t.item | get --optional files | default []
    if ($files | describe) !~ '^list' or ($files | any {|f| ($f | describe) != "string" or ($f | str trim | is-empty) }) {
      error make --unspanned { msg: $"($where) has files that are not a list of paths" }
    }
    let id = sanitize-branch ($t.item | get --optional id | default ($t.index + 1) | into string)
    let task_branch = $"($branch)--($id)"
    {
      id: $id, title: (first-line $text), task: $text, category: $category, files: $files
      branch: $task_branch, base: $branch, worktrees_root: $root
      worktree: ($root | path join (sanitize-branch $task_branch))
    }
  }
  let doubled = $items | group-by id | items {|id, rows| if ($rows | length) > 1 { $id } } | compact
  if ($doubled | is-not-empty) {
    error make --unspanned { msg: $"Two tasks share the id ($doubled | str join ', '); give each its own." }
  }
  $items | each {|t| $t | update task (owned-text $t $items) }
}

const owns_heading = "## The files this task owns"

# TASK's text, with the files it owns and those the other tasks of ITEMS own
# after it, when it has files.
def owned-text [task: record, items: list] {
  if ($task.files | is-empty) { return $task.task }
  let others = $items | where {|o| $o.id != $task.id } | each {|o| $o.files | each {|f| $"- `($f)` \(task ($o.id)\)" } } | flatten
  let owns = [$owns_heading ($task.files | each {|f| $"- `($f)`" } | str join "\n")]
  let rest = if ($others | is-empty) { [] } else {
    ["## The files the other tasks own" "Other tasks change these files at the same time. Do not change them; if you must, change as little as you can and say why in your summary." ($others | str join "\n")]
  }
  [$task.task ...$owns ...$rest] | str join "\n\n"
}

# TASK's text as it was given, without the files parse-tasks listed after it.
def given-text [task: record] {
  $task.task | split row $"\n\n($owns_heading)\n" | first
}

# The task the branch implements once every task in ITEMS is merged into it.
def branch-task [items: list] {
  let parts = $items | each {|t| $"## Task ($t.id)\n\n(given-text $t)" }
  ["This branch merges these tasks, each worked on at the same time on its own branch." ...$parts] | str join "\n\n"
}

# Make BRANCH's worktree, and plan a worktree and branch from it for each task.
#
# The worktree is ROOT/<sanitized BRANCH>, made from origin/main, or kept when
# an earlier run made it. The tasks are saved, with their worktrees' real
# absolute paths, to its .tmp/parallel/tasks.json for `parallel merge`. Prints
# {"worktree": <BRANCH's worktree>, "items": [{"id", "title", "task",
# "category", "files", "branch", "base", "worktrees_root", "worktree"}], "checkout":
# [{"worktree", "task"}]}: the tasks in the order they merge, and one item
# with BRANCH's worktree and every task as one, for the looprail that checks
# the branch once they are merged.
export def "main parallel plan" [
  tasks: string # a JSON list of {"task", "category": "easy" or "hard", "id"?, "files"?}
  branch: string # the branch every task merges into
  root: string = ".worktrees" # the folder the worktrees live in
] {
  let items = parse-tasks $tasks $branch $root
  let worktree = add-worktree $branch $root "origin/main"
  let file = tasks-file ($worktree | path expand)
  mkdir ($file | path dirname)
  # ROOT exists now, so expanding it resolves its links to the real path git reports.
  let real_root = $root | path expand
  $items | insert dir {|t| $real_root | path join ($t.worktree | path basename) } | to json | save --raw --force $file
  { worktree: $worktree, items: $items, checkout: [{ worktree: $worktree, task: (branch-task $items) }] } | to json --raw
}

def load-tasks [top: path] {
  let file = tasks-file $top
  if not ($file | path exists) {
    error make --unspanned { msg: $"($file) is missing: run looprail-dev parallel plan first." }
  }
  open --raw $file | from json
}

def rev [top: path, ref: string] {
  let result = ^git -C $top rev-parse -q --verify $"($ref)^{commit}" | complete
  if $result.exit_code == 0 { $result.stdout | str trim } else { null }
}

def merged-into-head [top: path, branch: string] {
  (rev $top $branch) != null and (^git -C $top merge-base --is-ancestor $branch HEAD | complete).exit_code == 0
}

def commit-task [task: record] {
  if not ($task.dir | path exists) { return }
  ^git -C $task.dir add --all
  if (^git -C $task.dir diff --cached --quiet | complete).exit_code == 0 { return }
  ^git -C $task.dir commit --quiet --no-verify -m $task.title
  print --stderr $"Committed task ($task.id): ($task.title)."
}

def task-name [task: record] { $"($task.id): ($task.title)" }

# The merge that stops on a conflict: it appends {"task", "files"} to the run
# state's conflicts, in a run, and prints merge's outputs.
def conflict [task: record, files: list<string>] {
  state-append conflicts [{ task: (task-name $task), files: $files }]
  { conflicted: true, task: (task-name $task), files: $files } | to json --raw
}

# The files of CHANGED that no path of FILES covers, a folder covering every
# file in it. A generated file is never a stray: no task may name one, and
# looprail-dev gen rewrites it, so it is never merged by hand.
export def stray-files [changed: list<string>, files: list<string>] {
  $changed | where {|c| (generated-file $c) == null and not ($files | any {|f| paths-overlap $f $c }) }
}

# The files TASK's worktree changed against its base, committed or not, and
# the ones it added that Git does not ignore. Empty when its worktree is gone.
def task-changes [task: record] {
  if not ($task.dir | path exists) { return [] }
  let base = ^git -C $task.dir merge-base $task.base HEAD | complete
  if $base.exit_code != 0 { return [] }
  changed-files $task.dir ($base.stdout | str trim)
}

# Record the files each task changed that its files do not cover.
#
# Run in BRANCH's worktree, after the tasks are implemented and before they
# merge. A task with files whose worktree changed a file, committed or not,
# that none of them covers and that looprail-dev gen does not write, against
# where its branch left BRANCH, is appended as {"task", "files"} to the run state's strays, in a run. Prints a
# line saying which tasks strayed. Strays never fail it.
export def "main parallel strays" [] {
  let strays = load-tasks (root) | where {|t| ($t | get --optional files | default []) | is-not-empty } | each {|t|
    let files = stray-files (task-changes $t) $t.files
    if ($files | is-not-empty) { { task: (task-name $t), files: $files } }
  } | compact
  state-append strays $strays
  if ($strays | is-empty) {
    "No task changed a file outside its files."
  } else {
    let named = $strays | each {|s| $"($s.task) with ($s.files | length) files" } | str join "; "
    $"Tasks that changed files outside their files: ($named)."
  }
}

# Print the run state's strays and conflicts as {"overlaps": <text>}, the
# text being {"strays", "conflicts"} as JSON. A shell command can take that
# text as one word, as `wave overlaps` does, where a list of objects fails to
# render. A list the state lacks, or no state at all, is empty.
export def "main parallel overlaps" [] {
  let file = $env.LOOPRAIL_STATE? | default ""
  let text = if ($file | is-not-empty) and ($file | path exists) { open --raw $file | str trim } else { "" }
  let state = if ($text | is-empty) { {} } else { $text | from json }
  let overlaps = {
    strays: ($state | get --optional strays | default [])
    conflicts: ($state | get --optional conflicts | default [])
  }
  { overlaps: ($overlaps | to json --raw) } | to json --raw
}

# Commit each task's worktree and merge its branch, in order, into this branch.
#
# Run in BRANCH's worktree. A merge left open with every conflict resolved is
# committed first. Each task's worktree is committed with the task's first line
# when anything changed in it, and its branch merged with a merge commit unless
# it is merged already. A merge that conflicts is left open and stops the rest,
# and is appended as {"task", "files"} to the run state's conflicts, in a run.
# Prints {"conflicted": <bool>, "task": <the task whose merge conflicted, or
# empty>, "files": [<its conflicted files>]}.
export def "main parallel merge" [] {
  let top = root
  let tasks = load-tasks $top
  if (merging $top) {
    let files = git-files $top diff --name-only --diff-filter=U
    let head = rev $top MERGE_HEAD
    let open = $tasks | where {|t| (rev $top $t.branch) == $head }
    if ($files | is-not-empty) {
      let task = if ($open | is-empty) { { id: "?", title: "an open merge" } } else { $open.0 }
      return (conflict $task $files)
    }
    ^git -C $top add --all
    ^git -C $top commit --quiet --no-verify --no-edit
    print --stderr "Committed the resolved merge."
  }
  for task in $tasks {
    commit-task $task
    if (merged-into-head $top $task.branch) { continue }
    let merge = ^git -C $top merge --no-ff --no-verify --no-edit -m $"Merge task ($task.id): ($task.title)" $task.branch | complete
    print --stderr --no-newline $merge.stdout $merge.stderr
    let files = git-files $top diff --name-only --diff-filter=U
    if ($files | is-not-empty) { return (conflict $task $files) }
    if $merge.exit_code != 0 {
      error make --unspanned { msg: $"git merge ($task.branch) failed: exit status ($merge.exit_code)" }
    }
  }
  { conflicted: false, task: "", files: [] } | to json --raw
}

# Exit 1 while a merge is open or a task's branch is not merged into this branch.
export def "main parallel merged" [] {
  let top = root
  if (merging $top) {
    print "A merge is still open."
    exit 1
  }
  let left = load-tasks $top | where {|t| not (merged-into-head $top $t.branch) }
  if ($left | is-not-empty) {
    print $"Not merged yet: ($left | get branch | str join ', ')."
    exit 1
  }
  print "Every task is merged."
}

# Remove each task's worktree and branch, once its branch is merged into this one.
#
# Run in BRANCH's worktree. A task whose branch is not merged keeps both. The
# branch is deleted with git branch -d from this worktree, so nothing is forced.
export def "main parallel cleanup" [] {
  let top = root
  for task in (load-tasks $top) {
    if (rev $top $task.branch) == null { continue }
    if not (merged-into-head $top $task.branch) {
      print --stderr $"($task.branch) is not merged; ($task.worktree) is kept."
      continue
    }
    let found = worktrees-at $task.dir
    if ($found | is-not-empty) { git-locked -C $top worktree remove $found.0.path | ignore }
    git-locked -C $top branch -d $task.branch | ignore
  }
  rm --force (tasks-file $top)
}
