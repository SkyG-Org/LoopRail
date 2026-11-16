# Regression tests for the check runner, run by `looprail-dev check tooling`.
use std/assert
use check.nu *
use diff.nu [snapshot]
use task.nu *
use review.nu *
use worktree.nu *
use merge.nu *
use common.nu [merge-base]
use branch.nu *
use ticket.nu *
use wave.nu *

def repo [] {
  let dir = ^mktemp -d -t looprail-check-test.XXXXXX | str trim
  ^git -C $dir init -q -b main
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

def "test worktree-add makes an untracked branch from origin/main and reuses only its own" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  assert equal (sanitize-branch "feature/123/live trace") "feature-123-live-trace"
  let made = do { cd $top; main worktree-add feature/x .worktrees } | from json
  assert equal $made.worktree ".worktrees/feature-x"
  let wt = $top | path join .worktrees feature-x
  assert equal (^git -C $wt rev-parse --abbrev-ref HEAD | str trim) "feature/x"
  assert equal (^git -C $wt rev-parse HEAD | str trim) (^git -C $top rev-parse origin/main | str trim)
  assert not ((^git -C $wt rev-parse --abbrev-ref "@{upstream}" | complete).exit_code == 0)
  assert equal (do { cd $top; main worktree-add feature/x .worktrees } | from json) $made
  ^git -C $top worktree add -q -b other ($top | path join .worktrees feature-z) origin/main
  assert error { do { cd $top; main worktree-add feature/z .worktrees } }
  mkdir ($top | path join plain feature-q)
  assert error { do { cd $top; main worktree-add feature/q plain } }
  rm --recursive --force $top $origin
}

def "test sanitize-branch makes one folder name" [] {
  assert equal (sanitize-branch "feature/123/live-trace") "feature-123-live-trace"
  assert equal (sanitize-branch "/a//b c:d/") "a-b-c-d"
  assert equal (sanitize-branch "..hidden/v1.2_x") "hidden-v1.2_x"
  assert error { sanitize-branch "///" }
}

def "test merge-main opens a conflicted merge and merge-commit closes it" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  let other = ^mktemp -d -t looprail-other.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git clone -q $origin $other
  ^git -C $other config user.email test@example.com
  ^git -C $other config user.name test
  "main side\n" | save --force ($other | path join file.txt)
  ^git -C $other commit -q -am main
  ^git -C $other push -q origin main
  "branch side\n" | save --force ($top | path join file.txt)
  ^git -C $top commit -q -am branch
  "untracked\n" | save ($top | path join new.txt)
  assert error { do { cd $top; main merge-main } }
  rm ($top | path join new.txt)
  let opened = do { cd $top; main merge-main } | from json
  assert equal $opened.conflicted true
  assert equal $opened.clean []
  assert equal ($opened.conflicts | get files) [[file.txt]]
  assert equal ($opened.conflicts.0.worktree) $top
  assert equal (merge-base $top) (^git -C $top rev-parse origin/main | str trim)
  assert equal (run-checks $top [conflicts]) [conflicts]
  "resolved\n" | save --force ($top | path join file.txt)
  ^git -C $top add file.txt
  assert equal (run-checks $top [conflicts]) []
  do { cd $top; main merge-commit } | ignore
  assert equal (^git -C $top rev-list --parents -n 1 HEAD | split row " " | length) 3
  assert equal ((do { cd $top; main merge-main } | from json).conflicts) []
  do { cd $top; main merge-commit } | ignore
  "other\n" | save ($other | path join other.txt)
  ^git -C $other add other.txt
  ^git -C $other commit -q -m other
  ^git -C $other push -q origin main
  let clean = do { cd $top; main merge-main } | from json
  assert equal [$clean.conflicted $clean.conflicts ($clean.clean | get worktree)] [false [] [$top]]
  assert equal ((do { cd $top; main merge-broken false } | from json).broken) []
  mkdir (failure-dir $top)
  "broke\n" | save (failure-dir $top | path join vet.failure)
  let broken = do { cd $top; main merge-broken false } | from json
  assert equal ($broken.broken | get worktree) [$top]
  assert str contains $broken.broken.0.task "vet"
  assert equal ((do { cd $top; main merge-broken true } | from json).broken) []
  do { cd $top; main merge-commit } | ignore
  assert equal (^git -C $top rev-list --parents -n 1 HEAD | split row " " | length) 3
  rm --recursive --force $top $origin $other
}

def "test ticket-of names the branch and worktree and keeps the comments" [] {
  let issue = { number: 12, title: "Add a --json flag: to validate!", body: "The body.", labels: [{ name: "bug" }], comments: [{ author: { login: "ari" }, body: "Also lint." }] }
  let t = ticket-of $issue ".worktrees"
  assert equal $t.branch "bug/12/add-a-json-flag-to-validate"
  assert equal $t.worktree ".worktrees/bug-12-add-a-json-flag-to-validate"
  assert equal $t.items.0.task "# Add a --json flag: to validate!\n\nThe body.\n\n## Comments\n\n**ari**: Also lint."
  assert equal ($t.items.0 | columns | sort) [branch task worktree worktrees_root]
  let plain = ticket-of ($issue | merge { labels: [], comments: [], body: null }) "wt"
  assert equal $plain.branch "feature/12/add-a-json-flag-to-validate"
  assert equal $plain.items.0.task "# Add a --json flag: to validate!"
}

def "test waves plan the first open wave and go on only once it is closed" [] {
  let waves = parse-waves "16, #17;19,20;21"
  assert equal $waves [[16 17] [19 20] [21]]
  assert equal (plan-wave $waves [17 20 21]) { wave: 1, tickets: [17] }
  assert equal (plan-wave $waves [20]) { wave: 2, tickets: [20] }
  assert equal (plan-wave $waves []) { wave: 0, tickets: [] }
  assert (more-waves $waves 1 [20 21])
  assert not (more-waves $waves 1 [17 20])
  assert not (more-waves $waves 3 [])
  assert not (more-waves $waves 0 [16])
  assert error { parse-waves (1..51 | each {|n| $"($n)" } | str join ";") }
}

def "test main-update fast-forwards main, commit commits only changes and worktree-remove needs the merge" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  let other = ^mktemp -d -t looprail-other.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git -C $top fetch -q origin
  ^git clone -q $origin $other
  ^git -C $other config user.email test@example.com
  ^git -C $other config user.name test
  "main\n" | save ($other | path join main.txt)
  ^git -C $other add main.txt
  ^git -C $other commit -q -m main
  ^git -C $other push -q origin main
  do { cd $top; main main-update } | ignore
  assert equal (^git -C $top rev-parse main | str trim) (^git -C $other rev-parse main | str trim)
  do { cd $top; main worktree-add feature/1/x .worktrees } | ignore
  let wt = $top | path join .worktrees feature-1-x
  assert equal (do { cd $wt; main commit "Nothing" }) null
  "work\n" | save ($wt | path join work.txt)
  do { cd $wt; main commit "Add work" --issue 1 --push } | ignore
  assert equal (^git -C $wt log -1 --format=%s | str trim) "Add work (#1)"
  assert equal (^git -C $origin rev-parse feature/1/x | str trim) (^git -C $wt rev-parse HEAD | str trim)
  assert equal (^git -C $origin rev-parse main | str trim) (^git -C $other rev-parse main | str trim)
  "stray\n" | save ($top | path join stray.txt)
  let before = ^git -C $top rev-parse main | str trim
  assert error { do { cd $top; main commit "On main" --push } }
  assert equal (^git -C $top rev-parse main | str trim) $before
  rm ($top | path join stray.txt)
  assert error { do { cd $top; main worktree-remove .worktrees/feature-1-x } }
  assert ($wt | path exists)
  ^git -C $other pull -q origin main
  ^git -C $other fetch -q origin
  ^git -C $other merge -q --no-edit origin/feature/1/x
  ^git -C $other push -q origin main
  do { cd $top; main worktree-remove .worktrees/feature-1-x } | ignore
  assert not ($wt | path exists)
  assert ((^git -C $top branch --list feature/1/x | str trim) | is-empty)
  assert equal (^git -C $top rev-parse main | str trim) (^git -C $other rev-parse main | str trim)
  rm --recursive --force $top $origin $other
}

def main [] {
  let tests = [
    { name: "list-checks names every registered check", run: { test list-checks names every registered check } }
    { name: "a failure writes its file and a pass removes it", run: { test a failure writes its file and a pass removes it } }
    { name: "a staged export holds only the index", run: { test a staged export holds only the index } }
    { name: "every check is a hook and completes", run: { test every check is a hook and completes } }
    { name: "a snapshot holds untracked files and leaves the index alone", run: { test a snapshot holds untracked files and leaves the index alone } }
    { name: "task-init takes over the review findings as feedback", run: { test task-init takes over the review findings as feedback } }
    { name: "worktree-add makes an untracked branch from origin/main and reuses only its own", run: { test worktree-add makes an untracked branch from origin/main and reuses only its own } }
    { name: "sanitize-branch makes one folder name", run: { test sanitize-branch makes one folder name } }
    { name: "merge-main opens a conflicted merge and merge-commit closes it", run: { test merge-main opens a conflicted merge and merge-commit closes it } }
    { name: "ticket-of names the branch and worktree and keeps the comments", run: { test ticket-of names the branch and worktree and keeps the comments } }
    { name: "waves plan the first open wave and go on only once it is closed", run: { test waves plan the first open wave and go on only once it is closed } }
    { name: "main-update fast-forwards main, commit commits only changes and worktree-remove needs the merge", run: { test main-update fast-forwards main, commit commits only changes and worktree-remove needs the merge } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
