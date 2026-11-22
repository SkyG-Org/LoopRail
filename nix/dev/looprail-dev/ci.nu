# GitHub CI on main, and the branch that fixes it when it goes red.
use shared.nu *

export const workflow = "main-checks.yml"

const run_fields = "databaseId,headSha,status,conclusion,event,url,createdAt"

# Lines of each failing job's log the coder's task keeps, from its end.
const log_lines = 150

# Commands for main's CI and the branch that fixes it.
export def "main ci" [] { help main ci }

# The workflow's runs on BRANCH, newest first, cancelled ones left out: a newer
# commit cancels the run of an older one, which says nothing about either.
def runs-on [branch: string, limit: int = 20] {
  gh-read run list --workflow $workflow --branch $branch --limit ($limit | into string) --json $run_fields | from json | where conclusion != "cancelled"
}

def view-run [id: int] {
  gh-read run view ($id | into string) --json $"($run_fields),jobs" | from json
}

# Runs a gh command that only reads, trying again twice when it fails, so a
# blip of the network or of GitHub during a long wait does not end it.
def --wrapped gh-read [...args: string] {
  for attempt in 1..3 {
    let result = ^gh ...$args | complete
    if $result.exit_code == 0 { return $result.stdout }
    if $attempt == 3 {
      error make --unspanned { msg: $"gh ($args | str join ' '): ($result.stderr | str trim)" }
    }
    print --stderr $"gh ($args | first 2 | str join ' ') failed, trying again: ($result.stderr | str trim)"
    sleep 10sec
  }
}

# Waits until the run ID completes, then returns it with its jobs.
def wait-run [id: int, interval: duration, timeout: duration] {
  let deadline = (date now) + $timeout
  loop {
    let run = view-run $id
    if $run.status == "completed" { return $run }
    if (date now) > $deadline {
      error make --unspanned { msg: $"($run.url) is still ($run.status) after ($timeout)." }
    }
    print --stderr $"Waiting for ($run.url), ($run.status)."
    sleep $interval
  }
}

# The fix main's latest run calls for, as check's outputs: no item when it
# passed, otherwise one naming the branch fix/ci/<the run's short sha> and its
# worktree ROOT/<that branch as one folder name>.
export def fix-of [run: record, root: string] {
  if $run.conclusion == "success" { return { fix: [] } }
  let branch = $"fix/ci/($run.headSha | str substring 0..6)"
  { fix: [{ branch: $branch, worktrees_root: $root, worktree: ($root | path join (sanitize-branch $branch)) }] }
}

# Whether RUN completed red: failed, timed out or failed to start.
export def red [run: record] {
  $run.status == "completed" and $run.conclusion not-in ["success" "cancelled" "skipped" "neutral"]
}

# The newest run among RUNS that completed red, or null.
export def failed-run [runs: list] {
  $runs | where {|r| red $r } | get 0?
}

# A failed-log line from gh as { job, line }, its timestamp taken off.
def log-line [raw: string] {
  let parts = $raw | split row "\t"
  if ($parts | length) < 3 { return { job: "", line: $raw } }
  { job: $parts.0, line: ($parts | skip 2 | str join "\t" | str replace --regex '^\d{4}-\d\d-\d\dT[\d:.]+Z ?' '') }
}

# The coder's task for the failed RUN, with its jobs, from the output of
# `gh run view --log-failed`: the run, each failing job with its failing
# steps, and the end of each job's log.
export def ci-task [run: record, log: string] {
  let failing = $run.jobs | where conclusion not-in ["success" "skipped"]
  let jobs = $failing | each {|j|
    let steps = $j.steps? | default [] | where conclusion == "failure" | get name
    let at = if ($steps | is-empty) { "" } else { $": failed at ($steps | each {|s| $'`($s)`' } | str join ', ')" }
    $"- ($j.name) \(($j.conclusion)\)($at)"
  }
  let lines = $log | lines | where {|l| $l | is-not-empty } | each {|l| log-line $l }
  let logs = $lines | each {|l| $l.job } | uniq | each {|job|
    let kept = $lines | where job == $job | last $log_lines | get line | str join "\n"
    $"### ($job)\n\n```\n($kept)\n```"
  }
  [
    "# Fix main's CI"
    $"The `($workflow)` run ($run.url) failed \(($run.conclusion)\) on commit ($run.headSha). Fix what made it fail, so every job of `.github/workflows/($workflow)` passes. Each job runs its commands inside `nix develop`; run the same ones here to reproduce the failure and to see it fixed. Fix the cause: never skip, weaken or delete a check, a test or a job."
    "## Failing jobs"
    (if ($jobs | is-empty) { "The run failed before any job ran; read the workflow file and the run's page." } else { $jobs | str join "\n" })
    ...(if ($logs | is-empty) { [] } else { ["## Logs" $"The last ($log_lines) lines of each failing job's log." ...$logs] })
  ] | str join "\n\n"
}

# What RUN, a completed run of SHA, says is red, as sentences: empty when it
# passed with every job run and passed, its failing jobs when it is red. Any
# other run, such as one of another commit, a cancelled one or one whose jobs
# were skipped, proves nothing about SHA, and is an error rather than red, so
# it never sends the fix back to the coder.
export def run-problems [run: record, sha: string] {
  let jobs = $run.jobs? | default []
  if $run.headSha != $sha {
    error make --unspanned { msg: $"($run.url) ran on ($run.headSha), not ($sha)." }
  }
  if (red $run) {
    let failing = $jobs | where conclusion not-in ["success" "skipped"] | each {|j| $"($j.name) concluded ($j.conclusion | default $j.status)." }
    return (if ($failing | is-empty) { [$"($run.url) concluded ($run.conclusion)."] } else { $failing })
  }
  let unproven = $jobs | where conclusion != "success" | each {|j| $"($j.name) concluded ($j.conclusion | default $j.status)" }
  if $run.conclusion != "success" or ($jobs | is-empty) or ($unproven | is-not-empty) {
    let why = if ($jobs | is-empty) { ["it ran no job"] } else { $unproven }
    error make --unspanned { msg: $"($run.url) concluded ($run.conclusion) without passing every job: ($why | str join ', '). It proves nothing about ($sha); is the workflow allowed to run its jobs on a dispatched branch?" }
  }
  []
}

# The commit BRANCH is at on origin, after checking the local branch is at the
# same one, so the run that proves it green also proves what merges.
export def pushed-head [top: path, branch: string] {
  let ref = $"refs/heads/($branch)"
  let remote = git-locked -C $top ls-remote origin $ref | str trim | split row "\t" | get 0
  if ($remote | is-empty) {
    error make --unspanned { msg: $"($branch) is not on origin." }
  }
  let local = ^git -C $top rev-parse --verify --quiet $ref | complete
  if $local.exit_code == 0 and ($local.stdout | str trim) != $remote {
    error make --unspanned { msg: $"($branch) is at ($local.stdout | str trim) here but ($remote) on origin; push it first." }
  }
  $remote
}

# Check main's latest CI run, and name the branch and worktree for a fix when it is red.
#
# The run is the newest of the workflow's runs on BRANCH that was not
# cancelled; one still going is waited for. Prints {"fix": []} when it passed,
# and otherwise {"fix": [{branch, worktrees_root, worktree}]}, the branch
# fix/ci/<the run's short sha> and the worktree ROOT/<that branch as one
# folder name>, for ci-fix's steps to take as inputs.
export def "main ci check" [
  branch: string = "main" # the branch whose CI to check
  root: string = ".worktrees" # the folder the worktrees live in
  --interval: duration = 30sec # how often to look at a run still going
  --timeout: duration = 3hr # how long to wait for it
] {
  let latest = runs-on $branch | get 0?
  if $latest == null {
    error make --unspanned { msg: $"($workflow) has no run on ($branch) to check." }
  }
  let run = if $latest.status == "completed" { $latest } else { wait-run $latest.databaseId $interval $timeout }
  print --stderr $"($workflow) on ($branch) at ($run.headSha | str substring 0..6): ($run.conclusion), ($run.url)."
  fix-of $run $root | to json --raw
}

# Write the coder's task from BRANCH's latest failed CI run, or main's while it has none.
#
# The task holds the run, its failing jobs with their failing steps and the
# last lines of each failing job's log. Prints {"branch", "worktree", "task"},
# BRANCH and WORKTREE carried through for the steps after diagnose.
export def "main ci diagnose" [
  branch: string # the fix's branch
  worktree: string # the fix's worktree
] {
  let own = failed-run (runs-on $branch)
  let found = if $own != null { $own } else { failed-run (runs-on main) }
  if $found == null {
    error make --unspanned { msg: $"Neither ($branch) nor main has a failed ($workflow) run to diagnose." }
  }
  let run = view-run $found.databaseId
  let log = ^gh run view $found.databaseId --log-failed | complete
  if $log.exit_code != 0 { print --stderr $"No failed log for ($run.url): ($log.stderr | str trim)" }
  print --stderr $"Diagnosing ($run.url)."
  { branch: $branch, worktree: $worktree, task: (ci-task $run $log.stdout) } | to json --raw
}

# Push the fix's branch and open a draft pull request for it, or keep the open one it has.
#
# Run it in the worktree, on BRANCH. Prints {"branch", "worktree", "url"},
# BRANCH and WORKTREE carried through for the steps after it.
export def "main ci pr-open" [
  branch: string # the fix's branch, checked out here
  worktree: string # the fix's worktree
] {
  let top = root
  let current = work-branch $top
  if $current != $branch {
    error make --unspanned { msg: $"($top) is on ($current), not ($branch)." }
  }
  let sha = $branch | split row "/" | last
  let body = $"Fixes `($workflow)` on main, red since ($sha). It merges once `($workflow)` passes on this branch."
  let url = open-draft-pr $top $"Fix CI on main, red since ($sha)" $body
  { branch: $branch, worktree: $worktree, url: $url } | to json --raw
}

# Run the CI workflow on BRANCH as it is on origin, wait for it, and say whether it passed.
#
# The local BRANCH, when there is one, must be at the commit origin has. A
# run of that commit still going or already green is taken; otherwise the
# workflow is dispatched on BRANCH. Prints {"run": <its URL>, "problems": ...}:
# empty problems when every job of it ran and passed, its failing jobs when it
# is red, for `ci verdict` to judge. It exits 0 either way, and fails only
# when it cannot tell: gh failing, a dispatch that starts no run, a timeout,
# the branch out of step with origin, or a run that proves nothing, such as
# one whose jobs were skipped.
export def "main ci run" [
  branch: string # the branch to run the workflow on
  --interval: duration = 30sec # how often to look at the run
  --timeout: duration = 3hr # how long to wait for it
] {
  let top = root
  let sha = pushed-head $top $branch
  let before = runs-on $branch | where headSha == $sha
  let reused = $before | where status != "completed" or conclusion == "success" | get 0?
  let id = if $reused != null {
    print --stderr $"Taking ($reused.url) for ($sha | str substring 0..6)."
    $reused.databaseId
  } else {
    dispatch $branch
    dispatched $branch $sha ($before | get databaseId) $interval
  }
  let run = wait-run $id $interval $timeout
  let problems = run-problems $run $sha
  let verdict = if ($problems | is-empty) { "passed" } else { "is red" }
  print --stderr $"($workflow) ($verdict) on ($branch) at ($sha | str substring 0..6): ($run.url)."
  { run: $run.url, problems: ($problems | str join "\n") } | to json --raw
}

# Pass when PROBLEMS, from `ci run`, is empty, and otherwise fail, printing it.
#
# It reads nothing from GitHub, so as a gate it rejects only a red run, never
# a problem with gh or the runners.
export def "main ci verdict" [
  problems: string # the problems `ci run` printed, empty when the run passed
] {
  if ($problems | str trim | is-empty) {
    print "CI passed."
    return
  }
  error make --unspanned { msg: $"CI is red:\n($problems)" }
}

# Dispatches the workflow on BRANCH. What gh prints, such as the new run's URL,
# goes to stderr, so `ci run`'s stdout holds only its JSON.
def dispatch [branch: string] {
  let result = ^gh workflow run $workflow --ref $branch | complete
  print --stderr --no-newline $result.stdout $result.stderr
  if $result.exit_code != 0 {
    error make --unspanned { msg: $"gh workflow run ($workflow) --ref ($branch): ($result.stderr | str trim)" }
  }
}

# The id of the run the dispatch on BRANCH started for SHA: a run of SHA not
# among the SEEN ones.
def dispatched [branch: string, sha: string, seen: list, interval: duration] {
  for _ in 1..40 {
    let found = runs-on $branch | where headSha == $sha and databaseId not-in $seen | get 0?
    if $found != null { return $found.databaseId }
    sleep ([$interval 15sec] | math min)
  }
  error make --unspanned { msg: $"The dispatch of ($workflow) on ($branch) started no run for ($sha)." }
}
