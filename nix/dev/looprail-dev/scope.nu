# A task scoped into waves of tasks that can be worked on at the same time.
use shared.nu *
use ticket.nu [issue-text]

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

def text-of [value: any] {
  if ($value | describe) == "string" { $value | str trim } else { "" }
}

def is-list [value: any] {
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
  let category = text-of ($task | get --optional category)
  if $category not-in [easy hard] {
    $problems ++= [$"($where) has the category \"($category)\"; use easy or hard"]
  }
  let files = $task | get --optional files
  if not (is-list $files) or ($files | is-empty) or ($files | any {|f| text-of $f | is-empty }) {
    $problems ++= [$"($where) must name the files it touches, as a non-empty list of paths"]
  }
  $problems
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
# or hard) and the files it touches, and no file in two tasks of one wave,
# a folder a task names counting as every file in it.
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

# The plan as Markdown: the summary, then each wave with its tasks.
export def plan-markdown [plan: record, source: string] {
  let from = if $source == "text" { "" } else { $"Scoped from ($source)." }
  let waves = $plan.waves | each {|w|
    let tasks = $w.tasks | each {|t|
      [$"### ($t.id) ($t.title)" $"Type: ($t.type). Category: ($t.category). Files: ($t.files | each {|f| $'`($f)`' } | str join ', ')" $t.body] | str join "\n\n"
    }
    [$"## Wave ($w.number): ($w.title)" $w.goal ...$tasks] | str join "\n\n"
  }
  let count = $"($plan.waves | length) waves, (task-count $plan) tasks. The tasks of a wave are worked on at the same time; a wave starts once the wave before it is on main."
  [$"# ($plan.title)" $plan.summary $from $count ...$waves] | where {|p| $p | is-not-empty } | str join "\n\n"
}

# Check the plan the planner wrote to plan.json in the scope folder and print it.
#
# Writes it as Markdown to plan.md beside it and prints it. A plan that is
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
  let text = plan-markdown $plan $source
  let file = $dir | path join plan.md
  $text | save --raw --force $file
  print --stderr $text
  { file: $file, waves: ($plan.waves | length), tasks: (task-count $plan), plan: $text } | to json --raw
}

def issue-number [url: string] { $url | path basename | into int }

def file-issue [title: string, body: string, type: string] {
  let url = ^gh issue create --title $title --label $type --type ($types | get $type) --body $body | str trim | lines | last
  { number: (issue-number $url), url: $url }
}

def add-sub-issue [parent: int, child: int] {
  let ids = [$parent $child] | each {|n| ^gh issue view $n --json id | from json | get id }
  ^gh api graphql -f 'query=mutation($parent: ID!, $child: ID!) { addSubIssue(input: { issueId: $parent, subIssueId: $child }) { issue { number } } }' -F $"parent=($ids.0)" -F $"child=($ids.1)" | ignore
}

def sections [...parts: string] {
  $parts | where {|p| $p | is-not-empty } | str join "\n\n"
}

# File the plan in the scope folder's plan.json as GitHub issues: a parent issue, a
# sub-issue of it per wave, and a sub-issue of the wave's per task.
#
# A task's issue gets its type as label and issue type (feature, bug or
# chore); the parent and the waves are features. The parent's body links
# every wave and task. Prints {"url": <the parent's URL>, "waves": <the task
# issues as wave-tickets takes them, such as 16,17;19,20,21>}.
export def "main scope issues" [
  source: string = "text" # where the task came from: text, or #<issue>, which the parent names
  --dir: string = "" # the scope folder; empty uses the run's own
] {
  let plan = load-plan (scope-dir $dir)
  let from = if $source == "text" { "" } else { $"Scoped from ($source)." }
  let parent = file-issue $plan.title (sections "## Summary" $plan.summary $from) "feature"
  print --stderr $"Filed ($parent.url)."
  let waves = $plan.waves | each {|w|
    let about = $"Wave ($w.number) of ($plan.waves | length) of #($parent.number). Its tasks are worked on at the same time, once the wave before it is on main."
    let wave = file-issue $"Wave ($w.number): ($w.title)" (sections "## Summary" $w.goal $about) "feature"
    add-sub-issue $parent.number $wave.number
    let tasks = $w.tasks | each {|t|
      let files = $t.files | each {|f| $"- `($f)`" } | str join "\n"
      let body = sections "## Summary" $t.body "## Files" $files $"Task ($t.id) of wave ($w.number) \(#($wave.number)\) of #($parent.number)."
      let task = file-issue $t.title $body $t.type
      add-sub-issue $wave.number $task.number
      { number: $task.number, id: $t.id, title: $t.title }
    }
    print --stderr $"Filed ($wave.url) with ($tasks | length) tasks."
    { number: $wave.number, title: $"Wave ($w.number): ($w.title)", tasks: $tasks }
  }
  let overview = $waves | each {|w|
    [$"- #($w.number) ($w.title)" ...($w.tasks | each {|t| $"  - #($t.number) ($t.id) ($t.title)" })]
  } | flatten | str join "\n"
  ^gh issue edit $parent.number --body (sections "## Summary" $plan.summary $from "## Waves" $overview) | ignore
  { url: $parent.url, waves: ($waves | each {|w| $w.tasks | get number | str join "," } | str join ";") } | to json --raw
}
