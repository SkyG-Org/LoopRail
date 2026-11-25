# A task scoped into waves of tasks that can be worked on at the same time.
use shared.nu *
use ticket.nu [issue-text]
use issue.nu [areas]

# Commands for scoping a task into waves of parallel tasks.
export def "main scope" [] { help main scope }

# The folder that holds the task and the plan: DIR when given, else the scope
# folder of the run it is a step of, else .tmp/scope. A run of its own keeps
# runs started at the same time from reading or clearing each other's plan.
export def scope-dir [dir: string = ""] {
  if ($dir | is-not-empty) { return ($dir | path expand) }
  let run = $env.LOOPRAIL_CURRENT_RUN_DIR? | default ""
  if ($run | is-not-empty) { return ($run | path join scope) }
  root | path join .tmp scope
}

const types = { feature: "Feature", bug: "Bug", chore: "Task" }

# Read the task to scope: TASK as text, or --issue, an open GitHub issue with
# its comments. Give one of them.
#
# Writes it to task.md in the scope folder (--dir, else the run's own, else
# .tmp/scope) and removes the plan of an earlier run there. Prints {"source":
# "text" or "#<n>", "title": <the issue's title, or the task's first line>,
# "dir": <the scope folder's absolute path>}.
export def "main scope read" [
  task: string = "" # the task, as text
  --issue: int = 0 # the number of an open GitHub issue to scope instead
  --dir: string = "" # the scope folder; empty uses the run's own
] {
  if ($task | str trim | is-empty) == ($issue == 0) {
    error make --unspanned { msg: "Give the task as text, or --issue <n>: one of them, not both." }
  }
  let work = if $issue == 0 {
    let title = $task | lines | where {|l| $l | str trim | is-not-empty } | first | str replace --regex '^#+\s*' '' | str trim | str substring 0..79
    { source: "text", title: $title, text: $task }
  } else {
    let found = ^gh issue view $issue --json number,title,body,comments,state | from json
    if $found.state != "OPEN" {
      error make --unspanned { msg: $"Issue #($issue) is ($found.state | str lowercase), not open." }
    }
    { source: $"#($found.number)", title: $found.title, text: (issue-text $found) }
  }
  let dir = scope-dir $dir
  mkdir $dir
  $work.text | save --raw --force ($dir | path join task.md)
  for name in [plan.json plan.md plan.failure] { rm --force ($dir | path join $name) }
  $work | reject text | insert dir $dir | to json --raw
}

# VALUE trimmed when it is a string, and "" when it is anything else.
export def text-of [value: any] {
  if ($value | describe) == "string" { $value | str trim } else { "" }
}

# Whether VALUE is a list or a table.
export def is-list [value: any] {
  ($value | describe) =~ '^(list|table)'
}

# What is wrong with a task of the plan, as the planner wrote it.
def task-problems [task: any, where: string] {
  if ($task | describe) !~ '^record' { return [$"($where) is not an object"] }
  mut problems = []
  for f in [id title body] {
    if (text-of ($task | get --optional $f) | is-empty) { $problems ++= [$"($where) has no ($f)"] }
  }
  let type = text-of ($task | get --optional type)
  if $type not-in ($types | columns) {
    $problems ++= [$"($where) has the type \"($type)\"; use one of ($types | columns | str join ', ')"]
  }
  let area = $task | get --optional area
  if $area != null and (text-of $area) not-in ($areas | columns) {
    $problems ++= [$"($where) has the area \"(text-of $area)\"; use one of ($areas | columns | str join ', '), or leave it out for repo-quality"]
  }
  let category = text-of ($task | get --optional category)
  if $category not-in [easy hard] {
    $problems ++= [$"($where) has the category \"($category)\"; use easy or hard"]
  }
  let files = $task | get --optional files
  if not (is-list $files) or ($files | is-empty) or ($files | any {|f| text-of $f | is-empty }) {
    $problems ++= [$"($where) must name the files it touches, as a non-empty list of paths"]
  } else {
    $problems ++= (generated-problems $files $where)
  }
  $problems
}

# The files looprail-dev gen writes, each with the source to name in its
# place. A folder ends in /, and counts as every file in it.
const generated = [
  { path: "looprail/PROTOCOL.md", source: "the types in looprail/internal/front/std/" }
  { path: "looprail/MCP.md", source: "looprail/internal/front/mcpserver/" }
  { path: "looprail/looprail.schema.json", source: "looprail/internal/spec/ and looprail/internal/docgen/specdoc/" }
  { path: "docs/spec/", source: "looprail/internal/spec/ (the LRPs in looprail/internal/spec/lrp/) and looprail/internal/docgen/specdoc/" }
  { path: "docs/looprail.html", source: "the docs it is built from" }
]

# The generated file PATH names, or null: a generated file named by its path
# from the repo root or by its bare name, or a file in a generated folder.
export def generated-file [path: string] {
  let p = clean-path $path
  $generated | where {|g|
    let g_path = clean-path $g.path
    let bare = not ($g.path | str ends-with "/") and $p == ($g_path | path basename)
    $p == $g_path or $bare or ($p | str starts-with $"($g_path)/")
  } | get --optional 0
}

# What is wrong with FILES, a task's or a ticket's, that WHERE names: one
# problem per generated file it names, saying which source to name instead.
export def generated-problems [files: list, where: string] {
  $files | each {|f|
    let g = generated-file $f
    if $g != null {
      $"($where) names ($f), which looprail-dev gen writes: name the source it is generated from instead, ($g.source)"
    }
  } | compact
}

# What is wrong with a wave of the plan.
def wave-problems [wave: any, n: int] {
  if ($wave | describe) !~ '^record' { return [$"wave ($n) is not an object"] }
  mut problems = []
  if ($wave | get --optional number) != $n { $problems ++= [$"wave ($n) is numbered ($wave | get --optional number); waves are numbered from 1 in order"] }
  for f in [title goal] {
    if (text-of ($wave | get --optional $f) | is-empty) { $problems ++= [$"wave ($n) has no ($f)"] }
  }
  let tasks = $wave | get --optional tasks
  if not (is-list $tasks) or ($tasks | is-empty) { return ($problems ++ [$"wave ($n) has no tasks"]) }
  for t in ($tasks | enumerate) {
    $problems ++= (task-problems $t.item $"task ($t.index + 1) of wave ($n)")
  }
  if ($problems | is-not-empty) { return $problems }
  $problems ++ (shared-files $tasks | each {|s|
    $"wave ($n): tasks ($s.a) and ($s.b) both touch ($s.files | str join ', '); two tasks of one wave must not touch one file, or a file in a folder the other names, so put one in a later wave or merge them into one task, and say why in the summary"
  })
}

def clean-path [file: string] {
  $file | str trim | str replace --regex '^(\./)+' '' | str replace --regex '/+$' ''
}

# Whether two paths of a plan touch the same file: they are the same, or one
# is a folder that holds the other.
export def paths-overlap [a: string, b: string] {
  let a = clean-path $a
  let b = clean-path $b
  $a == $b or ($b | str starts-with $"($a)/") or ($a | str starts-with $"($b)/")
}

# Each pair of TASKS whose files overlap, as {"a": <id>, "b": <id>, "files":
# [<the overlapping paths of a>]}.
export def shared-files [tasks: list] {
  $tasks | enumerate | each {|x|
    $tasks | skip ($x.index + 1) | each {|y|
      let files = $x.item.files | where {|f| $y.files | any {|g| paths-overlap $f $g } }
      if ($files | is-not-empty) { { a: $x.item.id, b: $y.id, files: $files } }
    } | compact
  } | reduce --fold [] {|pairs, all| $all ++ $pairs }
}

# Everything wrong with a plan, empty when it is valid: a title and a
# summary, waves numbered from 1 in order, each with a title, a goal and
# tasks, each task with an id, a title, a body, a type, a category (easy
# or hard), an area if any, one file-issue.toml takes, and the files it
# touches, none of them generated, and no file in two tasks of one wave, a
# folder a task names counting as every file in it.
export def plan-problems [plan: any] {
  if ($plan | describe) !~ '^record' { return ["the plan is not a JSON object"] }
  mut problems = []
  for f in [title summary] {
    if (text-of ($plan | get --optional $f) | is-empty) { $problems ++= [$"the plan has no ($f)"] }
  }
  let waves = $plan | get --optional waves
  if not (is-list $waves) or ($waves | is-empty) { return ($problems ++ ["the plan has no waves"]) }
  for w in ($waves | enumerate) {
    $problems ++= (wave-problems $w.item ($w.index + 1))
  }
  $problems
}

# The plan the planner wrote to plan.json in the scope folder DIR, checked.
export def load-plan [dir: path] {
  let file = $dir | path join plan.json
  if not ($file | path exists) {
    error make --unspanned { msg: $"($file) is missing: the planner did not write the plan." }
  }
  let plan = try { open --raw $file | from json } catch {|e|
    error make --unspanned { msg: $"($file) is not valid JSON: ($e.msg)" }
  }
  let problems = plan-problems $plan
  if ($problems | is-not-empty) {
    error make --unspanned { msg: ([$"($file) is not a valid plan:" ...($problems | each {|p| $"- ($p)" })] | str join "\n") }
  }
  $plan
}

def task-count [plan: record] { $plan.waves | get tasks | flatten | length }

# A task's area: the one the planner gave it, else repo-quality.
export def task-area [task: record] {
  let area = text-of ($task | get --optional area)
  if ($area | is-empty) { "repo-quality" } else { $area }
}

# The plan as Markdown: the summary, then each wave with its tasks.
export def plan-markdown [plan: record, source: string] {
  let from = if $source == "text" { "" } else { $"Scoped from ($source)." }
  let waves = $plan.waves | each {|w|
    let tasks = $w.tasks | each {|t|
      [$"### ($t.id) ($t.title)" $"Type: ($t.type). Area: (task-area $t). Category: ($t.category). Files: ($t.files | each {|f| $'`($f)`' } | str join ', ')" $t.body] | str join "\n\n"
    }
    [$"## Wave ($w.number): ($w.title)" $w.goal ...$tasks] | str join "\n\n"
  }
  let count = $"($plan.waves | length) waves, (task-count $plan) tasks. The tasks of a wave are worked on at the same time; a wave starts once the wave before it is on main."
  [$"# ($plan.title)" $plan.summary $from $count ...$waves] | where {|p| $p | is-not-empty } | str join "\n\n"
}

# A warning for each task of PLAN that names more than three times the median
# number of files of its wave: a wave takes as long as its slowest task, and
# the biggest is the slowest. A folder counts as one file.
export def size-warnings [plan: record] {
  $plan.waves | each {|w|
    if ($w.tasks | length) < 2 { return [] }
    let median = $w.tasks | each {|t| $t.files | length } | math median
    $w.tasks | where {|t| ($t.files | length) > 3 * $median } | each {|t|
      $"Task ($t.id) names ($t.files | length) files, more than three times the median of wave ($w.number), ($median): it may hold the rest of its wave back, so think of splitting it."
    }
  } | flatten
}

# Check the plan the planner wrote to plan.json in the scope folder and print it.
#
# Writes it as Markdown to plan.md beside it and prints it, with a warning
# under "Warnings" for each task far bigger than the others of its wave,
# which does not fail the plan. A plan that is
# missing or wrong fails, and what is wrong goes to plan.failure there for
# the planner's next turn. Prints {"file": <path>, "waves": <n>,
# "tasks": <n>, "plan": <the Markdown>}.
export def "main scope print" [
  source: string = "text" # where the task came from: text, or #<issue>
  --dir: string = "" # the scope folder; empty uses the run's own
] {
  let dir = scope-dir $dir
  let failure = $dir | path join plan.failure
  let plan = try { load-plan $dir } catch {|e|
    mkdir $dir
    $e.msg | save --raw --force $failure
    error make --unspanned { msg: $e.msg }
  }
  rm --force $failure
  let warnings = size-warnings $plan
  let text = if ($warnings | is-empty) { plan-markdown $plan $source } else {
    [(plan-markdown $plan $source) "## Warnings" ($warnings | each {|w| $"- ($w)" } | str join "\n")] | str join "\n\n"
  }
  let file = $dir | path join plan.md
  $text | save --raw --force $file
  print --stderr $text
  { file: $file, waves: ($plan.waves | length), tasks: (task-count $plan), plan: $text } | to json --raw
}

def add-sub-issue [parent: int, child: int] {
  let ids = [$parent $child] | each {|n| ^gh issue view $n --json id | from json | get id }
  ^gh api graphql -f 'query=mutation($parent: ID!, $child: ID!) { addSubIssue(input: { issueId: $parent, subIssueId: $child }) { issue { number } } }' -F $"parent=($ids.0)" -F $"child=($ids.1)" | ignore
}

def sections [...parts: string] {
  $parts | where {|p| $p | is-not-empty } | str join "\n\n"
}

# The area most of TASKS have, the first of them on a tie.
def common-area [tasks: list] {
  $tasks | each {|t| task-area $t } | uniq --count | sort-by {|a| 0 - $a.count } | first | get value
}

# The line of a wave's body that places it in the plan: PARENT is the parent
# issue, `the plan "<title>"` until it is filed.
def wave-about [plan: record, w: record, parent: string] {
  $"Wave ($w.number) of ($plan.waves | length) of ($parent). Its tasks are worked on at the same time, once the wave before it is on main."
}

# The line of a task's body that places it in the plan: WAVE is ` (#<n>)`
# once the wave's issue is filed, and PARENT as for wave-about.
def task-about [w: record, t: record, wave: string, parent: string] {
  $"Task ($t.id) of wave ($w.number)($wave) of ($parent)."
}

def plan-ref [plan: record] { $"the plan \"($plan.title)\"" }

def task-key [t: record] { $"task-($t.id)" }

def filed-dir [dir: path] { $dir | path join filed }

# The issues that file PLAN, as file-issue.toml takes them, each with the key
# scope filed records its number under: the parent, then each wave and its
# tasks. Until they are filed, the waves and tasks name the plan by its title.
export def plan-issues [plan: record, source: string] {
  let from = if $source == "text" { "" } else { $"Scoped from ($source)." }
  let all_tasks = $plan.waves | get tasks | flatten
  let parent = { key: "parent", title: $plan.title, body: (sections "## Summary" $plan.summary $from), area: (common-area $all_tasks), type: "feature" }
  let rest = $plan.waves | each {|w|
    let wave = {
      key: $"wave-($w.number)"
      title: $"Wave ($w.number): ($w.title)"
      body: (sections "## Summary" $w.goal (wave-about $plan $w (plan-ref $plan)))
      area: (common-area $w.tasks)
      type: "feature"
    }
    let tasks = $w.tasks | each {|t|
      let files = $t.files | each {|f| $"- `($f)`" } | str join "\n"
      {
        key: (task-key $t)
        title: $t.title
        body: (sections "## Summary" $t.body "## Files" $files (task-about $w $t "" (plan-ref $plan)))
        area: (task-area $t)
        type: $t.type
      }
    }
    [$wave ...$tasks]
  } | flatten
  [$parent ...$rest]
}

# List the issues that file the plan in the scope folder's plan.json, for
# file-issue.toml: a parent issue, one per wave and one per task.
#
# A task's issue takes its type (feature, bug or chore) and area (the plan's,
# else repo-quality); the parent and the waves are features, in the area most
# of their tasks have. Clears what an earlier run recorded as filed there.
# Prints {"items": [{"key", "title", "body", "area", "type"}]}.
export def "main scope issues" [
  source: string = "text" # where the task came from: text, or #<issue>, which the parent names
  --dir: string = "" # the scope folder; empty uses the run's own
] {
  let dir = scope-dir $dir
  let plan = load-plan $dir
  rm --recursive --force (filed-dir $dir)
  { items: (plan-issues $plan $source) } | to json --raw
}

# Record the issue file-issue.toml filed for KEY, an item of scope issues, in
# the scope folder, for scope link.
export def "main scope filed" [
  key: string # the item's key: parent, wave-<n> or task-<id>
  number: int # the issue's number
  url: string # the issue's URL
  --dir: string = "" # the scope folder; empty uses the run's own
] {
  let filed = filed-dir (scope-dir $dir)
  mkdir $filed
  { number: $number, url: $url } | to json --raw | save --raw --force ($filed | path join $"($key).json")
}

# Replace FROM with TO in issue NUMBER's body, leaving the rest as filed,
# with the related issues file-issue.toml added.
def edit-body [number: int, from: string, to: string, --before: string = ""] {
  let body = ^gh issue view $number --json body | from json | get body
  let edited = if ($from | is-not-empty) {
    $body | str replace $from $to
  } else if ($before | is-not-empty) and ($body | str contains $before) {
    $body | str replace $before $"($to)\n\n($before)"
  } else {
    $"($body | str trim)\n\n($to)"
  }
  if $edited == $body {
    print --stderr $"#($number)'s body has no \"($from)\" to replace; left as it is."
    return
  }
  ^gh issue edit $number --body $edited | ignore
}

# Link the plan's issues, which file-issue.toml filed and scope filed
# recorded: each wave a sub-issue of the parent, and each task of its wave.
#
# Names the parent and the wave by number in the waves' and tasks' bodies,
# and lists every wave and task in the parent's. Prints {"url": <the parent's
# URL>, "waves": <the task issues as wave-tickets takes them, such as
# 16,17;19,20,21>}.
export def "main scope link" [
  source: string = "text" # where the task came from: text, or #<issue>
  --dir: string = "" # the scope folder; empty uses the run's own
] {
  let dir = scope-dir $dir
  let plan = load-plan $dir
  let filed = filed-dir $dir
  let keys = plan-issues $plan $source | get key
  let missing = $keys | where {|k| not ($filed | path join $"($k).json" | path exists) }
  if ($missing | is-not-empty) {
    error make --unspanned { msg: $"The plan's issues are not all filed: none recorded for ($missing | str join ', ')." }
  }
  let issue = {|key| open --raw ($filed | path join $"($key).json") | from json }
  let parent = do $issue "parent"
  let waves = $plan.waves | each {|w|
    let wave = do $issue $"wave-($w.number)"
    add-sub-issue $parent.number $wave.number
    edit-body $wave.number (wave-about $plan $w (plan-ref $plan)) (wave-about $plan $w $"#($parent.number)")
    let tasks = $w.tasks | each {|t|
      let task = do $issue (task-key $t)
      add-sub-issue $wave.number $task.number
      edit-body $task.number (task-about $w $t "" (plan-ref $plan)) (task-about $w $t $" \(#($wave.number)\)" $"#($parent.number)")
      { number: $task.number, id: $t.id, title: $t.title }
    }
    print --stderr $"Linked ($wave.url) with ($tasks | length) tasks."
    { number: $wave.number, title: $"Wave ($w.number): ($w.title)", tasks: $tasks }
  }
  let overview = $waves | each {|w|
    [$"- #($w.number) ($w.title)" ...($w.tasks | each {|t| $"  - #($t.number) ($t.id) ($t.title)" })]
  } | flatten | str join "\n"
  edit-body $parent.number "" (sections "## Waves" $overview) --before "## Related issues"
  print --stderr $"Linked ($parent.url)."
  { url: $parent.url, waves: ($waves | each {|w| $w.tasks | get number | str join "," } | str join ";") } | to json --raw
}
