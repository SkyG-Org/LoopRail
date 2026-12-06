# Regression tests for the fix-main commands of ci-fix.toml, run by
# `looprail-dev check tooling`. They cover its four paths: green, pending,
# red and fixed, and red and not fixed; and fix-main check, the gate on the
# start commit of the heavy looprails.
use std/assert
use fixmain.nu *

def tmp [name: string] { ^mktemp -d -t $"looprail-fixmain-($name).XXXXXX" | str trim }

def git-user [dir: path] {
  ^git -C $dir config user.email test@example.com
  ^git -C $dir config user.name test
}

# A bare origin whose main has one commit, and a clone of it, as {origin, top}.
def repos [] {
  let seed = tmp seed
  ^git -C $seed init -q -b main
  git-user $seed
  "committed\n" | save ($seed | path join file.txt)
  ^git -C $seed add file.txt
  ^git -C $seed commit -q -m init
  let origin = tmp origin
  ^git clone -q --bare $seed $origin
  rm --recursive --force $seed
  let top = tmp top
  ^git clone -q $origin $top
  git-user $top
  { origin: $origin, top: $top }
}

# Pushes a new commit to ORIGIN's main from another clone, as someone else would.
def move-main [origin: path] {
  let other = tmp other
  ^git clone -q $origin $other
  git-user $other
  "moved\n" | save ($other | path join moved.txt)
  ^git -C $other add moved.txt
  ^git -C $other commit -q -m moved
  ^git -C $other push -q origin main
  rm --recursive --force $other
}

def gh-run [conclusion: string, status: string = "completed"] {
  { databaseId: 7, status: $status, conclusion: $conclusion, url: "https://example.com/run/7" }
}

def "test ci-state skips a pending or cancelled run and fixes only a red one" [] {
  assert equal (ci-state [] abc).ci pending "no run yet is pending"
  assert str contains (ci-state [] abc).message "skipped without waiting"
  assert equal (ci-state [(gh-run "" queued)] abc).ci pending
  assert equal (ci-state [(gh-run "" in_progress)] abc).ci pending
  assert equal (ci-state [(gh-run success)] abc).ci green
  assert equal (ci-state [(gh-run failure)] abc) { url: "https://example.com/run/7", run: 7, ci: red, message: "main-checks.yml on abc ended failure: fixing it." }
  assert equal (ci-state [(gh-run timed_out)] abc).ci red
  assert equal (ci-state [(gh-run cancelled)] abc).ci cancelled
  assert equal (ci-state [(gh-run skipped)] abc).ci cancelled
  assert equal (ci-state [(gh-run success) (gh-run failure)] abc).ci green "only the newest run counts"
}

def "test fix-main check passes only a green start commit, and says what to do otherwise" [] {
  let check = {|runs| start-check (checks-state $runs) abc123 "Add X" main }
  let green = do $check [(gh-run success)]
  assert $green.pass
  assert str contains $green.message "main is at abc123 \"Add X\"."
  assert str contains $green.message "https://example.com/run/7"

  let red = do $check [(gh-run failure)]
  assert not $red.pass
  for want in ["abc123" "https://example.com/run/7" "ci-fix" "skip"] { assert str contains $red.message $want }
  assert not (do $check [(gh-run timed_out)]).pass

  let running = do $check [(gh-run "" in_progress)]
  assert not $running.pass
  for want in ["in_progress" "hasn't finished yet" "https://example.com/run/7"] { assert str contains $running.message $want }

  let none = start-check (checks-state []) def "S" ticket/1/x
  assert not $none.pass
  assert str contains $none.message "has not run on it"
  assert str contains $none.message "--ref ticket/1/x"

  let cancelled = do $check [(gh-run cancelled)]
  assert not $cancelled.pass
  assert str contains $cancelled.message "gh run rerun 7"

  let branch_red = start-check (checks-state [(gh-run failure)]) def "S" ticket/1/x
  assert not $branch_red.pass
  for want in ["ticket/1/x is at def" "so ticket/1/x is red" "fix it on ticket/1/x" "ci-fix" "merge main into ticket/1/x"] { assert str contains $branch_red.message $want }
}

def "test fix-main check fails loudly when it cannot fetch the branch, rather than judging a stale commit" [] {
  let r = repos
  do {
    cd $r.top
    assert equal (fetch-commit main) (^git rev-parse origin/main | str trim)
    move-main $r.origin
    assert equal (fetch-commit main) (^git -C $r.origin rev-parse main | str trim) "fetches the commit main is at now"
    let missing = try { fetch-commit no-such-branch; "" } catch {|err| $err.msg }
    assert str contains $missing "could not fetch no-such-branch from origin"
    ^git remote set-url origin ($r.top | path join gone)
    let offline = try { fetch-commit main; "" } catch {|err| $err.msg }
    assert str contains $offline "could not fetch main from origin"
  }
  rm --recursive --force $r.origin $r.top
}

def "test the fixer's task names the failed jobs, their failure lines and the end of each failed job's log" [] {
  let jobs = [
    { name: "lint", conclusion: success, steps: [{ name: "a", conclusion: success }] }
    { name: "tests (-race)", conclusion: failure, steps: [{ name: "Unit tests", conclusion: success } { name: "Race tests", conclusion: failure }] }
  ]
  assert equal (failed-jobs $jobs) [{ name: "tests (-race)", steps: ["Race tests"] }]
  let log = [
    "tests (-race)\tRace tests\t\u{feff}2026-12-03T10:00:00.1234567Z --- FAIL: TestX (0.2s)"
    "tests (-race)\tRace tests\t2026-12-03T10:00:01.1234567Z ok  \tpkg/a\t1s"
    "build\tnix build\t2026-12-03T10:00:02.1234567Z \u{1b}[31mred\u{1b}[0m ^[[90m11:03AM^[[0m"
    "tests (-race)\tRace tests\t2026-12-03T10:00:03.1234567Z FAIL"
  ] | str join "\n"
  let logs = failed-logs $log 2
  assert equal (failed-logs $log 3).0.lines ["--- FAIL: TestX (0.2s)" "ok  \tpkg/a\t1s" "FAIL"] "the BOM and the timestamps go"
  assert equal $logs [
    { job: "tests (-race)", marks: ["--- FAIL: TestX (0.2s)" "FAIL"], lines: ["ok  \tpkg/a\t1s" "FAIL"] }
    { job: build, marks: [], lines: ["red 11:03AM"] }
  ] "a failure line outside the end of the log is still given, and the colours go"
  let task = fix-task abc123 "Add X" "https://example.com/run/7" (failed-jobs $jobs) $logs
  for want in ["abc123 \"Add X\"" "https://example.com/run/7" "`gh run view 7 --log-failed`" "- tests (-race), in the step Race tests" "### tests (-race)" "--- FAIL: TestX" "### build"] {
    assert str contains $task $want
  }
  assert str contains (fix-task abc "S" u [] []) "gh named no failed job"
  assert str contains (fix-task abc "S" u [] []) "gh gave no log"
}

def "test fix-checkout checks out the commit afresh, dropping what an earlier run left" [] {
  let r = repos
  let commit = ^git -C $r.top rev-parse HEAD | str trim
  do {
    cd $r.top
    let path = fix-checkout (".worktrees" | path join ci-fix) $commit
    assert equal (^git -C $path rev-parse HEAD | str trim) $commit
    assert equal (^git -C $path branch --show-current | str trim) "" "the checkout is on a detached HEAD"
    "left\n" | save --force ($path | path join file.txt)
    "new\n" | save ($path | path join new.txt)
    fix-checkout $path $commit | ignore
    assert equal (^git -C $path status --porcelain | str trim) "" "an earlier run's change is dropped"

    "left\n" | save --force ($path | path join file.txt)
    "new\n" | save ($path | path join new.txt)
    let other = tmp other
    ^git clone -q $r.origin $other
    git-user $other
    "changed\n" | save --force ($other | path join file.txt)
    "theirs\n" | save ($other | path join new.txt)
    ^git -C $other add file.txt new.txt
    ^git -C $other commit -q -m "touch the fixer's files"
    ^git -C $other push -q origin main
    rm --recursive --force $other
    ^git fetch -q origin
    let next = ^git rev-parse origin/main | str trim
    fix-checkout $path $next | ignore
    assert equal (^git -C $path rev-parse HEAD | str trim) $next "a kept checkout moves to a commit that touches what an earlier run left"
    assert equal (^git -C $path status --porcelain | str trim) ""
  }
  rm --recursive --force $r.top $r.origin
}

def "test push-fix pushes a passing fix to main, and nothing while a check fails, nothing changed or main moved" [] {
  let r = repos
  let commit = ^git -C $r.top rev-parse HEAD | str trim
  do {
    cd $r.top
    let path = fix-checkout ".worktrees/ci-fix" $commit
    let unchanged = push-fix $path $commit [] "Fix"
    assert equal $unchanged.pushed ""
    assert str contains $unchanged.note "changed nothing"

    "fixed\n" | save --force ($path | path join file.txt)
    let failing = push-fix $path $commit [{ name: vet, status: failed, report: "x" } { name: vet, status: failed, report: "y" }] "Fix"
    assert equal $failing { pushed: "", note: "These checks still fail after the last round: vet. Nothing pushed." }
    assert equal (^git -C $r.origin rev-parse main | str trim) $commit "a failing fix is never pushed"

    let message = fix-message $commit "https://example.com/run/7" "Fixed the race in X."
    let fixed = push-fix $path $commit [] $message
    assert equal (^git -C $r.origin rev-parse main | str trim) $fixed.pushed
    assert equal (^git -C $r.origin log -1 --format=%B main | str trim) $"Fix main-checks on ($commit | str substring 0..<9)\n\nhttps://example.com/run/7\n\nFixed the race in X."
    assert equal (^git -C $r.origin rev-parse $"($fixed.pushed)^" | str trim) $commit "the fix sits on the commit it fixes"
    assert not ($path | path exists) "the checkout goes once the fix is pushed"

    move-main $r.origin
    ^git fetch -q origin
    let stale = fix-checkout ".worktrees/ci-fix" $fixed.pushed
    "again\n" | save --force ($stale | path join file.txt)
    let moved = push-fix $stale $fixed.pushed [] "Fix"
    assert equal $moved.pushed ""
    assert str contains $moved.note "main moved"
    assert ($stale | path exists) "a checkout with nothing pushed is kept"
  }
  rm --recursive --force $r.top $r.origin
}

def "test the report covers the green, pending, fixed and unfixed paths" [] {
  let found = { commit: abc, subject: "Add X", ci: green, url: "https://example.com/run/7", message: "passed", worktree: "" }
  let none = { tried: [], failures: [], pushed: "", note: "" }
  let green = fix-report $found $none
  assert equal $green.outcome green
  assert equal $green.rounds 0
  assert str contains $green.report "Commit checked: abc \"Add X\""
  assert equal (fix-report ($found | merge { ci: pending, url: "" }) $none).outcome pending
  assert equal (fix-report ($found | merge { ci: cancelled }) $none).outcome cancelled

  let red = $found | merge { ci: red, worktree: ".worktrees/ci-fix" }
  let fixed = fix-report $red { tried: ["Fixed the race."], failures: [], pushed: def, note: "Pushed def to main." }
  assert equal $fixed.outcome fixed
  assert equal $fixed.rounds 1
  assert str contains $fixed.report "Pushed to main: def"
  assert not ($fixed.report | str contains "kept")

  let unfixed = fix-report $red { tried: ["Tried A." "Tried B." "Tried C."], failures: [{ name: vet }], pushed: "", note: "These checks still fail after the last round: vet. Nothing pushed." }
  assert equal $unfixed.outcome unfixed
  assert equal $unfixed.rounds 3
  for want in ["Fix rounds used: 3" "Not fixed: These checks still fail" "1. Tried A." "3. Tried C." "The checkout is kept at .worktrees/ci-fix."] {
    assert str contains $unfixed.report $want
  }
}

def "test push and report read the run state and write theirs" [] {
  let r = repos
  let commit = ^git -C $r.top rev-parse HEAD | str trim
  let dir = tmp state
  let state = $dir | path join state.json
  let updates = $dir | path join updates
  { failures: [], tried: ["Fixed the race."], pushed: "", note: "" } | to json | save $state
  "" | save $updates
  with-env { LOOPRAIL_STATE: $state, LOOPRAIL_STATE_UPDATES: $updates } {
    cd $r.top
    let path = fix-checkout ".worktrees/ci-fix" $commit
    "fixed\n" | save --force ($path | path join file.txt)
    main fix-main push $path $commit "https://example.com/run/7"
    let pushed = ^git -C $r.origin rev-parse main | str trim
    assert equal (open --raw $updates | lines) [$"pushed=($pushed)" $"note=Pushed ($pushed) to main."]
    let found = { commit: $commit, subject: "--Add X", ci: red, url: "https://example.com/run/7", message: "ended failure", worktree: $path }
    { found: $found, failures: [], tried: ["Fixed the race."], pushed: $pushed, note: "" } | to json | save --force $state
    let out = main fix-main report | from json
    assert equal $out.outcome fixed
    assert equal $out.rounds 1
    assert str contains $out.report "\"--Add X\"" "a subject that looks like a flag reaches the report"
  }
  rm --recursive --force $r.top $r.origin $dir
}

def main [] {
  let tests = [
    { name: "ci-state skips a pending or cancelled run and fixes only a red one", run: { test ci-state skips a pending or cancelled run and fixes only a red one } }
    { name: "fix-main check passes only a green start commit, and says what to do otherwise", run: { test fix-main check passes only a green start commit, and says what to do otherwise } }
    { name: "fix-main check fails loudly when it cannot fetch the branch, rather than judging a stale commit", run: { test fix-main check fails loudly when it cannot fetch the branch, rather than judging a stale commit } }
    { name: "the fixer's task names the failed jobs, their failure lines and the end of each failed job's log", run: { test the fixer's task names the failed jobs, their failure lines and the end of each failed job's log } }
    { name: "fix-checkout checks out the commit afresh, dropping what an earlier run left", run: { test fix-checkout checks out the commit afresh, dropping what an earlier run left } }
    { name: "push-fix pushes a passing fix to main, and nothing while a check fails, nothing changed or main moved", run: { test push-fix pushes a passing fix to main, and nothing while a check fails, nothing changed or main moved } }
    { name: "the report covers the green, pending, fixed and unfixed paths", run: { test the report covers the green, pending, fixed and unfixed paths } }
    { name: "push and report read the run state and write theirs", run: { test push and report read the run state and write theirs } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
