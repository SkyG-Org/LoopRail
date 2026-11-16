# Setting up a checkout for a coding task.
use common.nu *
use check.nu [failure-dir]
use diff.nu [snapshot]

# Write the task for the coder and record where the checkout starts.
#
# Writes TASK to .tmp/task/task.md and FEEDBACK, when given, to
# .tmp/task/feedback.md (removing an old one when not), and removes what
# earlier runs left: the check failure files and .tmp/review/findings.md.
# Prints {"base": <tree>}, the checkout's tree before the coder starts, for
# `looprail-dev diff-compute`.
export def "main task-init" [
  task: string # what to build or fix
  --feedback: string = "" # review feedback on work already done in the checkout
] {
  let top = root
  let dir = $top | path join .tmp task
  mkdir $dir
  $task | save --raw --force ($dir | path join task.md)
  let notes = $dir | path join feedback.md
  if ($feedback | str trim | is-empty) { rm --force $notes } else { $feedback | save --raw --force $notes }
  let stale = failure-dir $top | path join "*.failure" | into glob
  rm --force $stale
  rm --force ($top | path join .tmp review findings.md)
  { base: (snapshot $top) } | to json --raw
}
