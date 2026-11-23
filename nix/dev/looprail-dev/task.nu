# Setting up a checkout for a coding task.
use shared.nu *
use check.nu [failures]

# Commands for the coder's task.
export def "main task" [] { help main task }

# Write the feedback for the coder and record where the checkout starts.
#
# The task itself reaches the coder through its brief, so none is written
# here, and a task.md an older looprail-dev left is removed. The feedback,
# written to .tmp/task/feedback.md, is FEEDBACK followed by the task `merge settle` left
# for a merge of origin/main (.tmp/merge/feedback.md) and the must_fix
# findings of the last review (.tmp/review/findings.md), both of which it
# takes over; with none, an old feedback.md is removed. It also removes the
# blocked file (.tmp/task/blocked.md), the check failure and flaky files and
# the test failure file of earlier runs, and empties the checkout's scratch
# folder, which looprail-dev then uses as TMPDIR and GOTMPDIR. Prints {"base": <tree>, "tmpdir": <folder>}: the
# checkout's tree before the coder starts, for `looprail-dev diff compute`,
# and the scratch folder.
export def "main task init" [
  --feedback: string = "" # review feedback on work already done in the checkout
] {
  let top = root
  let dir = $top | path join .tmp task
  mkdir $dir
  rm --force ($dir | path join task.md)
  let taken = [(merge-feedback-file $top) (findings-file $top)]
  let notes = [$feedback ...($taken | each {|f| if ($f | path exists) { open --raw $f } else { "" } })] | where {|t| $t | str trim | is-not-empty } | str join "\n\n"
  let file = $dir | path join feedback.md
  if ($notes | is-empty) { rm --force $file } else { $notes | save --raw --force $file }
  for f in $taken { rm --force $f }
  rm --force (blocked-file $top)
  rm --force (failure-dir $top | path join "*.failure" | into glob)
  rm --force (failure-dir $top | path join "*.flaky" | into glob)
  rm --force (tests-failure-file $top)
  let scratch = scratch-dir $top
  rm --recursive --force $scratch
  mkdir $scratch
  { base: (snapshot $top), tmpdir: $scratch } | to json --raw
}

# Lines of each failure's output the fixer's brief keeps, from its end.
const report_lines = 100

# What failed, as text for the fixer's brief: per failure a heading with its
# name and its file, relative to TOP, then the end of the file.
export def failure-report [top: path, found: list] {
  $found | each {|f|
    let lines = open --raw $f.file | lines
    let cut = if ($lines | length) > $report_lines { $", the last ($report_lines) of its ($lines | length) lines" } else { "" }
    $"## ($f.name), in `($f.file | path relative-to $top)`($cut)\n\n($lines | last $report_lines | str join "\n")"
  } | str join "\n\n"
}

# List what failed on the coder's last change, for the implement loop.
#
# Prints {"failures": [{"name": ..., "file": ...}]}: each check whose
# .tmp/checks/<name>.failure exists, and "tests" when .tmp/tests.failure
# does. With --exit-code it also prints each failure file on stderr and exits
# 1 when anything failed, for the gate. With --report it prints only {"failed":
# <whether anything failed>, "report": <text>}: the report holds each failure's
# name, its file and the end of its output, and is empty when nothing failed.
# The implement loop hands it to its fixer's brief.
export def "main task failures" [
  --exit-code # exit 1 when a check or the tests failed
  --report # print only whether anything failed and the failures as text for the fixer's brief
] {
  let top = root
  let tests = tests-failure-file $top
  let found = (failures $top) ++ (if ($tests | path exists) { [{ name: tests, file: $tests }] } else { [] })
  if $report { return ({ failed: ($found | is-not-empty), report: (failure-report $top $found) } | to json --raw) }
  let json = { failures: $found } | to json --raw
  if $exit_code and ($found | is-not-empty) {
    print $json
    $found | each {|f| print --stderr (open --raw $f.file) }
    exit 1
  }
  $json
}

# The fix a coder gets for what FOUND, the failures, lists.
def broken-feedback [top: path, found: list] {
  [
    $"Every check and the tests ran on this checkout, and these failed: ($found | get name | str join ', '). Fix what each reports, and nothing else; `looprail-dev check <name>` runs one check and shows its output."
    (failure-report $top $found)
  ] | str join "\n\n"
}

# List the fix for the checks and tests that failed, for a looprail's for_each.
#
# Prints {"broken": [...]}: one item when a check or the tests failed (as
# `task failures` lists them), with --task, the task the branch implements, the
# fix as `feedback`, naming each failure with the end of its output, and the
# checkout as `worktree`, the inputs implement.toml takes; empty otherwise.
export def "main task broken" [
  --task: string = "" # the task the branch implements
] {
  let top = root
  let found = main task failures | from json | get failures
  let task = if ($task | str trim | is-empty) { "No task was given for this branch's change: fix only what the feedback names." } else { $task }
  let broken = if ($found | is-empty) { [] } else { [{ task: $task, feedback: (broken-feedback $top $found), worktree: $top }] }
  { broken: $broken } | to json --raw
}

# Fail when the coder stopped for a person, for the implement loop's gate.
#
# A coder whose task it must not do writes what it needs and why to
# .tmp/task/blocked.md and ends its step. This prints that file on stderr and
# exits 1, so the gate fails and the run asks a person with its text. With no
# such file it prints nothing and passes.
export def "main task blocked" [] {
  let file = blocked-file (root)
  if not ($file | path exists) { return }
  print --stderr $"The coder stopped and asks for help, in ($file):\n"
  print --stderr (open --raw $file)
  exit 1
}
