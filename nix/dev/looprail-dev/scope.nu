# A task scoped into waves of tasks that can be worked on at the same time,
# for .agents/looprails/plan-waves.toml.
use looprail_state_handlers.nu *
use ticket.nu [issue-text areas]
use shared.nu [root]

# Commands for scoping a task into waves of parallel tasks.
export def "main scope" [] { help main scope }

const types = [feature bug chore]

# Fails with MSG and each of PROBLEMS on a line of its own, unless it is empty.
def fail-on [msg: string, problems: list] {
  if ($problems | is-not-empty) {
    error make --unspanned { msg: ([$msg ...($problems | each {|p| $"- ($p)" })] | str join "\n") }
  }
}

# Read the task to scope: TASK as text, or --issue, an open GitHub issue with
# its comments. Give one of them.
#
# Sets the run state's scoped_task to [{"source", "title", "text"}], the task for
# the planner. Prints {"source": "text" or "#<n>", "title": <the issue's
# title, or the task's first line>}.
export def "main scope read" [
  task: string = "" # the task, as text
  --issue: int = 0 # the number of an open GitHub issue to scope instead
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
  lr-set-state scoped_task ([$work] | to json --raw)
  $work | reject text | to json --raw
}

# VALUE trimmed when it is a string, and "" when it is anything else.
export def text-of [value: any] {
  if ($value | describe) == "string" { $value | str trim } else { "" }
}

# Whether VALUE is a list or a table.
export def is-list [value: any] {
  ($value | describe) =~ '^(list|table)'
}

# What is wrong with a task of the plan, as the planner wrote it. GENERATED
# is what generated-files gives.
def task-problems [task: any, where: string, generated: list] {
  if ($task | describe) !~ '^record' { return [$"($where) is not an object"] }
  mut problems = []
  for f in [id title body] {
    if (text-of ($task | get --optional $f) | is-empty) { $problems ++= [$"($where) has no ($f)"] }
  }
  let type = text-of ($task | get --optional type)
  if $type not-in $types {
    $problems ++= [$"($where) has the type \"($type)\"; use one of ($types | str join ', ')"]
  }
  let area = $task | get --optional area
  if $area != null and (text-of $area) not-in $areas {
    $problems ++= [$"($where) has the area \"(text-of $area)\"; use one of ($areas | str join ', '), or leave it out for repo-quality"]
  }
  let category = text-of ($task | get --optional category)
  if $category not-in [easy hard] {
    $problems ++= [$"($where) has the category \"($category)\"; use easy or hard"]
  }
  let files = $task | get --optional files
  if not (is-list $files) or ($files | is-empty) or ($files | any {|f| text-of $f | is-empty }) {
    $problems ++= [$"($where) must name the files it touches, as a non-empty list of paths"]
  } else {
    $problems ++= (generated-problems $files $where $generated)
  }
  $problems
}

export const manifest_file = "nix/dev/generated-files.toml"

# The files looprail-dev gen writes, each with the source to name in its
# place, from the manifest of the checkout at TOP. It is read every time,
# never from beside these sources, which in the store date from when the
# shell was built. A folder ends in /, and counts as every file in it. The
# manifest's marked files are left out: a plan may name them.
export def generated-files [top: path] {
  let file = $top | path join $manifest_file
  if not ($file | path exists) {
    error make --unspanned { msg: $"($manifest_file) is missing from ($top)." }
  }
  let data = try { open --raw $file | from toml } catch {|e|
    error make --unspanned { msg: $"($manifest_file) is not valid TOML: ($e.msg)" }
  }
  let entries = $data | get --optional generated
  if not (is-list $entries) or ($entries | is-empty) or ($entries | any {|g| ($g | describe) !~ '^record' or (text-of ($g | get --optional path) | is-empty) or (text-of ($g | get --optional source) | is-empty) }) {
    error make --unspanned { msg: $"($manifest_file) must list its generated files as [[generated]] entries, each with a path and a source." }
  }
  $entries | select path source
}

# The entry of GENERATED, what generated-files gives, that PATH names, or
# null: a generated file named by its path from the repo root or by its bare
# name, or a file in a generated folder.
export def generated-file [path: string, generated: list] {
  let p = clean-path $path
  $generated | where {|g|
    let g_path = clean-path $g.path
    let bare = not ($g.path | str ends-with "/") and $p == ($g_path | path basename)
    $p == $g_path or $bare or ($p | str starts-with $"($g_path)/")
  } | get --optional 0
}

# What is wrong with FILES, a task's, that WHERE names: one problem per
# file of GENERATED it names, saying which source to name instead.
export def generated-problems [files: list, where: string, generated: list] {
  $files | each {|f|
    let g = generated-file $f $generated
    if $g != null {
      $"($where) names ($f), which looprail-dev gen writes: name the source it is generated from instead, ($g.source)"
    }
  } | compact
}

# What is wrong with a wave of the plan. GENERATED is what generated-files
# gives.
def wave-problems [wave: any, n: int, generated: list] {
  if ($wave | describe) !~ '^record' { return [$"wave ($n) is not an object"] }
  mut problems = []
  if ($wave | get --optional number) != $n { $problems ++= [$"wave ($n) is numbered ($wave | get --optional number); waves are numbered from 1 in order"] }
  for f in [title goal] {
    if (text-of ($wave | get --optional $f) | is-empty) { $problems ++= [$"wave ($n) has no ($f)"] }
  }
  let tasks = $wave | get --optional tasks
  if not (is-list $tasks) or ($tasks | is-empty) { return ($problems ++ [$"wave ($n) has no tasks"]) }
  for t in ($tasks | enumerate) {
    $problems ++= (task-problems $t.item $"task ($t.index + 1) of wave ($n)" $generated)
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
# folder a task names counting as every file in it. The generated files are
# those the manifest of this checkout lists.
export def plan-problems [plan: any] {
  if ($plan | describe) !~ '^record' { return ["the plan is not a JSON object"] }
  mut problems = []
  for f in [title summary] {
    if (text-of ($plan | get --optional $f) | is-empty) { $problems ++= [$"the plan has no ($f)"] }
  }
  let waves = $plan | get --optional waves
  if not (is-list $waves) or ($waves | is-empty) { return ($problems ++ ["the plan has no waves"]) }
  let generated = generated-files (root)
  for w in ($waves | enumerate) {
    $problems ++= (wave-problems $w.item ($w.index + 1) $generated)
  }
  $problems
}

# PLAN, a record of its title, summary and waves, when it is valid; fails
# with what is wrong otherwise.
export def checked-plan [plan: record] {
  fail-on "The plan is not valid:" (plan-problems $plan)
  $plan
}

# The plan the planner set in the run state's plan, its waves, with TITLE and
# SUMMARY, the planner's, as one record {"title", "summary", "waves"}.
def state-plan [title: string, summary: string] {
  { title: $title, summary: $summary, waves: (lr-get-state plan | default []) }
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

# Check the plan the planner set in the run state's plan and print it.
#
# The plan is its waves there, with --title and --summary, the planner's. A
# plan that breaks a rule fails, naming what is wrong. With --record it only
# sets the state's plan_problems to what is wrong, empty when nothing is,
# and passes, so the planner can read them once the next run entry fails.
# Otherwise it prints the plan as Markdown on stderr, with a warning under
# "Warnings" for each task far bigger than the others of its wave, which does
# not fail the plan, and prints {"waves": <n>, "tasks": <n>, "plan": <the
# Markdown>, "wave_json": [<each wave of the checked plan as compact JSON>]}.
export def "main scope print" [
  source: string = "text" # where the task came from: text, or #<issue>
  --title: string = "" # the plan's title
  --summary: string = "" # the plan's summary
  --record # only record what is wrong in the state's plan_problems
] {
  let plan = state-plan $title $summary
  if $record {
    let problems = plan-problems $plan
    lr-set-state plan_problems ($problems | to json --raw)
    print $"The plan has ($problems | length) problem\(s\)."
    return
  }
  let plan = checked-plan $plan
  let warnings = size-warnings $plan
  let text = if ($warnings | is-empty) { plan-markdown $plan $source } else {
    [(plan-markdown $plan $source) "## Warnings" ($warnings | each {|w| $"- ($w)" } | str join "\n")] | str join "\n\n"
  }
  print --stderr $text
  let wave_json = $plan.waves | each {|w| $w | to json --raw }
  { waves: ($plan.waves | length), tasks: (task-count $plan), plan: $text, wave_json: $wave_json } | to json --raw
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
# issue, `the plan "<title>"` until it is filed. NESTED is whether the waves
# are merged into the branch of the parent issue instead of main.
def wave-about [plan: record, w: record, parent: string, nested: bool] {
  let landing = if $nested { "merged into the branch of the issue" } else { "on main" }
  $"Wave ($w.number) of ($plan.waves | length) of ($parent). Its tasks are worked on at the same time, once the wave before it is ($landing)."
}

# The line of a task's body that places it in the plan: WAVE is ` (#<n>)`
# once the wave's issue is filed, and PARENT as for wave-about.
def task-about [w: record, t: record, wave: string, parent: string] {
  $"Task ($t.id) of wave ($w.number)($wave) of ($parent)."
}

def plan-ref [plan: record] { $"the plan \"($plan.title)\"" }

def task-key [t: record] { $"task-($t.id)" }

# The issues that file PLAN, as file-issue.toml takes them, each with its
# key: the parent, then each wave and its tasks. Until they are filed, the
# waves and tasks name the plan by its title. With a PARENT_ISSUE, which is not
# 0, that issue is the parent: none is filed, and the waves and tasks name it.
export def plan-issues [plan: record, source: string, parent_issue: int = 0] {
  let from = if $source == "text" { "" } else { $"Scoped from ($source)." }
  let all_tasks = $plan.waves | get tasks | flatten
  let nested = $parent_issue != 0
  let about = if $nested { $"#($parent_issue)" } else { plan-ref $plan }
  let parent = if $nested { [] } else {
    [{ key: "parent", title: $plan.title, body: (sections "## Summary" $plan.summary $from), area: (common-area $all_tasks), type: "feature" }]
  }
  let rest = $plan.waves | each {|w|
    let wave = {
      key: $"wave-($w.number)"
      title: $"Wave ($w.number): ($w.title)"
      body: (sections "## Summary" $w.goal (wave-about $plan $w $about $nested))
      area: (common-area $w.tasks)
      type: "feature"
    }
    let tasks = $w.tasks | each {|t|
      let files = $t.files | each {|f| $"- `($f)`" } | str join "\n"
      {
        key: (task-key $t)
        title: $t.title
        body: (sections "## Summary" $t.body "## Files" $files (task-about $w $t "" $about))
        area: (task-area $t)
        type: $t.type
      }
    }
    [$wave ...$tasks]
  } | flatten
  [...$parent ...$rest]
}

# List the issues that file the plan in the run state, for file-issue.toml:
# a parent issue, one per wave and one per task.
#
# The plan is read as `scope print` reads it. A task's issue takes its type
# (feature, bug or chore) and area (the plan's, else repo-quality); the
# parent and the waves are features, in the area most of their tasks have.
# Empties the state's filed, which plan-waves fills with each issue's number
# in this order. With --parent, the open issue the task was read from, no parent
# is listed: the waves nest under that issue. Prints {"items": [{"key", "title",
# "body", "area", "type"}]}.
export def "main scope issues" [
  source: string = "text" # where the task came from: text, or #<issue>, which the parent names
  --title: string = "" # the plan's title
  --summary: string = "" # the plan's summary
  --parent: int = 0 # the issue to nest the waves under, instead of filing a parent
] {
  let plan = checked-plan (state-plan $title $summary)
  lr-set-state filed "[]"
  { items: (plan-issues $plan $source $parent) } | to json --raw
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
  if $from == $to { return }
  if $edited == $body {
    print --stderr $"#($number)'s body has no \"($from)\" to replace; left as it is."
    return
  }
  ^gh issue edit $number --body $edited | ignore
}

# Link the plan's issues, which file-issue.toml filed and the run state's
# filed holds the numbers of, in the order `scope issues` lists them: each
# wave a sub-issue of the parent, and each task of its wave. The plan is read
# as `scope print` reads it.
#
# Names the parent and the wave by number in the waves' and tasks' bodies,
# and lists every wave and task in the parent's. Prints {"url": <the parent's
# URL>, "waves": <the task issues, commas between tasks and semicolons
# between waves, such as 16,17;19,20,21>, "wave_issues": <the wave issues in
# wave order, semicolons between them, such as 15;18>}. With --parent, `scope issues` filed
# no parent: the waves become sub-issues of that issue, which gains the list of
# its waves and tasks and is left open.
export def "main scope link" [
  source: string = "text" # where the task came from: text, or #<issue>
  --title: string = "" # the plan's title
  --summary: string = "" # the plan's summary
  --parent: int = 0 # the issue the waves nest under, as given to `scope issues`
] {
  let plan = checked-plan (state-plan $title $summary)
  let nested = $parent != 0
  let about = if $nested { $"#($parent)" } else { plan-ref $plan }
  let keys = plan-issues $plan $source $parent | get key
  let filed = lr-get-state filed | default []
  if ($filed | length) != ($keys | length) {
    error make --unspanned { msg: $"The plan has ($keys | length) issues, but ($filed | length) were filed." }
  }
  let numbers = $keys | zip $filed | each {|p| { $p.0: $p.1 } } | into record
  let parent = if $nested { $parent } else { $numbers | get parent }
  let waves = $plan.waves | each {|w|
    let wave = $numbers | get $"wave-($w.number)"
    add-sub-issue $parent $wave
    edit-body $wave (wave-about $plan $w $about $nested) (wave-about $plan $w $"#($parent)" $nested)
    let tasks = $w.tasks | each {|t|
      let task = $numbers | get (task-key $t)
      add-sub-issue $wave $task
      edit-body $task (task-about $w $t "" $about) (task-about $w $t $" \(#($wave)\)" $"#($parent)")
      { number: $task, id: $t.id, title: $t.title }
    }
    print --stderr $"Linked #($wave) with ($tasks | length) tasks."
    { number: $wave, title: $"Wave ($w.number): ($w.title)", tasks: $tasks }
  }
  let overview = $waves | each {|w|
    [$"- #($w.number) ($w.title)" ...($w.tasks | each {|t| $"  - #($t.number) ($t.id) ($t.title)" })]
  } | flatten | str join "\n"
  edit-body $parent "" (sections "## Waves" $overview) --before "## Related issues"
  let url = ^gh issue view $parent --json url | from json | get url
  print --stderr $"Linked ($url)."
  { url: $url, ...(link-lists $waves) } | to json --raw
}

# What `scope link` prints of WAVES, the linked waves in order, each
# {"number", "tasks": [{"number"}]}: {"waves": <the task issues, commas between
# tasks and semicolons between waves>, "wave_issues": <the wave issues,
# semicolons between them>}.
export def link-lists [waves: list] {
  {
    waves: ($waves | each {|w| $w.tasks | get number | str join "," } | str join ";")
    wave_issues: ($waves | get number | str join ";")
  }
}
