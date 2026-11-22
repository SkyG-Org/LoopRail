# Setting up a checkout for a coding task.
use shared.nu *
use check.nu [failures]

# Commands for the coder's task.
export def "main task" [] { help main task }

# Write the task for the coder and record where the checkout starts.
#
# Writes TASK to .tmp/task/task.md. The feedback, written to
# .tmp/task/feedback.md, is FEEDBACK followed by the task `merge settle` left
# for a merge of origin/main (.tmp/merge/feedback.md) and the must_fix
# findings of the last review (.tmp/review/findings.md), both of which it
# takes over; with none, an old feedback.md is removed. It also removes the
# blocked file (.tmp/task/blocked.md), the check failure and flaky files and
# the test failure file of earlier runs, and empties the checkout's scratch
# folder, which looprail-dev then uses as TMPDIR and GOTMPDIR. Prints {"base": <tree>, "tmpdir": <folder>}: the
# checkout's tree before the coder starts, for `looprail-dev diff compute`,
# and the scratch folder.
export def "main task init" [
  task: string # what to build or fix
  --feedback: string = "" # review feedback on work already done in the checkout
] {
  let top = root
  let dir = $top | path join .tmp task
  mkdir $dir
  $task | save --raw --force ($dir | path join task.md)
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

# List what failed on the coder's last change, for the implement loop's gate.
#
# Prints {"failures": [{"name": ..., "file": ...}]}: each check whose
# .tmp/checks/<name>.failure exists, and "tests" when .tmp/tests.failure
# does. With --exit-code it also prints each failure file on stderr and exits
# 1 when anything failed.
export def "main task failures" [
  --exit-code # exit 1 when a check or the tests failed
] {
  let top = root
  let tests = tests-failure-file $top
  let found = (failures $top) ++ (if ($tests | path exists) { [{ name: tests, file: $tests }] } else { [] })
  let json = { failures: $found } | to json --raw
  if $exit_code and ($found | is-not-empty) {
    print $json
    $found | each {|f| print --stderr (open --raw $f.file) }
    exit 1
  }
  $json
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
