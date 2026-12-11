# Fixing a red main for .agents/looprails/ci-fix.toml: main's last commit and
# its main-checks run, the checkout the fixer works in, the push of the fix to
# main and the run's report; and the check, before a heavy looprail starts,
# that the commit it starts on has a green main-checks run.
use cli.nu [no-command]
use shared.nu [git-locked commit-message]
use looprail_state_handlers.nu [lr-get-state lr-set-state]
use worktree.nu [add-detached-worktree worktrees-at]

# Commands for checking main's last commit, gating a heavy looprail on its
# main-checks run, and fixing a red main-checks on it.
export def --wrapped "main fix-main" [...words: string] { no-command fix-main $words }

# The workflow whose run on main's last commit is its CI.
const checks_workflow = "main-checks.yml"

# The folder, under the worktrees folder, of the checkout the fixer works in.
const checkout_name = "ci-fix"

# How many lines of the end of each failed job's log the fixer is given.
export const log_lines = 150

# The conclusions of a finished run that a change to the code can fix.
const red_conclusions = [failure timed_out startup_failure]

# The state of main-checks from RUNS, gh's runs of it on one commit, newest
# first: {ci, url, run, end}. ci is green, pending (no run yet, or one queued
# or running), red (failure, timed_out or startup_failure) or cancelled (any
# other end, such as cancelled or skipped, which no code change fixes). end is
# the run's status while it goes and its conclusion once it ended, empty with
# no run. fix-main status and fix-main check both read main-checks through it.
export def checks-state [runs: list] {
  let run = $runs | get --optional 0
  if $run == null { return { ci: pending, url: "", run: 0, end: "" } }
  let found = { url: $run.url, run: $run.databaseId }
  if $run.status != "completed" { return ($found | merge { ci: pending, end: $run.status }) }
  let ci = if $run.conclusion == "success" { "green" } else if $run.conclusion in $red_conclusions { "red" } else { "cancelled" }
  $found | merge { ci: $ci, end: $run.conclusion }
}

# The state of main-checks on COMMIT, from RUNS, as checks-state reads it, with
# what fix-main status does about it: {ci, url, run, message}.
export def ci-state [runs: list, commit: string] {
  let state = checks-state $runs
  let message = match $state.ci {
    green => $"($checks_workflow) passed on ($commit): nothing to fix."
    red => $"($checks_workflow) on ($commit) ended ($state.end): fixing it."
    cancelled => $"($checks_workflow) on ($commit) ended ($state.end), which no code change fixes: skipped. Rerun it, and the next run checks it."
    _ => (if $state.run == 0 { $"($checks_workflow) has not run on ($commit) yet: skipped without waiting; the next run checks it." } else { $"($checks_workflow) on ($commit) is ($state.end): skipped without waiting; the next run checks it." })
  }
  $state | select ci url run | merge { message: $message }
}

# Fetches BRANCH from origin and returns the commit it is at there. A failed
# fetch, or a branch origin does not have, fails with a message that says so,
# rather than judging a stale or local commit.
export def fetch-commit [branch: string] {
  try { git-locked fetch --quiet origin $branch | ignore } catch {|err|
    error make --unspanned { msg: $"could not fetch ($branch) from origin, so the commit it is at there is not known: ($err.msg)" }
  }
  let parsed = ^git rev-parse --verify --quiet $"refs/remotes/origin/($branch)^{commit}" | complete
  if $parsed.exit_code != 0 {
    error make --unspanned { msg: $"fetched ($branch) from origin, but origin/($branch) names no commit: is the remote's fetch refspec set?" }
  }
  $parsed.stdout | str trim
}

# COMMIT's subject line.
def subject [commit: string] { ^git log -1 --format=%s $commit | str trim }

# gh's latest main-checks run on COMMIT, as a list, empty with no run.
def runs-on [commit: string] {
  ^gh run list --workflow $checks_workflow --commit $commit --limit 1 --json databaseId,status,conclusion,url | from json
}

# Fetches BRANCH from origin and reads gh's latest main-checks run on the commit
# it is at: {commit, subject, runs}, runs newest first, empty with no run.
def read-checks [branch: string] {
  let commit = fetch-commit $branch
  { commit: $commit, subject: (subject $commit), runs: (runs-on $commit) }
}

# Whether a heavy looprail may start on BRANCH, from STATE, what checks-state
# read of main-checks on COMMIT, the commit BRANCH is at: {pass, message}. Only
# green passes. The message names the commit, the state and what to do: run
# ci-fix on a red run, wait for a pending one, rerun a cancelled one, start a
# missing one. The run's URL ends it, on its own line, so a copied link carries
# no punctuation.
export def start-check [state: record, commit: string, subject: string, branch: string] {
  let answer = "Answer retry to check again, skip to start the run anyway, or stop to end it."
  let fix = if $branch == "main" {
    $"run the ci-fix looprail to fix main first, and retry once ($checks_workflow) passes on the fix."
  } else {
    $"fix it on ($branch), or, when main is red too, run the ci-fix looprail and merge main into ($branch); retry once ($checks_workflow) passes on the fix."
  }
  let says = match $state.ci {
    green => $"($checks_workflow) passed on it. The run can start."
    red => $"($checks_workflow) failed on it, ending ($state.end), so ($branch) is red. Every coder would hit the same failure: ($fix) ($answer)"
    cancelled => $"($checks_workflow) on it ended ($state.end), which no code change fixes. Rerun it with `gh run rerun ($state.run)`, and retry once it passes. ($answer)"
    _ => (if $state.run == 0 {
      $"($checks_workflow) has not run on it, so it is not known to be green. It runs on every push to main; on another branch, start it with `gh workflow run ($checks_workflow) --ref ($branch)`. Retry once it passes. ($answer)"
    } else {
      $"($checks_workflow) on it is ($state.end): the run hasn't finished yet. Wait for it to finish, and retry once it passes. ($answer)"
    })
  }
  let url = if ($state.url | is-empty) { "" } else { $"\nThe run: ($state.url)" }
  { pass: ($state.ci == "green"), message: $"($branch) is at ($commit) \"($subject)\". ($says)($url)" }
}

# Check that a branch's commit has a green main-checks run, before a heavy
# looprail starts any agent on it.
#
# Fetches BRANCH from origin and reads gh's latest main-checks run on the
# commit it is at, as fix-main status does. Prints the commit, its state and
# the run's URL, on its own last line, and exits 0 only when the run passed. A failed, pending
# (queued or running), cancelled or missing run exits 1, with a message that
# says which and what to do: run ci-fix on a failed run, wait for a pending
# one. main-checks runs on pushes to main, so a branch other than main has a
# run only once someone starts one on it, as the message says. A failed fetch,
# or a branch origin does not have, exits non-zero too, saying so. The first
# step of ticket-single-waves, ticket-waves and planned-next-simple.
export def "main fix-main check" [
  branch: string = "main" # the branch on origin whose commit is checked
] {
  let read = read-checks $branch
  let result = start-check (checks-state $read.runs) $read.commit $read.subject $branch
  print --stderr $result.message
  if not $result.pass { exit 1 }
}

# Find the active run before the signal wait. Missing and completed runs go
# straight to the existing gate, which checks the current branch commit again.
export def "main fix-main pending" [
  branch: string # branch whose origin commit is checked
] {
  let state = checks-state (runs-on (fetch-commit $branch))
  { run: (if $state.ci == "pending" { $state.run } else { 0 }) } | to json --raw
}

# Watch one run from the local checkout, where the looprail can be signalled.
# The branch gate reads the conclusion independently after the signal.
export def "main fix-main watch" [
  run: int # GitHub Actions run ID
  step: string # the sibling wait step
] {
  let watched = ^gh run watch $run --interval 15 | complete
  let signal = if $watched.exit_code == 0 { [release] } else {
    print --stderr $watched.stderr
    [fail $"Could not watch GitHub Actions run ($run)."]
  }
  loop {
    let sent = ^looprail runs signal $env.LOOPRAIL_CURRENT_RUN_DIR $step ...$signal | complete
    if $sent.exit_code == 0 { return }
    if $sent.exit_code != 3 { error make --unspanned { msg: $sent.stderr } }
    sleep 1sec
  }
}

# The failed jobs of JOBS, gh's jobs of a run, as [{name, steps}]: steps names
# the steps that failed in it.
export def failed-jobs [jobs: list] {
  $jobs | where {|j| $j.conclusion? in $red_conclusions } | each {|j|
    { name: $j.name, steps: ($j.steps? | default [] | where {|s| $s.conclusion? in $red_conclusions } | get name) }
  }
}

# How many of the lines that name a failure, from anywhere in a failed job's
# log, the fixer is given, the first ones.
export const mark_lines = 40

# A log line that names a failure: a failed Go test or package, a panic, a data
# race, a failed check or an error.
const mark_pattern = '(?i)(--- FAIL|^FAIL\b|panic:|data race|failed|\berror\b)'

# Each failed job's log in LOG, what `gh run view --log-failed` prints, as
# [{job, marks, lines}], in the order the jobs first show, with the BOM, the
# timestamps and the colours taken off: marks holds the first MARKS lines from
# anywhere in the job that name a failure, and lines the job's last LIMIT lines.
export def failed-logs [log: string, limit: int = $log_lines, marks: int = $mark_lines] {
  let rows = $log | lines | where {|l| $l | str contains "\t" } | each {|l|
    let parts = $l | split row "\t"
    let text = $parts | skip 2 | str join "\t" | str replace --regex '^\x{FEFF}?\d{4}-\d\d-\d\dT[0-9:.]+Z ?' '' | str replace --all --regex '(\x1b|\^\[)\[[0-9;]*[A-Za-z]' ''
    { job: $parts.0, text: $text }
  }
  $rows | get job | uniq | each {|job|
    let text = $rows | where job == $job | get text
    { job: $job, marks: ($text | where {|t| $t =~ $mark_pattern } | first $marks), lines: ($text | last $limit) }
  }
}

def fenced [lines: list] { $"```\n($lines | str join "\n")\n```" }

# The fixer's task: which run failed on COMMIT, its failed JOBS, and for each
# failed job in LOGS the lines that name a failure and the end of its log.
export def fix-task [commit: string, subject: string, url: string, jobs: list, logs: list] {
  let job_lines = if ($jobs | is-empty) { ["- gh named no failed job: read the run."] } else {
    $jobs | each {|j|
      let steps = if ($j.steps | is-empty) { "" } else { $", in the step(if ($j.steps | length) > 1 { 's' }) ($j.steps | str join ', ')" }
      $"- ($j.name)($steps)"
    }
  }
  let log_parts = if ($logs | is-empty) { [$"gh gave no log of the failed jobs: read them with `gh run view --log-failed` on ($url)."] } else {
    $logs | each {|l|
      let marks = if ($l.marks | is-empty) { [] } else { [$"The lines that name a failure, the first ($mark_lines) at most:" (fenced $l.marks)] }
      [$"### ($l.job)" ...$marks $"The end of its log, its last ($log_lines) lines at most:" (fenced $l.lines)] | str join "\n\n"
    }
  }
  [
    $"($checks_workflow) failed on main's last commit, ($commit) \"($subject)\": ($url)"
    "The checkout is that commit, on a detached HEAD."
    $"Its failed jobs:\n\n($job_lines | str join "\n")"
    $"Each failed job's log, which `gh run view ($url | path basename) --log-failed` prints in full:"
    ...$log_parts
  ] | str join "\n\n"
}

# Makes the checkout of COMMIT at PATH on a detached HEAD, or moves the one an
# earlier run left there to it, dropping what that run changed, and returns PATH.
# An unfixed run keeps its checkout with the fixer's edits and untracked files,
# which would stop git moving it to a commit that touches them, so they are
# dropped before it moves. Only a detached checkout of this repo is reset:
# anything else at PATH is left for add-detached-worktree to refuse.
export def fix-checkout [path: string, commit: string] {
  let found = worktrees-at $path
  if ($found | is-not-empty) and ($found.0.branch | is-empty) {
    git-locked -C $path reset --quiet --hard | ignore
    git-locked -C $path clean --quiet -fd | ignore
  }
  add-detached-worktree $path $commit | ignore
  git-locked -C $path reset --quiet --hard $commit | ignore
  git-locked -C $path clean --quiet -fd | ignore
  $path
}

# Read main's last commit and its main-checks run, and make the checkout to fix
# it in when it is red.
#
# Fetches origin/main and reads gh's latest main-checks run on its commit.
# Green, pending (not run yet, queued or running) and cancelled stop the run
# there; nothing waits for a run to finish. Red pulls the failed jobs, the
# lines of their logs that name a failure and the end of each log, and checks
# out the commit on a detached HEAD in
# ROOT/ci-fix. Prints {"commit", "subject", "ci", "url", "message",
# "worktree", "items"}: items holds one {"task", "worktree", "commit"} for the
# fix loop when the run is red, and is empty otherwise, as is worktree.
export def "main fix-main status" [
  root: string = ".worktrees" # the folder the checkout to fix in is made in
] {
  let read = read-checks main
  let commit = $read.commit
  let subject = $read.subject
  let state = ci-state $read.runs $commit
  print --stderr $state.message
  let found = { commit: $commit, subject: $subject, ci: $state.ci, url: $state.url, message: $state.message }
  if $state.ci != "red" { return ($found | merge { worktree: "", items: [] } | to json --raw) }
  let jobs = ^gh run view $state.run --json jobs | complete
  let jobs = if $jobs.exit_code == 0 { $jobs.stdout | from json | get jobs | failed-jobs $in } else { [] }
  let log = ^gh run view $state.run --log-failed | complete
  let logs = if $log.exit_code == 0 { failed-logs $log.stdout } else { [] }
  let path = fix-checkout ($root | path join $checkout_name) $commit
  let task = fix-task $commit $subject $state.url $jobs $logs
  $found | merge { worktree: $path, items: [{ task: $task, worktree: $path, commit: $commit }] } | to json --raw
}

# The commit message of the fix of COMMIT: the run it fixes, and SUMMARY, the
# fixer's account of its last round.
export def fix-message [commit: string, url: string, summary: string] {
  let short = $commit | str substring 0..<9
  [$"Fix main-checks on ($short)" $url $summary] | where {|p| $p | str trim | is-not-empty } | str join "\n\n"
}

def nothing-pushed [note: string] { { pushed: "", note: $note } }

# Commits what the fixer changed in WORKTREE and pushes it to main, as
# {pushed, note}. Pushes nothing, with a note on why, while FAILURES, the checks
# that failed in the last round, is not empty, when the fixer changed nothing,
# or when origin/main moved off COMMIT. The push is never forced, so main moving
# between the check and the push refuses it. Once pushed, the checkout is
# removed; otherwise it is kept for a person to read.
export def push-fix [worktree: string, commit: string, failures: list, message: string] {
  if ($failures | is-not-empty) {
    return (nothing-pushed $"These checks still fail after the last round: ($failures | get name | uniq | str join ', '). Nothing pushed.")
  }
  let dirty = ^git -C $worktree status --porcelain | str trim | is-not-empty
  let head = ^git -C $worktree rev-parse HEAD | str trim
  if not $dirty and $head == $commit {
    return (nothing-pushed "The fixer changed nothing, so nothing was pushed. A flaky failure passes on a rerun of main-checks.")
  }
  git-locked -C $worktree fetch --quiet origin main | ignore
  let main = ^git -C $worktree rev-parse origin/main | str trim
  if $main != $commit {
    return (nothing-pushed $"main moved from ($commit) to ($main) during the fix, so nothing was pushed. The next run checks ($main).")
  }
  if $dirty {
    ^git -C $worktree add --all
    ^git -C $worktree commit --quiet --no-verify -m (commit-message $worktree $message)
  }
  let pushed = ^git -C $worktree rev-parse HEAD | str trim
  let push = ^git -C $worktree push --quiet --no-verify origin $"HEAD:refs/heads/main" | complete
  if $push.exit_code != 0 {
    return (nothing-pushed $"origin refused the push of ($pushed) to main, so nothing was pushed: ($push.stderr | str trim | lines | str join ' ')")
  }
  git-locked worktree remove $worktree | ignore
  { pushed: $pushed, note: $"Pushed ($pushed) to main." }
}

# Push the fix to main once every check passed on it, in a ci-fix.toml step.
#
# Reads the run state's failures, the checks that failed in the last round, and
# tried, what the fixer did in each round. Commits what the fixer changed in
# WORKTREE, with URL and its last summary in the message, and pushes it to main
# unless a check still fails, the fixer changed nothing or origin/main moved off
# COMMIT; the push is never forced. Removes the checkout once pushed. Sets the
# state's pushed to the pushed commit, or leaves it empty, and note to why.
export def "main fix-main push" [
  worktree: string # the checkout the fixer worked in
  commit: string # main's commit the fix is for
  url: string = "" # the main-checks run the fix is for
] {
  let summary = lr-get-state tried | last | default ""
  let result = push-fix $worktree $commit (lr-get-state failures) (fix-message $commit $url $summary)
  print --stderr $result.note
  lr-set-state pushed $result.pushed
  lr-set-state note ($result.note | lines | str join " ")
}

# The run's outcome and report, as {outcome, rounds, report}. FOUND is what
# status printed, without items, and STATE the run state's tried, failures,
# pushed and note. outcome is green, pending or cancelled when the run was not
# red; on a red run it is fixed once a commit was pushed, and unfixed otherwise.
export def fix-report [found: record, state: record] {
  let rounds = $state.tried | length
  let head = [
    $"Commit checked: ($found.commit) \"($found.subject)\""
    $"main-checks: ($found.ci)(if ($found.url | is-empty) { '' } else { $', ($found.url)' })"
    $found.message
  ]
  if $found.ci != "red" { return { outcome: $found.ci, rounds: 0, report: ($head | str join "\n") } }
  let outcome = if ($state.pushed | is-empty) { "unfixed" } else { "fixed" }
  let tried = $state.tried | enumerate | each {|t| $"($t.index + 1). ($t.item)" }
  let lines = $head ++ [
    $"Fix rounds used: ($rounds)"
    (if $outcome == "fixed" { $"Pushed to main: ($state.pushed)" } else { $"Not fixed: ($state.note)" })
  ] ++ (if ($tried | is-empty) { [] } else { ["What each round tried:" ...$tried] }) ++ (
    if $outcome == "unfixed" and ($found.worktree | is-not-empty) { [$"The checkout is kept at ($found.worktree)."] } else { [] }
  )
  { outcome: $outcome, rounds: $rounds, report: ($lines | str join "\n") }
}

# Report what a ci-fix.toml run found and did, in its last step.
#
# Reads the run state's found, what status printed without its items, which
# the looprail keeps there rather than passing the commit's subject on the
# command line, and its tried, failures, pushed and note. Prints {"outcome",
# "rounds", "report"}: outcome is green, pending, cancelled, fixed or unfixed,
# rounds the fix rounds used, and report names the commit checked, the CI
# state, the rounds, the pushed commit or why nothing was pushed, and what each
# round tried.
export def "main fix-main report" [] {
  let state = { tried: (lr-get-state tried), failures: (lr-get-state failures), pushed: (lr-get-state pushed), note: (lr-get-state note) }
  let result = fix-report (lr-get-state found) $state
  print --stderr $result.report
  $result | to json --raw
}
