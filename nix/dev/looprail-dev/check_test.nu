# Regression tests for the check runner, run by `looprail-dev check tooling`.
use std/assert
use check.nu *
use diff.nu [snapshot]
use task.nu *
use review.nu *

def repo [] {
  let dir = ^mktemp -d -t looprail-check-test.XXXXXX | str trim
  ^git -C $dir init -q
  ^git -C $dir config user.email test@example.com
  ^git -C $dir config user.name test
  "committed\n" | save ($dir | path join file.txt)
  ^git -C $dir add file.txt
  ^git -C $dir commit -q -m init
  $dir
}

def "test list-checks names every registered check" [] {
  let listed = main list-checks | from json | get checks.name
  assert equal $listed (registry | columns)
}

def "test a failure writes its file and a pass removes it" [] {
  let top = repo
  let dir = failure-dir $top
  mkdir $dir
  "stale" | save ($dir | path join tidy.failure)
  let fake = {
    vet: {|c| "diagnostic output\n" | save --raw --append $c.log; error make --unspanned { msg: "boom" } }
    tidy: {|c| null }
  }
  let failed = run-checks $top [vet tidy] --registry $fake
  assert equal $failed [vet]
  assert equal (open --raw ($dir | path join vet.failure)) "diagnostic output\nvet: boom\n"
  assert not ($dir | path join tidy.failure | path exists)
  assert equal (failures $top | get name) [vet]
  rm --recursive --force $top
}

def "test a staged export holds only the index" [] {
  let top = repo
  "staged\n" | save --force ($top | path join file.txt)
  ^git -C $top add file.txt
  "unstaged\n" | save --force ($top | path join file.txt)
  "untracked\n" | save ($top | path join new.txt)
  let snapshot = $top | path join snapshot
  mkdir $snapshot
  export-index $top $snapshot | ignore
  assert equal (open --raw ($snapshot | path join file.txt)) "staged\n"
  assert not ($snapshot | path join new.txt | path exists)
  rm --recursive --force $top
}

def "test every check is a hook and completes" [] {
  let top = ^git rev-parse --show-toplevel | str trim
  let names = registry | columns
  let hooks = open ($top | path join .pre-commit-config.yaml) | get repos.0.hooks.id
  assert equal ($hooks | sort) ($names | sort)
  for file in [_looprail-dev looprail-dev.bash looprail-dev-completions.nu] {
    let text = open --raw ($top | path join nix dev completions $file)
    for name in $names {
      assert str contains $text $name $"($file) does not complete ($name)"
    }
  }
}

def "test a snapshot holds untracked files and leaves the index alone" [] {
  let top = repo
  "untracked\n" | save ($top | path join new.txt)
  let before = ^git -C $top diff --cached --name-only | str trim
  let tree = snapshot $top
  assert equal (^git -C $top ls-tree --name-only $tree | lines) [file.txt new.txt]
  assert equal (^git -C $top diff --cached --name-only | str trim) $before
  rm --recursive --force $top
}

def "test task-init takes over the review findings as feedback" [] {
  let top = repo
  let dir = $top | path join .tmp task
  mkdir (failure-dir $top)
  "old" | save (failure-dir $top | path join vet.failure)
  mkdir ($top | path join .tmp review)
  "## Bug\nbroken\n" | save ($top | path join .tmp review findings.md)
  do { cd $top; main task-init "the task" --feedback "fix it" } | ignore
  assert equal (open --raw ($dir | path join task.md)) "the task"
  assert equal (open --raw ($dir | path join feedback.md)) "fix it\n\n## Bug\nbroken\n"
  assert not (failure-dir $top | path join vet.failure | path exists)
  assert not ($top | path join .tmp review findings.md | path exists)
  do { cd $top; main task-init "the task" } | ignore
  assert not ($dir | path join feedback.md | path exists)
  "## Bug\nbroken\n" | save ($top | path join .tmp review findings.md)
  do { cd $top; main task-init "the task" } | ignore
  assert equal (open --raw ($dir | path join feedback.md)) "## Bug\nbroken\n"
  "## Bug\nbroken\n" | save ($top | path join .tmp review findings.md)
  do { cd $top; main review-findings --clear }
  assert not ($top | path join .tmp review findings.md | path exists)
  rm --recursive --force $top
}

def main [] {
  let tests = [
    { name: "list-checks names every registered check", run: { test list-checks names every registered check } }
    { name: "a failure writes its file and a pass removes it", run: { test a failure writes its file and a pass removes it } }
    { name: "a staged export holds only the index", run: { test a staged export holds only the index } }
    { name: "every check is a hook and completes", run: { test every check is a hook and completes } }
    { name: "a snapshot holds untracked files and leaves the index alone", run: { test a snapshot holds untracked files and leaves the index alone } }
    { name: "task-init takes over the review findings as feedback", run: { test task-init takes over the review findings as feedback } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
