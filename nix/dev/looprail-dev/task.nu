# Setting up a checkout for a coding task.
use shared.nu *

# Commands for the coder's task.
export def "main task" [] { help main task }

# The notes the looprail that runs implement.toml hands on in TEXT, its
# notes input: a JSON list of {"from", "text"}, from merge or review. Blank
# text is none. Fails, naming the entry, on any other shape.
def handed-notes [text: string] {
  if ($text | str trim | is-empty) { return [] }
  let parsed = try { $text | from json --strict } catch {|e|
    error make --unspanned { msg: $"--notes is not valid JSON: ($e.msg)" }
  }
  if ($parsed | describe) !~ '^(list|table)' {
    error make --unspanned { msg: $"--notes must be a JSON list: (json-cut $parsed)" }
  }
  for e in ($parsed | enumerate) {
    if not (record-of $e.item [from text]) or $e.item.from not-in [merge review] {
      error make --unspanned { msg: $"The note ($e.index) is not a record with from, merge or review, and a string text: (json-cut $e.item)" }
    }
  }
  $parsed | each {|n| { from: $n.from, text: $n.text } }
}

# Set the implement loop's state for the coder and record where the checkout
# starts.
#
# The task itself reaches the coder through its brief. The run state's
# notes, the feedback on work already done, a list of {"from", "text"}, gets
# FEEDBACK (from "input"), then the entries of NOTES, the feedback a merge of
# origin/main or a review left, as the looprail that runs this one hands them
# on; blank texts are left out, so it is empty when there is none. It empties
# the state's blocked and test_failure, and empties the checkout's scratch
# folder, which looprail-dev then uses as TMPDIR and GOTMPDIR. Prints
# {"base": <tree>, "tmpdir": <folder>}: the checkout's tree before the coder
# starts, for `looprail-dev diff compute`, and the scratch folder.
export def "main task init" [
  --feedback: string = "" # review feedback on work already done in the checkout
  --notes: string = "[]" # implement.toml's handed_notes, the feedback handed on, as a JSON list of {"from", "text"}, from merge or review
] {
  let top = root
  let notes = [{ from: input, text: $feedback } ...(handed-notes $notes)]
  | where {|n| $n.text | str trim | is-not-empty }
  state-set notes $notes
  state-set blocked ""
  state-set test_failure []
  let scratch = scratch-dir $top
  rm --recursive --force $scratch
  mkdir $scratch
  { base: (snapshot $top), tmpdir: $scratch } | to json --raw
}

# The run state's lists of feedback for the coder that `task round` hands on.
const feedback_lists = [merge_feedback review_feedback]

# Hand implement.toml this round's inputs, with the feedback the run state
# holds.
#
# The run state's merge_feedback and review_feedback, lists of {"from",
# "text"} that `merge settle` and `review feedback` set, become the item's
# handed_notes, the JSON text implement.toml takes as that input, and are
# then emptied, so a later round gets only the feedback found after it. A
# state that declares only one of them has only that one read. Prints
# {"items": [{"task", "worktree", "feedback", "handed_notes"}]}: one item,
# or, with --noted, none when the state held no feedback.
export def "main task round" [
  --task: string = "" # the task the checkout's change implements
  --worktree: string = "." # the checkout, as implement.toml takes it
  --feedback: string = "" # review feedback on work already done, handed on as it is
  --noted # hand on no item when the state holds no feedback
] {
  let held = $feedback_lists | where {|name| (state-get $name) != null }
  let notes = $held | each {|name| state-get $name } | flatten
  for name in $held { state-set $name [] }
  if $noted and ($notes | is-empty) { return ({ items: [] } | to json --raw) }
  let task = if ($task | str trim | is-empty) { "No task was given for this branch's change: fix only the feedback." } else { $task }
  { items: [{ task: $task, worktree: $worktree, feedback: $feedback, handed_notes: ($notes | to json --raw) }] } | to json --raw
}

# Fail while the run state's list NAME holds feedback for the coder, for a
# gate.
#
# NAME is a list of {"from", "text"}, such as the merge_feedback `merge
# settle` sets or the review_feedback `review feedback` sets. When it is not
# empty this prints each text on stderr and exits 1, so the gate sends the
# run back to the coder; empty or missing, it passes.
export def "main task feedback" [
  name: string # the run state's list of feedback
] {
  let notes = state-get $name | default []
  if ($notes | is-empty) { return }
  print --stderr $"The run state's ($name) holds feedback for the coder:\n"
  $notes | each {|n| print --stderr $n.text }
  exit 1
}

# Lines of each failure's output the fixer's brief keeps, from its end.
const report_lines = 100

# Characters every failure's output in one report keeps at most, shared
# evenly between them, so the report, which verify.toml hands implement.toml
# as an input, stays far below the size of one command argument.
const report_chars = 65536

# What failed, as text for the fixer's brief: per failure a heading with its
# name, then the end of its report: its last lines, and at most its share of
# the report's characters.
export def failure-report [found: list] {
  if ($found | is-empty) { return "" }
  let share = $report_chars // ($found | length)
  $found | each {|f|
    let lines = $f.report | lines
    let kept = $lines | last $report_lines | str join "\n"
    let size = $kept | str length
    let text = if $size > $share { $kept | str substring ($size - $share).. } else { $kept }
    let cut = if $size > $share {
      $", the last ($share) characters of its ($lines | length) lines"
    } else if ($lines | length) > $report_lines {
      $", the last ($report_lines) of its ($lines | length) lines"
    } else { "" }
    $"## ($f.name)($cut)\n\n($text)"
  } | str join "\n\n"
}

# The failures of this round: the checks', the run state's failures (see
# check-failures), then the tests', its test_failure. Each is {"name",
# "report"}.
export def round-failures [] {
  (check-failures (state-get failures)) ++ (state-get test_failure | default [])
}

# List what failed on the coder's last change, for the implement loop.
#
# The checks' failures are the run state's failures, which `check <name>
# --state` appends to, and the tests' failure its test_failure, which `test
# all --state` sets; both are read from $LOOPRAIL_STATE, never from the
# command line, so a long report fits. Prints {"failures": [{"name",
# "report"}]}. With --exit-code it also prints each report on stderr and
# exits 1 when anything failed, for the gate. With --report it prints only
# {"failed": <whether anything failed>, "report": <text>}: the report holds
# each failure's name and the end of its output, and is empty when nothing
# failed. The implement loop hands it to its fixer's brief.
export def "main task failures" [
  --exit-code # exit 1 when a check or the tests failed
  --report # print only whether anything failed and the failures as text for the fixer's brief
] {
  let found = round-failures
  if $report { return ({ failed: ($found | is-not-empty), report: (failure-report $found) } | to json --raw) }
  let json = { failures: $found } | to json --raw
  if $exit_code and ($found | is-not-empty) {
    print $json
    $found | each {|f| print --stderr $f.report }
    exit 1
  }
  $json
}

# The fix a coder gets for what FOUND, the failures, lists.
def broken-feedback [found: list] {
  [
    $"Every check and the tests ran on this checkout, and these failed: ($found | get name | str join ', '). Fix what each reports, and nothing else; `looprail-dev check <name>` runs one check and shows its output."
    (failure-report $found)
  ] | str join "\n\n"
}

# List the fix for the checks and tests that failed, for a looprail's for_each.
#
# The run state's failures and test_failure are read as `task failures` reads
# them. Prints {"broken": [...]}: one item when a check or the tests failed,
# with --task, the task the branch implements, the fix as `feedback`, naming
# each failure with the end of its output, and the checkout as `worktree`,
# the inputs implement.toml takes; empty otherwise.
export def "main task broken" [
  --task: string = "" # the task the branch implements
] {
  let top = root
  let found = round-failures
  let task = if ($task | str trim | is-empty) { "No task was given for this branch's change: fix only what the feedback names." } else { $task }
  let broken = if ($found | is-empty) { [] } else { [{ task: $task, feedback: (broken-feedback $found), worktree: $top }] }
  { broken: $broken } | to json --raw
}

# Fail when the coder stopped for a person, for the implement loop's gate.
#
# A coder whose task it must not do sets the run state's blocked to what it
# needs and why, and ends its step. This prints it on stderr and exits 1, so
# the gate fails and the run asks a person with its text. With blocked empty
# it prints nothing and passes.
export def "main task blocked" [] {
  let note = state-get blocked | default "" | into string
  if ($note | str trim | is-empty) { return }
  print --stderr "The coder stopped and asks for help:\n"
  print --stderr $note
  exit 1
}
