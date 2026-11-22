# Setting up a checkout for a coding task.
use shared.nu *

# Commands for the coder's task.
export def "main task" [] { help main task }

# Write the task for the coder and record where the checkout starts.
#
# Writes TASK to .tmp/task/task.md. The feedback, written to
# .tmp/task/feedback.md, is FEEDBACK followed by the task `merge settle` left
# for a merge of origin/main (.tmp/merge/feedback.md) and the must_fix
# findings of the last review (.tmp/review/findings.md), both of which it
# takes over; with none, an old feedback.md is removed. It also removes the
# check failure files of earlier runs. Prints {"base": <tree>}, the
# checkout's tree before the coder starts, for `looprail-dev diff compute`.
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
  rm --force (failure-dir $top | path join "*.failure" | into glob)
  rm --force ($top | path join .tmp tests.failure)
  { base: (snapshot $top) } | to json --raw
}
