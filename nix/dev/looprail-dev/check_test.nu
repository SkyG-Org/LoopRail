# Regression tests for the check runner, run by `looprail-dev check tooling`.
use std/assert
use check.nu *
use hook.nu *
use task.nu *
use test.nu *
use review.nu *
use worktree.nu *
use merge.nu *
use shared.nu [merge-base merging state-append state-set run-state check-failures record-of go-packages packages_file snapshot failure-dir scratch-dir use-scratch-dir sanitize-branch nix-files]
use gen.nu [tree-state]
use branch.nu *
use ticket.nu *
use wave.nu *
use scope.nu *
use release.nu *
use ci.nu *
use parallel.nu *
use issue.nu *
use project.nu *
use autofix.nu *
use atlas.nu *

const looprail_dev = path self | path dirname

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

# The line of $LOOPRAIL_STATE_UPDATES LINE as {name, append, value}: an
# appended entry and a list are JSON, any other value its text.
def state-update [line: string] {
  let parsed = $line | parse --regex '^(?<name>[^=+]+)(?<op>\+?)=(?<value>.*)$' | first
  let append = $parsed.op == "+"
  let json = $append or ($parsed.value | str starts-with "[")
  { name: $parsed.name, append: $append, value: (if $json { $parsed.value | from json } else { $parsed.value }) }
}

# Runs BODY as a looprail shell step does: STATE as $LOOPRAIL_STATE and an
# empty $LOOPRAIL_STATE_UPDATES, or, with --gate, no updates file. Returns
# {out: <what BODY returned>, updates: [<each line it wrote, as state-update
# reads it>], state: <STATE with them applied>}.
def in-state [state: record, body: closure, --gate] {
  let dir = ^mktemp -d -t looprail-state.XXXXXX | str trim
  let file = $dir | path join state.json
  let updates = $dir | path join updates
  $state | to json --raw | save $file
  "" | save $updates
  let out = try {
    with-env { LOOPRAIL_STATE: $file, LOOPRAIL_STATE_UPDATES: (if $gate { "" } else { $updates }) } { do $body }
  } catch {|e|
    rm --recursive --force $dir
    error make --unspanned { msg: $e.msg }
  }
  let lines = open --raw $updates | lines | where {|l| $l | is-not-empty } | each {|l| state-update $l }
  rm --recursive --force $dir
  let after = $lines | reduce --fold $state {|u, st|
    if $u.append { $st | upsert $u.name (($st | get --optional $u.name | default []) | append [$u.value]) } else { $st | upsert $u.name $u.value }
  }
  { out: $out, updates: $lines, state: $after }
}

# Runs COMMAND, a command of the looprail-dev file MODULE, in a nu of its
# own in TOP, with STATE as $LOOPRAIL_STATE and no updates file, as a
# shell-gate does, and returns what `complete` gives.
def gate-in-state [top: path, state: record, module: string, command: string] {
  let file = ^mktemp -t looprail-state.XXXXXX | str trim
  $state | to json --raw | save --force $file
  let result = with-env { LOOPRAIL_STATE: $file, LOOPRAIL_STATE_UPDATES: "" } {
    do { cd $top; ^nu --no-config-file -c $"use ($looprail_dev)/($module) *; ($command)" } | complete
  }
  rm --force $file
  $result
}

def "test tree-state sees edited, untracked and removed files" [] {
  let top = repo
  let clean = tree-state $top
  assert equal (tree-state $top) $clean
  "new page\n" | save ($top | path join page.md)
  let untracked = tree-state $top
  assert not equal $untracked $clean
  "other text\n" | save --force ($top | path join page.md)
  assert not equal (tree-state $top) $untracked
  rm ($top | path join page.md)
  assert equal (tree-state $top) $clean
  rm ($top | path join file.txt)
  assert not equal (tree-state $top) $clean
  ^git -C $top checkout -q -- file.txt
  "edited\n" | save --force ($top | path join file.txt)
  assert not equal (tree-state $top) $clean
  rm -r $top
}

def "test check list names every registered check" [] {
  let listed = main check list | from json | get checks.name
  assert equal $listed (registry | columns)
}

def "test a failure writes its file and a pass removes it" [] {
  let top = repo
  let dir = failure-dir $top
  mkdir $dir
  "stale" | save ($dir | path join tidy.failure)
  let fake = {
    vet: { tier: commit, run: {|c| "diagnostic output\n" | save --raw --append $c.log; error make --unspanned { msg: "boom" } } }
    tidy: { tier: commit, run: {|c| null } }
  }
  let failed = run-checks $top [vet tidy] --registry $fake
  assert equal $failed [vet]
  assert equal (open --raw ($dir | path join vet.failure)) "diagnostic output\nvet: boom\n"
  assert not ($dir | path join tidy.failure | path exists)
  assert equal (check-runs $top [vet tidy] --registry $fake) [{ name: vet, report: "diagnostic output\nvet: boom\n" }]
  rm --recursive --force $top
}

def "test the checks looprail appends each failed check to its state and hands the failures on" [] {
  let top = repo
  let fake = {
    vet: { tier: commit, run: {|c| "vet output\n" | save --raw --append $c.log; error make --unspanned { msg: "boom" } } }
    tidy: { tier: commit, run: {|c| null } }
    lint: { tier: commit, run: {|c| error make --unspanned { msg: "bad" } } }
  }
  let ran = in-state { failures: [] } {
    for name in [vet tidy lint] { state-append failures (check-runs $top [$name] --registry $fake) }
  }
  assert equal ($ran.updates | each {|u| [$u.name $u.append] }) [[failures true] [failures true]]
  assert equal $ran.state.failures [{ name: vet, report: "vet output\nvet: boom\n" } { name: lint, report: "lint: bad\n" }]
  assert equal (check-failures $ran.state.failures) $ran.state.failures
  assert equal (check-failures []) []
  assert equal (check-failures null) []
  let passed = in-state { failures: [] } { do { cd $top; main check docs --state } }
  assert equal $passed.updates []
  let listed = in-state { failures: $ran.state.failures } { main check list --state | from json }
  assert equal $listed.state.failures []
  assert equal $listed.out.checks.name (registry | columns)
  assert equal (in-state { failures: [] } { main check list false --state | from json }).out { checks: [] }
  rm --recursive --force $top
}

def "test check-failures fails on an entry of another shape, naming it" [] {
  let good = { name: vet, report: "broke\n" }
  assert str contains (error-of { check-failures [$good { file: ".tmp/checks/lint.failure" }] }) "The check failure 1 is not a record with a string name and report"
  assert str contains (error-of { check-failures [$good { file: ".tmp/checks/lint.failure" }] }) "lint.failure"
  assert str contains (error-of { check-failures [{ name: vet }] }) "The check failure 0"
  assert str contains (error-of { check-failures [{ name: 1, report: "x" }] }) "The check failure 0"
  assert str contains (error-of { check-failures ["vet"] }) "The check failure 0"
  assert str contains (error-of { check-failures { name: vet, report: "x" } }) "must be a list"
  let gate = gate-in-state (pwd) { failures: [$good { name: lint }], test_failure: [] } task.nu "main task failures --exit-code"
  assert equal $gate.exit_code 1
  assert str contains $gate.stderr "The check failure 1"
}

def "test a check that fails once and passes its rerun is flaky, not failed" [] {
  let top = repo
  let dir = failure-dir $top
  mkdir $dir
  "stale" | save ($dir | path join vet.failure)
  let marker = $top | path join ran
  let fake = {
    vet: {
      tier: commit
      run: {|c|
        if not ($marker | path exists) {
          "" | save $marker
          "first output\n" | save --raw --append $c.log
          error make --unspanned { msg: "boom" }
        }
      }
    }
  }
  assert equal (run-checks $top [vet] --registry $fake) []
  assert not ($dir | path join vet.failure | path exists)
  assert equal (open --raw ($dir | path join vet.flaky)) "first output\nvet: boom\n"
  assert equal (run-checks $top [vet] --registry $fake) []
  assert not ($dir | path join vet.flaky | path exists)
  rm --recursive --force $top
}

def "test a check that fails twice writes its failure from the rerun" [] {
  let top = repo
  let dir = failure-dir $top
  mkdir $dir
  "stale" | save ($dir | path join vet.flaky)
  let count = $top | path join count
  "0" | save $count
  let fake = {
    vet: {
      tier: commit
      run: {|c|
        let n = (open --raw $count | into int) + 1
        $n | into string | save --force $count
        $"run ($n)\n" | save --raw --append $c.log
        error make --unspanned { msg: "boom" }
      }
    }
  }
  assert equal (run-checks $top [vet] --registry $fake) [vet]
  assert equal (open --raw $count) "2"
  assert equal (open --raw ($dir | path join vet.failure)) "run 2\nvet: boom\n"
  assert not ($dir | path join vet.flaky | path exists)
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

def "test a long Markdown file fails the docs check unless it is let off" [] {
  let top = repo
  let long = 1..301 | each {|n| $"line ($n)" } | str join "\n"
  mkdir ($top | path join docs spec rules) ($top | path join looprail)
  $long | save ($top | path join docs guide.md)
  $long | save ($top | path join docs spec rules steps.md)
  $long | save ($top | path join looprail PROTOCOL.md)
  1..300 | each {|n| $"line ($n)" } | str join "\n" | save ($top | path join README.md)
  assert equal (long-docs $top false) [{ file: "docs/guide.md", lines: 301 }]
  assert equal (run-checks $top [docs]) [docs]
  assert equal (long-docs $top true) [{ file: "docs/guide.md", lines: 301 }]
  rm ($top | path join docs guide.md)
  assert equal (run-checks $top [docs]) []
  rm --recursive --force $top
}

def "test every check has one hook tier and completes" [] {
  let top = ^git rev-parse --show-toplevel | str trim
  let checks = registry
  assert equal (tier-problems $checks) []
  let names = $checks | columns
  let tiered = $tiers | each {|t| tier-checks $t } | flatten
  assert equal ($tiered | sort) ($names | sort) "every check runs in exactly one hook"
  assert equal ($tiered | uniq | length) ($tiered | length)
  assert not ($top | path join .pre-commit-config.yaml | path exists) "the registry is the only list of checks"
  for file in [_looprail-dev looprail-dev.bash looprail-dev-completions.nu] {
    let text = open --raw ($top | path join nix dev completions $file)
    for name in $names {
      assert str contains $text $name $"($file) does not complete ($name)"
    }
  }
}

def "test a check with no tier or an unknown one stops the hooks" [] {
  let run = {|c| null }
  let fake = { vet: { tier: commit, run: $run }, bare: { run: $run }, odd: { tier: merge, run: $run }, closure: $run }
  let problems = tier-problems $fake
  assert equal ($problems | length) 3
  assert str contains ($problems | str join "\n") "bare has no hook tier"
  assert str contains ($problems | str join "\n") "odd has the hook tier merge"
  assert str contains ($problems | str join "\n") "closure has no hook tier"
  assert str contains (error-of { tier-checks commit --registry $fake }) "bare has no hook tier"
  assert equal (tier-checks commit --registry { vet: { tier: commit, run: $run }, web: { tier: push, run: $run } }) [vet]
}

# A fake registry with a check of each tier that records its run, as
# <name> <staged>, in the file RAN, and fails when its name is in FAIL.
def tier-fake [ran: path, fail: list<string> = []] {
  let check = {|name| {|c|
    $"($name) ($c.staged)\n" | save --raw --append $ran
    if $name in $fail { error make --unspanned { msg: $"($name) failed" } }
  } }
  {
    go-format: { tier: commit, run: (do $check go-format) }
    vet: { tier: commit, run: (do $check vet) }
    std: { tier: push, run: (do $check std) }
    web: { tier: push, run: (do $check web) }
  }
}

def "test each hook runs its tier and pre-push the tests, reporting every failure" [] {
  let top = repo
  let ran = $top | path join ran
  let tests = {|| "tests\n" | save --raw --append $ran }
  assert equal (run-hook $top pre-commit --registry (tier-fake $ran) --tests $tests) []
  assert equal (open --raw $ran | lines) ["go-format true" "vet true"]
  rm $ran
  assert equal (run-hook $top pre-push --registry (tier-fake $ran) --tests $tests) []
  assert equal (open --raw $ran | lines) ["std false" "web false" tests]
  rm $ran
  let failing = {|| "tests\n" | save --raw --append $ran; error make --unspanned { msg: "a test failed" } }
  assert equal (run-hook $top pre-push --registry (tier-fake $ran [std]) --tests $failing) [std tests]
  assert equal (open --raw $ran | lines) ["std false" "std false" "web false" tests]
  rm $ran
  assert equal (run-hook $top pre-commit --registry (tier-fake $ran [go-format vet]) --tests $failing) [go-format vet]
  assert not ((open --raw $ran | lines) | any {|l| $l == tests })
  assert str contains (error-of { run-hook $top post-merge --registry (tier-fake $ran) }) "Unknown hook: post-merge"
  rm --recursive --force $top
}

# Points TOP's hooks at a folder whose pre-commit, pre-push and
# pre-merge-commit hooks always fail, so a commit, merge or push that runs a
# hook fails.
def failing-hooks [top: path] {
  let dir = ^mktemp -d -t looprail-hooks.XXXXXX | str trim
  for hook in [pre-commit pre-push pre-merge-commit] {
    let file = $dir | path join $hook
    "#!/bin/sh\necho hook ran >&2\nexit 1\n" | save $file
    ^chmod +x $file
  }
  ^git -C $top config core.hooksPath $dir
  $dir
}

def "test every commit, merge and push looprail-dev makes skips the hooks" [] {
  let sources = glob ($looprail_dev | path join "*.nu") | where {|f| ($f | path basename) != "check_test.nu" }
  let calls = $sources | each {|f|
    open --raw $f | lines | enumerate
      | where {|l| $l.item =~ '\^git\b.*\s(commit|push|merge)\s' or $l.item =~ 'git-locked\b.*\s(commit|push|merge)\s' }
      | where {|l| $l.item !~ '\smerge\s+--(no-commit|ff-only)\s' }
      | each {|l| { file: ($f | path basename), line: ($l.index + 1), text: ($l.item | str trim) } }
  } | flatten
  assert ($calls | is-not-empty)
  let hooked = $calls | where {|c| $c.text !~ '--no-verify' }
  assert equal $hooked [] "a commit, merge or push in looprail-dev runs the hooks"
  let top = repo
  let hooks = failing-hooks $top
  "more\n" | save --force ($top | path join file.txt)
  assert error { ^git -C $top commit -q -am hooked } "the failing hooks run"
  rm --recursive --force $top $hooks
}

# A command named looprail-dev in a folder of its own, which records each call
# as <args> <GIT_DIR> in CALLS and exits 1 while the file FAIL exists.
def fake-looprail-dev [dir: path] {
  let file = $dir | path join looprail-dev
  $"#!/bin/sh\necho \"$* ${GIT_DIR:-none} $\(pwd\)\" >> '($dir)/calls'\n[ ! -e '($dir)/fail' ]\n" | save $file
  ^chmod +x $file
}

def "test the tracked hooks call looprail-dev hook in a worktree and stop on failure" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  let bin = ^mktemp -d -t looprail-bin.XXXXXX | str trim
  let hooks = $looprail_dev | path join .. .. .. .githooks
  cp --recursive $hooks ($top | path join .githooks)
  ^git -C $top add .githooks
  ^git -C $top commit -q --no-verify -m hooks
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git -C $top config core.hooksPath .githooks
  fake-looprail-dev $bin
  do { cd $top; main worktree add feature/h .worktrees } | ignore
  let wt = $top | path join .worktrees feature-h
  with-env { PATH: ([$bin] ++ $env.PATH) } {
    "work\n" | save ($wt | path join work.txt)
    ^git -C $wt add work.txt
    ^git -C $wt commit -q -m work
    ^git -C $wt push -q origin feature/h:refs/heads/feature/h
    "" | save ($bin | path join fail)
    "more\n" | save --force ($wt | path join work.txt)
    assert error { ^git -C $wt commit -q -am more }
    ^git -C $wt commit -q --no-verify -am more
    assert error { ^git -C $wt push -q origin feature/h:refs/heads/feature/h }
    ^git -C $wt push -q origin --delete feature/h
  }
  let calls = open --raw ($bin | path join calls) | lines
  let real = $wt | path expand
  assert equal $calls [
    $"hook pre-commit none ($real)" $"hook pre-push none ($real)" $"hook pre-commit none ($real)" $"hook pre-push none ($real)"
  ]
  rm --recursive --force $top $origin $bin
}

def error-of [run: closure] {
  try { do $run; null } catch {|e| $e.msg }
}

def "test every fixer names a check that exists, and every fixer and group completes" [] {
  let registry = fixers
  for f in ($registry | transpose name fixer) {
    assert ($f.fixer.check in (registry | columns)) $"the fixer ($f.name) names the check ($f.fixer.check), which does not exist"
    assert ($f.fixer.group | is-not-empty) $"the fixer ($f.name) has no group"
  }
  let groups = fixer-groups $registry
  for g in $groups { assert ($g not-in ($registry | columns)) $"the group ($g) is also a fixer's name" }
  for file in [_looprail-dev looprail-dev.bash looprail-dev-completions.nu] {
    let text = open --raw ($looprail_dev | path join .. completions $file)
    for name in ([list] ++ $groups ++ ($registry | columns)) {
      assert str contains $text $name $"($file) does not complete auto-fix ($name)"
    }
  }
}

def "test auto-fix lists the groups and runs the fixers of a group in order past one that fails" [] {
  let top = repo
  let ran = $top | path join ran
  "" | save $ran
  let fake = {
    a: { group: one, check: vet, run: {|t| "a\n" | save --append ($t | path join ran) } }
    b: { group: two, check: vet, run: {|t| "b\n" | save --append ($t | path join ran); error make --unspanned { msg: "boom" } } }
    c: { group: one, check: vet, run: {|t| error make --unspanned { msg: "boom" } } }
    d: { group: one, check: vet, run: {|t| "d\n" | save --append ($t | path join ran) } }
  }
  assert equal (fixer-groups $fake) [one two]
  assert equal (fixers-of $fake one) [a c d]
  assert equal (fixers-of $fake b) [b]
  assert equal (fixers-of $fake all) [a b c d]
  assert str contains (error-of { fixers-of $fake nosuch }) "use list, all, one, two, a, b, c, d"
  assert equal (run-fixers $top (fixers-of $fake one) --registry $fake) [c]
  assert equal (open --raw $ran) "a\nd\n"
  assert equal (run-fixers $top [b] --registry $fake) [b]
  assert equal (main auto-fix list | from json) { groups: (fixer-groups (fixers) | each {|g| { name: $g } }) }
  rm --recursive --force $top
}

def "test the packages file is read from the given checkout and names the file and key it lacks" [] {
  let top = repo
  let file = $top | path join $packages_file
  assert str contains (error-of { go-packages $top binary }) $"($packages_file) is missing"
  mkdir ($file | path dirname)
  "binary = [" | save $file
  assert str contains (error-of { go-packages $top binary }) $"($packages_file) is not valid TOML"
  "binary = \"./cmd\"\n[checks]\nstd = [{ run = \"^TestX\", packages = [\"./a\", \"./b\"] }, { skip = \"^TestY\", packages = [\"./c\"] }]\nmcp = [{ run = \"^TestZ\" }]\nacp = [{ packages = \"./d\" }]\n" | save --force $file
  assert equal (go-packages $top binary) "./cmd"
  assert equal (go-test-runs $top std) [[-run "^TestX" ./a ./b] [-skip "^TestY" ./c]]
  assert equal (error-of { go-packages $top generator }) $"($packages_file) has no key generator."
  assert equal (error-of { go-test-runs $top shell }) $"($packages_file) has no key checks.shell."
  assert equal (error-of { go-test-runs $top mcp }) $"($packages_file) has no key checks.mcp.0.packages."
  assert str contains (error-of { go-test-runs $top acp }) "checks.acp.0.packages is not a list"
  rm --recursive --force $top
}

def "test every package in the packages file is in the checkout" [] {
  let top = ^git rev-parse --show-toplevel | str trim
  let go = $top | path join looprail
  let checks = registry | columns | where {|name| (go-packages $top checks | get --optional $name) != null }
  assert equal $checks [parity generated format std mcp acp shell web]
  let packages = $checks | each {|name| go-test-runs $top $name | flatten | where {|a| $a | str starts-with "." } } | flatten
  for dir in ([(go-packages $top generator) (go-packages $top binary) (go-packages $top demo)] ++ $packages) {
    assert ($go | path join $dir | path exists) $"looprail/($dir) is not in the checkout"
  }
  for read in (go-packages $top read_by_tests | transpose file dirs) {
    assert ($top | path join $read.file | path exists) $"($read.file) is not in the checkout"
    for dir in $read.dirs { assert ($top | path join $dir | path exists) $"($dir) is not in the checkout" }
  }
}

def "test every demo has its file and is completed" [] {
  let top = ^git rev-parse --show-toplevel | str trim
  let demos = { home: demo.toml, parallel: parallel.toml, foreach: foreach.toml, wave: wave.toml, state: state.toml }
  let dir = $top | path join looprail (go-packages $top demo)
  for demo in ($demos | transpose name file) {
    assert ($dir | path join $demo.file | path exists) $"the ($demo.name) demo's ($demo.file) is not in ($dir)"
    for file in [_looprail-dev looprail-dev.bash looprail-dev-completions.nu] {
      let text = open --raw ($looprail_dev | path join .. completions $file)
      assert str contains $text $demo.name $"($file) does not complete the ($demo.name) demo"
    }
  }
  let unknown = ^nu --no-config-file ($looprail_dev | path join main.nu) demo nosuch | complete
  assert not ($unknown.exit_code == 0) "looprail-dev demo nosuch runs"
  assert str contains $unknown.stderr "use home, parallel, foreach, wave or state"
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

def "test nix-files finds the files of a worktree and skips the folders inside it" [] {
  let dir = ^mktemp -d -t looprail-check-test.XXXXXX | str trim
  let top = $dir | path join .worktrees feature-x
  for f in [flake.nix nix/a.nix .worktrees/other/b.nix .direnv/c.nix vendor/d.nix nix/vendor/e.nix .tmp/f.nix result/g.nix] {
    mkdir ($top | path join $f | path dirname)
    "{ }\n" | save ($top | path join $f)
  }
  assert equal (nix-files $top) [flake.nix nix/a.nix]
  rm --recursive --force $dir
}

def "test task init puts the feedback and the notes handed on in the state" [] {
  let top = repo
  mkdir ($top | path join .tmp review)
  "## Bug\nbroken\n" | save ($top | path join .tmp review findings.md)
  let init = {|feedback, notes| (in-state { notes: [], blocked: "Needs an LRP.", test_failure: [{ name: tests, report: "old" }] } { do { cd $top; main task init --feedback $feedback --notes $notes } }).state }
  let first = do $init "fix it" "[]"
  assert equal $first.notes [{ from: input, text: "fix it" }]
  assert equal $first.blocked ""
  assert equal $first.test_failure []
  assert ($top | path join .tmp review findings.md | path exists)
  assert equal (do $init "" "").notes []
  let handed = [{ from: merge, text: "Resolve the merge." } { from: review, text: "## Bug\n\nbroken" } { from: review, text: " " }] | to json --raw
  assert equal (do $init "fix it" $handed).notes [{ from: input, text: "fix it" } { from: merge, text: "Resolve the merge." } { from: review, text: "## Bug\n\nbroken" }]
  assert equal (do $init "" ([{ from: review, text: "## Bug\n\nbroken" }] | to json --raw)).notes [{ from: review, text: "## Bug\n\nbroken" }]
  assert str contains (error-of { do $init "" "not json" }) "--notes is not valid JSON"
  assert str contains (error-of { do $init "" '{"from": "merge", "text": "x"}' }) "--notes must be a JSON list"
  assert str contains (error-of { do $init "" '[{"from": "input", "text": "x"}]' }) "The note 0"
  assert str contains (error-of { do $init "" '[{"from": "merge"}]' }) "The note 0"
  assert not ($top | path join .tmp task | path exists)
  do { cd $top; main review findings --clear }
  assert not ($top | path join .tmp review findings.md | path exists)
  rm --recursive --force $top (scratch-dir $top)
}

def "test task round hands implement the feedback in the state and empties it" [] {
  let merge = [{ from: merge, text: "Resolve file.txt." }]
  let review = [{ from: review, text: "## Bug\n\nbroken" }]
  let ran = in-state { merge_feedback: $merge, review_feedback: $review } { main task round --task "Add a" --worktree ".worktrees/a" --feedback "fix it" | from json }
  assert equal $ran.out.items [{ task: "Add a", worktree: ".worktrees/a", feedback: "fix it", handed_notes: (($merge ++ $review) | to json --raw) }]
  assert equal [$ran.state.merge_feedback $ran.state.review_feedback] [[] []]
  let first = in-state { merge_feedback: [], review_feedback: [] } { main task round --task "Add a" | from json }
  assert equal $first.out.items [{ task: "Add a", worktree: ".", feedback: "", handed_notes: "[]" }]
  let wave = in-state { review_feedback: $review } { main task round --noted --task "" --worktree "/w" | from json }
  assert equal ($wave.updates | get name) [review_feedback]
  assert equal ($wave.out.items | get handed_notes) [($review | to json --raw)]
  assert str contains $wave.out.items.0.task "No task was given"
  assert equal (in-state { review_feedback: [] } { main task round --noted --task "Add a" | from json }).out { items: [] }
  let top = repo
  assert equal (gate-in-state $top { merge_feedback: [] } task.nu "main task feedback merge_feedback").exit_code 0
  assert equal (gate-in-state $top {} task.nu "main task feedback merge_feedback").exit_code 0
  let gate = gate-in-state $top { review_feedback: $review } task.nu "main task feedback review_feedback"
  assert equal $gate.exit_code 1
  assert str contains $gate.stderr "## Bug"
  rm --recursive --force $top
}

def "test review must-fix and review feedback set the state from the findings" [] {
  let findings = [{ title: "Bug", body: "broken" } { title: "Leak", body: "it leaks" }] | each {|f| $f | to json --raw }
  let kept = in-state { must_fix: [] } { main review must-fix ...$findings }
  assert equal $kept.state.must_fix [{ title: "Bug", body: "broken" } { title: "Leak", body: "it leaks" }]
  let fed = in-state { review_feedback: [{ from: review, text: "old" }] } { main review feedback ...$findings }
  assert equal $fed.state.review_feedback [{ from: review, text: "## Bug\n\nbroken" } { from: review, text: "## Leak\n\nit leaks" }]
  assert equal (in-state { review_feedback: [{ from: review, text: "old" }] } { main review feedback }).state.review_feedback []
  assert str contains (error-of { in-state { must_fix: [] } { main review must-fix '{"title": "Bug"}' } }) "The finding 0 is not a record"
  assert str contains (error-of { in-state { review_feedback: [] } { main review feedback ($findings.0) "not json" } }) "The finding 1 is not valid JSON"
}

def "test task init empties a scratch folder in the cache that looprail-dev then uses" [] {
  let top = repo
  let cache = ^mktemp -d -t looprail-cache.XXXXXX | str trim
  with-env { XDG_CACHE_HOME: $cache } {
    let first = do { cd $top; main task init } | from json
    assert equal $first.tmpdir (scratch-dir $top)
    assert ($first.tmpdir | str starts-with ($cache | path join lrt))
    assert (($first.tmpdir | path basename | str length) == 8)
    "left over" | save ($first.tmpdir | path join old)
    let again = do { cd $top; main task init } | from json
    assert equal $again.tmpdir $first.tmpdir
    assert equal (ls $again.tmpdir | length) 0
    let seen = do { cd $top; use-scratch-dir; [$env.TMPDIR $env.GOTMPDIR] }
    assert equal $seen [$first.tmpdir $first.tmpdir]
    rm --recursive $first.tmpdir
    let unset = do { cd $top; use-scratch-dir; $env.GOTMPDIR? }
    assert ($unset != $first.tmpdir)
  }
  rm --recursive --force $top $cache
}

def "test task failures lists failed checks and tests and fails the gate" [] {
  let top = repo
  let none = { failures: [], test_failure: [] }
  let checks = [{ name: vet, report: "vet broke\n" }]
  let tests = { failures: $checks, test_failure: [{ name: tests, report: (1..120 | each {|n| $"line ($n)" } | str join "\n") }] }
  let failures = {|state| (in-state $state { do { cd $top; main task failures } }).out | from json }
  assert equal (do $failures $none).failures []
  assert equal (do $failures {}).failures []
  assert equal ((in-state $none { do { cd $top; main task failures --report } }).out | from json) { failed: false, report: "" }
  assert equal (do $failures $tests).failures.name [vet tests]
  assert equal (do $failures { failures: $checks, test_failure: [] }).failures.name [vet]
  let reported = (in-state $tests { do { cd $top; main task failures --report } }).out | from json
  assert equal $reported.failed true
  assert str contains $reported.report "## vet\n\nvet broke\n\n## tests, the last 100 of its 120 lines\n\nline 21\n"
  assert ($reported.report | str ends-with "line 120")
  let gate = gate-in-state $top { failures: $checks, test_failure: [{ name: tests, report: "go test broke" }] } task.nu "main task failures --exit-code"
  assert equal $gate.exit_code 1
  assert str contains $gate.stderr "vet broke"
  assert str contains $gate.stderr "go test broke"
  assert equal (gate-in-state $top $none task.nu "main task failures --exit-code").exit_code 0
  let broken = (in-state $tests { do { cd $top; main task broken --task "Add a" } }).out | from json | get broken
  assert equal ($broken | length) 1
  assert equal $broken.0.task "Add a"
  assert equal $broken.0.worktree $top
  assert str contains $broken.0.feedback "these failed: vet, tests."
  assert str contains $broken.0.feedback "## vet\n\nvet broke"
  assert equal ((in-state $none { do { cd $top; main task broken --task "Add a" } }).out | from json) { broken: [] }
  rm --recursive --force $top
}

def "test a check report over 128 KB reaches the gate and the fixer through the state" [] {
  let top = repo
  let line = "x" | fill --width 999 --character "x"
  let long = 1..200 | each {|n| $"($n) ($line)" } | str join "\n"
  assert (($long | str length) > 131072)
  let state = { failures: [{ name: lint, report: $long } { name: vet, report: "vet broke" }], test_failure: [{ name: tests, report: $long }] }
  let gate = gate-in-state $top $state task.nu "main task failures --exit-code"
  assert equal $gate.exit_code 1
  assert str contains $gate.stderr $"200 ($line)"
  let report = gate-in-state $top $state task.nu "main task failures --report"
  assert equal $report.exit_code 0 $report.stderr
  let reported = $report.stdout | from json
  assert str contains $reported.report "## lint, the last 21845 characters of its 200 lines"
  assert str contains $reported.report "## vet\n\nvet broke"
  assert ($reported.report | str ends-with $"200 ($line)")
  assert (($reported.report | str length) < 70000)
  let broken = gate-in-state $top $state task.nu "main task broken --task 'Add a'"
  assert equal $broken.exit_code 0 $broken.stderr
  assert (($broken.stdout | from json | get broken.0.feedback | str length) < 70000)
  rm --recursive --force $top
}

def "test test all records a failure of the tests in the state and passes" [] {
  let go = ^mktemp -d -t looprail-go.XXXXXX | str trim
  let fake = $go | path join go
  "#!/bin/sh\nif [ -n \"$FAIL\" ]; then echo 'FAIL x'; exit 1; fi\necho ok\n" | save $fake
  ^chmod +x $fake
  let run = {|fail| with-env { PATH: ($env.PATH | prepend $go), FAIL: $fail } { in-state { test_failure: [{ name: tests, report: "old" }] } { main test all --state } } }
  let failed = do $run "1"
  assert equal ($failed.state.test_failure | get name) [tests]
  assert str contains $failed.state.test_failure.0.report "FAIL x"
  assert equal (do $run "").state.test_failure []
  rm --recursive --force $go
}

const affected_module = "example.com/lr"

# A made-up package list, as affected-selection takes it: a is imported by b,
# b by c, a/sub and d import nothing, and the module's root package imports d.
def affected-pkgs [] {
  let p = {|d| $"($affected_module)/internal/($d)" }
  [
    { path: $affected_module, dir: "looprail", deps: [(do $p d)] }
    { path: (do $p a), dir: "looprail/internal/a", deps: [] }
    { path: (do $p a/sub), dir: "looprail/internal/a/sub", deps: [] }
    { path: (do $p b), dir: "looprail/internal/b", deps: [(do $p a)] }
    { path: (do $p c), dir: "looprail/internal/c", deps: [(do $p b) (do $p a)] }
    { path: (do $p d), dir: "looprail/internal/d", deps: [] }
  ]
}

def affected-reads [] { { "docs/cli.md": ["looprail/internal/b"], "docs/spec/": ["looprail/internal/d"] } }

def affected [files: any, reads: record = {}] { affected-selection $files (affected-pkgs) $reads $affected_module }

def "test affected selects the package a change is in and its importers, and no other" [] {
  let m = $affected_module
  assert equal (affected [looprail/internal/a/a.go] (affected-reads)) [$"($m)/internal/a" $"($m)/internal/b" $"($m)/internal/c"]
  assert equal (affected [looprail/internal/a/sub/s.go] (affected-reads)) [$"($m)/internal/a/sub"]
  assert equal (affected [looprail/internal/c/c_test.go looprail/internal/c/testdata/x.json]) [$"($m)/internal/c"]
  assert equal (affected [looprail/internal/d/d.go]) [$m $"($m)/internal/d"]
  assert equal (affected [looprail/main.go]) [$m]
}

def "test affected selects what a read_by_tests file or folder names, and less without the entry" [] {
  let m = $affected_module
  let reads = affected-reads
  assert equal (affected [docs/cli.md] $reads) [$"($m)/internal/b" $"($m)/internal/c"]
  assert equal (affected [docs/cli.md] ($reads | reject "docs/cli.md")) []
  assert equal (affected [docs/spec/rules/file.md] $reads) [$m $"($m)/internal/d"]
  assert equal (affected [docs/spec/rules/file.md] ($reads | reject "docs/spec/")) []
  assert equal (affected [docs/spec.md docs/cli.md.orig] $reads) [] "a key matches only its own file or what is below its folder"
  assert equal (affected [docs/cli.md looprail/internal/a/sub/s.go] $reads) [$"($m)/internal/a/sub" $"($m)/internal/b" $"($m)/internal/c"]
  assert equal (affected [docs/cli.md looprail/internal/a/sub/s.go] ($reads | reject "docs/cli.md")) [$"($m)/internal/a/sub"]
}

def "test affected selects everything for the module and flake files and with no merge base" [] {
  for f in [looprail/go.mod looprail/go.sum flake.nix flake.lock] {
    assert equal (affected [docs/other.md $f] (affected-reads)) ["./..."] $"($f) does not select everything"
  }
  assert equal (affected null (affected-reads)) ["./..."]
  assert equal (affected [nix/flake.nix docs/flake.lock]) [] "only the files at their own paths change everything"
}

def "test affected selects nothing for a change that reaches no package" [] {
  assert equal (affected [] (affected-reads)) []
  assert equal (affected [docs/development.md README.md nix/dev/looprail-dev/test.nu] (affected-reads)) []
}

def "test test affected and race run go test on what the changes of the branch reach" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git -C $top fetch -q origin
  ^git -C $top switch -q -c feature/x
  mkdir ($top | path join nix dev) ($top | path join looprail internal a) ($top | path join docs)
  "[read_by_tests]\n\"docs/cli.md\" = [\"looprail/internal/b\"]\n" | save ($top | path join $packages_file)
  let go = ^mktemp -d -t looprail-go.XXXXXX | str trim
  let calls = $go | path join calls
  let fake = [
    '#!/bin/sh'
    'if [ "$1" = list ] && [ "$2" = -m ]; then echo example.com/lr; exit 0; fi'
    'if [ "$1" = list ]; then'
    '  d=$(pwd -P)'
    '  echo "example.com/lr $d"'
    '  echo "example.com/lr/internal/a $d/internal/a"'
    '  echo "example.com/lr/internal/b $d/internal/b example.com/lr/internal/a"'
    '  exit 0'
    'fi'
    'echo "$*" >> "$GO_CALLS"'
  ]
  $fake | str join "\n" | save ($go | path join go)
  ^chmod +x ($go | path join go)
  let run = {|mode|
    rm --force $calls
    with-env { PATH: ($env.PATH | prepend $go), GO_CALLS: $calls } { do { cd $top; main test $mode } }
    if ($calls | path exists) { open --raw $calls | lines } else { [] }
  }
  "package a\n" | save ($top | path join looprail internal a a.go)
  assert equal (do $run affected) ["test example.com/lr/internal/a example.com/lr/internal/b"]
  assert equal (do $run race) ["test -race example.com/lr/internal/a example.com/lr/internal/b"]
  rm ($top | path join looprail internal a a.go)
  "# CLI\n" | save ($top | path join docs cli.md)
  assert equal (do $run affected) ["test example.com/lr/internal/b"]
  rm ($top | path join docs cli.md)
  "# Other\n" | save ($top | path join docs other.md)
  assert equal (do $run affected) [] "a change that reaches nothing runs no go test"
  "go 1.25\n" | save ($top | path join looprail go.mod)
  assert equal (do $run affected) ["test ./..."]
  rm ($top | path join looprail go.mod)
  ^git -C $top remote remove origin
  assert equal (do $run affected) ["test ./..."] "with no merge base it tests everything"
  rm --recursive --force $top $origin $go
}

def "test task blocked fails the gate with the coder note and task init clears it" [] {
  let top = repo
  let clear = gate-in-state $top { blocked: "" } task.nu "main task blocked"
  assert equal $clear.exit_code 0
  assert equal $clear.stderr ""
  assert equal (gate-in-state $top {} task.nu "main task blocked").exit_code 0
  let stopped = gate-in-state $top { blocked: "Needs an LRP for step timeouts." } task.nu "main task blocked"
  assert equal $stopped.exit_code 1
  assert str contains $stopped.stderr "Needs an LRP for step timeouts."
  let cleared = in-state { blocked: "Needs an LRP for step timeouts." } { do { cd $top; main task init } }
  assert equal (gate-in-state $top $cleared.state task.nu "main task blocked").exit_code 0
  rm --recursive --force $top (scratch-dir $top)
}

def format-repo [] {
  let top = repo
  let files = {
    "looprail/internal/spec/version.go": "package spec\n\nconst Version = \"0.1.0\"\n"
    "looprail/internal/spec/since.go": "package spec\n\n// The table.\nvar SinceTable = map[int][]string{1: {\"metadata\"}}\n"
    "looprail/looprail.schema.json": "{\"description\": \"A file.\", \"properties\": {\"description\": {\"type\": \"string\", \"description\": \"What it does.\"}}}\n"
    "docs/spec/rules/file.md": "# Rules\n\n<a id=\"name-required\"></a>**`name-required`**: The name is missing.\n"
    "docs/spec/file.md": "# The file\n"
    "looprail/internal/spec/lrp/proposals/0000-proposals.md": "---\nlrp: 0\nsince: 0.1.0\n---\n"
  }
  for f in ($files | transpose path text) {
    mkdir ($top | path join $f.path | path dirname)
    $f.text | save ($top | path join $f.path)
  }
  ^git -C $top add -A
  ^git -C $top commit -q -m format
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git -C $top fetch -q origin
  ^git -C $top switch -q -c feature/x
  { top: $top, origin: $origin }
}

def edit [top: path, file: string, from: string, to: string] {
  let path = $top | path join $file
  open --raw $path | str replace $from $to | save --raw --force $path
}

def "test the lrp check needs a new LRP and a bump for a format change" [] {
  let r = format-repo
  let top = $r.top
  let problems = {|| lrp-problems $top $top false | str join "\n" }
  assert equal (do $problems) ""
  edit $top docs/spec/file.md "file" "looprail file"
  edit $top docs/spec/rules/file.md "is missing" "is not set"
  edit $top looprail/looprail.schema.json "What it does." "One sentence on what it does."
  edit $top looprail/internal/spec/since.go "The table." "The since table."
  assert equal (do $problems) "" "a change to wording alone is no format change"
  edit $top looprail/internal/spec/since.go "1: {\"metadata\"}" "1: {\"metadata\"}, 2: {\"step.timeout\"}"
  let none = do $problems
  assert str contains $none "These files changed the looprail file format:\n  looprail/internal/spec/since.go"
  assert str contains $none "spec.Version in looprail/internal/spec/version.go is still 0.1.0"
  assert str contains $none "No new LRP was added"
  edit $top docs/spec/rules/file.md "<a id" "<a id=\"timeout-range\"></a>**`timeout-range`**: Out of range.\n\n<a id"
  assert str contains (do $problems) "  docs/spec/rules/file.md"
  edit $top looprail/internal/spec/version.go "0.1.0" "0.2.0"
  let lrp = $top | path join looprail/internal/spec/lrp/proposals/0001-timeouts.md
  "---\nlrp: 1\nsince: 0.1.1\n---\n" | save $lrp
  assert str contains (do $problems) "No new LRP has since: 0.2.0, the new spec.Version: looprail/internal/spec/lrp/proposals/0001-timeouts.md has since: 0.1.1"
  "---\nlrp: 1\nsince: 0.2.0\n---\n" | save --force $lrp
  assert equal (do $problems) "" "a format change with a new LRP and the bump passes, untracked or not"
  ^git -C $top add -A
  ^git -C $top commit -q -m timeouts
  assert equal (do $problems) ""
  assert equal (lrp-problems $top $top true) [] "the staged index is compared with the merge-base too"
  ^git -C $top switch -q main
  ^git -C $top merge -q --ff-only feature/x
  assert equal (lrp-problems $top $top false) [] "main passes"
  rm --recursive --force $top $r.origin
}

def "test the lrp check takes a draft LRP that the change implements" [] {
  let r = format-repo
  let top = $r.top
  let lrp = $top | path join looprail/internal/spec/lrp/proposals/0001-timeouts.md
  "---\nlrp: 1\nstatus: draft\nsince:\n---\n" | save $lrp
  "---\nlrp: 0\nsince: 0.1.0\n---\n\nMore.\n" | save --force ($top | path join looprail/internal/spec/lrp/proposals/0000-proposals.md)
  ^git -C $top add -A
  ^git -C $top commit -q -m "draft LRP"
  ^git -C $top push -q origin feature/x:refs/heads/main
  ^git -C $top fetch -q origin
  let problems = {|| lrp-problems $top $top false | str join "\n" }
  assert equal (do $problems) ""
  edit $top looprail/internal/spec/since.go "1: {\"metadata\"}" "1: {\"metadata\"}, 2: {\"step.timeout\"}"
  edit $top looprail/internal/spec/version.go "0.1.0" "0.2.0"
  edit $top looprail/internal/spec/lrp/proposals/0000-proposals.md "More." "Edited."
  assert str contains (do $problems) "No new LRP was added" "an edit to an implemented LRP does not count"
  "---\nlrp: 1\nstatus: draft\nsince:\n---\n\nEdited.\n" | save --force $lrp
  assert str contains (do $problems) "No new LRP was added" "an edit to a draft that leaves it a draft does not count"
  "---\nlrp: 1\nstatus: implemented\nsince: 0.1.1\n---\n" | save --force $lrp
  assert str contains (do $problems) "No new LRP has since: 0.2.0"
  "---\nlrp: 1\nstatus: implemented\nsince: 0.2.0\n---\n" | save --force $lrp
  assert equal (do $problems) "" "implementing a draft LRP from main passes"
  rm --recursive --force $top $r.origin
}

def "test the lrp check fails a version bump with no LRP and points to the rule" [] {
  let r = format-repo
  let top = $r.top
  edit $top looprail/internal/spec/version.go "0.1.0" "0.2.0"
  let found = lrp-problems $top $top false
  assert equal $found ["spec.Version in looprail/internal/spec/version.go changed from 0.1.0 to 0.2.0." "No new LRP was added under looprail/internal/spec/lrp/proposals/, and no draft one implemented."]
  let failed = run-checks $top [lrp]
  assert equal $failed [lrp]
  let failure = open --raw (failure-dir $top | path join lrp.failure)
  assert str contains $failure "changed from 0.1.0 to 0.2.0"
  assert str contains $failure "Behaviour you must not break\" in AGENTS.md"
  rm --recursive --force $top $r.origin
}

def "test worktree add makes an untracked branch from origin/main and reuses only its own" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  assert equal (sanitize-branch "feature/123/live trace") "feature-123-live-trace"
  let made = do { cd $top; main worktree add feature/x .worktrees } | from json
  assert equal $made.worktree ".worktrees/feature-x"
  let wt = $top | path join .worktrees feature-x
  assert equal (^git -C $wt rev-parse --abbrev-ref HEAD | str trim) "feature/x"
  assert equal (^git -C $wt rev-parse HEAD | str trim) (^git -C $top rev-parse origin/main | str trim)
  assert not ((^git -C $wt rev-parse --abbrev-ref "@{upstream}" | complete).exit_code == 0)
  assert equal (do { cd $top; main worktree add feature/x .worktrees } | from json) $made
  ^git -C $top worktree add -q -b other ($top | path join .worktrees feature-z) origin/main
  assert error { do { cd $top; main worktree add feature/z .worktrees } }
  mkdir ($top | path join plain feature-q)
  assert error { do { cd $top; main worktree add feature/q plain } }
  rm --recursive --force $top $origin
}

def "test wave start hands the task on in its item and leaves no task file" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  let waves = [{ number: 1, title: "One", goal: "Do it.", tasks: [{ id: "1.1", title: "T", body: "B", type: "feature", category: "easy", files: ["a.go"] }] }]
  let started = in-state { plan: [], done: [] } { do { cd $top; main wave start main .worktrees ...($waves | each {|w| $w | to json --raw }) --title "A plan" --summary "Why." --task "the whole task" } | from json }
  assert equal $started.out { branch: "feature/a-plan", worktree: ".worktrees/feature-a-plan", items: [{ worktree: ".worktrees/feature-a-plan", task: "the whole task" }] }
  assert equal $started.state.plan $waves
  assert not ($top | path join .worktrees feature-a-plan .tmp | path exists)
  assert error { do { cd $top; main wave start main .worktrees --title "A plan" --summary "Why." } }
  assert str contains (error-of { do { cd $top; main wave start main .worktrees "not json" --title "A plan" --summary "Why." } }) "The wave 0 of the plan is not valid JSON"
  rm --recursive --force $top $origin
}

def "test wave next picks the first wave not yet done and wave more goes on until every wave is" [] {
  let top = repo
  let task = {|id| { id: $id, title: $"T($id)", body: "B", type: "feature", category: "easy", files: [$"($id).go"] } }
  let plan = [{ number: 1, title: "One", goal: "G", tasks: [(do $task "1.1")] } { number: 2, title: "Two", goal: "G", tasks: [(do $task "2.1") (do $task "2.2")] }]
  let next = {|done| (in-state { plan: $plan, done: $done } { do { cd $top; main wave next $top wt true } | from json }).out }
  let first = do $next []
  assert equal $first.wave 1
  assert equal ($first.items.0.tasks | from json) [{ id: "1.1", task: "# T1.1\n\nB", category: "easy", files: ["1.1.go"] }]
  assert equal [$first.items.0.branch $first.items.0.worktrees_root $first.items.0.push_remote] [main wt true]
  let finished = in-state { plan: $plan, done: [] } { main wave finish 1 }
  assert equal $finished.state.done [1]
  assert equal (in-state $finished.state { main wave finish 1 }).updates []
  assert equal (do $next $finished.state.done).wave 2
  assert equal (gate-in-state $top $finished.state wave.nu "main wave more").exit_code 1
  let all = { plan: $plan, done: [1 2] }
  assert equal (do $next $all.done) { wave: 0, items: [] }
  assert equal (gate-in-state $top $all wave.nu "main wave more").exit_code 0
  assert error { do { cd $top; main wave next $top } }
  rm --recursive --force $top
}

def "test parallel cleanup removes a merged task worktree reached through a link" [] {
  let top = repo | path expand
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  let links = ^mktemp -d -t looprail-link.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  let link = $links | path join repo
  ^ln -s $top $link
  let planned = in-state { task_worktrees: [] } { do { cd $link; main parallel plan '[{"task": "Add a", "category": "easy"}]' feat .worktrees } | from json }
  assert equal ($planned.state.task_worktrees | get dir) [($top | path join .worktrees feat--1)]
  assert equal $planned.out.checkout.worktree [".worktrees/feat"]
  assert str contains $planned.out.checkout.0.task "## Task 1\n\nAdd a"
  let tasks = $planned.state.task_worktrees | update dir {|t| $link | path join .worktrees $t.branch }
  do { cd $link; main worktree add feat--1 .worktrees --base feat } | ignore
  let task = $top | path join .worktrees feat--1
  "a\n" | save ($task | path join a.txt)
  ^git -C $task add a.txt
  ^git -C $task commit -q -m "Add a"
  let feat = $link | path join .worktrees feat
  ^git -C $feat merge -q --no-ff --no-edit feat--1
  assert equal (gate-in-state $feat { task_worktrees: $tasks } parallel.nu "main parallel merged").exit_code 0
  in-state { task_worktrees: $tasks } { do { cd $feat; main parallel cleanup } } | ignore
  assert not ($task | path exists)
  assert ((^git -C $top branch --list feat--1 | str trim) | is-empty)
  assert error { do { cd $feat; main parallel cleanup } }
  rm --recursive --force $top $origin $links
}

def "test sanitize-branch makes one folder name" [] {
  assert equal (sanitize-branch "feature/123/live-trace") "feature-123-live-trace"
  assert equal (sanitize-branch "/a//b c:d/") "a-b-c-d"
  assert equal (sanitize-branch "..hidden/v1.2_x") "hidden-v1.2_x"
  assert error { sanitize-branch "///" }
}

def "test merge main opens a conflicted merge and merge commit closes it" [] {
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
  let hooks = failing-hooks $top
  "untracked\n" | save ($top | path join new.txt)
  assert error { do { cd $top; main merge main } }
  rm ($top | path join new.txt)
  let opened = do { cd $top; main merge main } | from json
  assert equal $opened.conflicted true
  assert equal $opened.clean []
  assert equal ($opened.conflicts | get files) [[file.txt]]
  assert equal ($opened.conflicts.0.worktree) $top
  assert str contains $opened.conflicts.0.task "No task was given"
  assert str contains $opened.conflicts.0.feedback "conflicts in: file.txt"
  assert equal (merge-base $top) (^git -C $top rev-parse origin/main | str trim)
  assert equal (run-checks $top [conflicts]) [conflicts]
  "resolved\n" | save --force ($top | path join file.txt)
  ^git -C $top add file.txt
  assert equal (run-checks $top [conflicts]) []
  do { cd $top; main merge commit } | ignore
  assert equal (^git -C $top rev-list --parents -n 1 HEAD | split row " " | length) 3
  assert equal ((do { cd $top; main merge main } | from json).conflicts) []
  do { cd $top; main merge commit } | ignore
  "other\n" | save ($other | path join other.txt)
  ^git -C $other add other.txt
  ^git -C $other commit -q -m other
  ^git -C $other push -q origin main
  let clean = do { cd $top; main merge main } | from json
  assert equal [$clean.conflicted $clean.open $clean.conflicts ($clean.clean | get worktree)] [false true [] [$top]]
  assert equal $opened.open false
  assert equal ((do { cd $top; main merge broken false } | from json).broken) []
  let checks = { failures: [{ name: vet, report: "broke\n" }] }
  assert equal ((in-state { failures: [] } { do { cd $top; main merge broken false } }).out | from json | get broken) []
  let broken = (in-state $checks { do { cd $top; main merge broken false --task "the branch's task" } }).out | from json
  assert equal ($broken.broken | get worktree) [$top]
  assert equal $broken.broken.0.task "the branch's task"
  assert str contains $broken.broken.0.feedback "vet"
  assert equal ((in-state $checks { do { cd $top; main merge broken true } }).out | from json | get broken) []
  do { cd $top; main merge commit } | ignore
  assert equal (^git -C $top rev-list --parents -n 1 HEAD | split row " " | length) 3
  rm --recursive --force $top $origin $other $hooks
}

def "test merge early merges main before the review only when asked and main moved" [] {
  let top = repo
  ".tmp/\n" | save ($top | path join .gitignore)
  ^git -C $top add .gitignore
  ^git -C $top commit -q -m ignore
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  let other = ^mktemp -d -t looprail-other.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git -C $top fetch -q origin
  ^git clone -q $origin $other
  ^git -C $other config user.email test@example.com
  ^git -C $other config user.name test
  let none = { conflicted: false, open: false, clean: [] }
  let settle = {|state, message, conflicted| in-state $state { do { cd $top; main merge settle $message $conflicted } } }
  "work\n" | save --force ($top | path join file.txt)
  assert equal (do { cd $top; main merge early "" } | from json) $none
  assert equal (do { cd $top; main merge early "Work (#1)" } | from json) $none
  assert equal (^git -C $top rev-list --count HEAD | str trim) "2"
  assert equal (do $settle { merge_feedback: [{ from: merge, text: "old" }] } "Work (#1)" false).state.merge_feedback []
  "main side\n" | save --force ($other | path join file.txt)
  ^git -C $other commit -q -am main
  ^git -C $other push -q origin main
  let opened = do { cd $top; main merge early "Work (#1)" } | from json
  assert equal $opened { conflicted: true, open: false, clean: [] }
  assert equal (^git -C $top log -1 --format=%s HEAD | str trim) "Work (#1)"
  assert (merging $top)
  assert equal (do $settle { merge_feedback: [] } "" true).state.merge_feedback []
  let conflicted = (do $settle { merge_feedback: [] } "Work (#1)" true).state.merge_feedback
  assert equal ($conflicted | get from) [merge]
  assert str contains $conflicted.0.text "file.txt"
  assert not ($top | path join .tmp merge | path exists)
  assert (merging $top)
  "resolved\n" | save --force ($top | path join file.txt)
  ^git -C $top add file.txt
  assert equal (do { cd $top; main merge early "Work (#1)" } | from json) $none
  assert not (merging $top)
  assert equal (^git -C $top rev-list --parents -n 1 HEAD | split row " " | length) 3
  "other\n" | save ($other | path join other.txt)
  ^git -C $other add other.txt
  ^git -C $other commit -q -m other
  ^git -C $other push -q origin main
  "more\n" | save ($top | path join more.txt)
  let clean = do { cd $top; main merge early "Fix (#1)" } | from json
  assert equal [$clean.conflicted $clean.open ($clean.clean | get worktree)] [false true [$top]]
  assert equal (^git -C $top log -1 --format=%s HEAD | str trim) "Fix (#1)"
  let broke = (do $settle { failures: [{ name: vet, report: "broke\n" }], merge_feedback: [] } "Fix (#1)" false).state.merge_feedback
  assert str contains $broke.0.text "vet"
  assert (merging $top)
  let gate = gate-in-state $top { merge_feedback: $broke } task.nu "main task feedback merge_feedback"
  assert equal $gate.exit_code 1
  assert str contains $gate.stderr "vet"
  assert equal (do $settle { failures: [], merge_feedback: $broke } "Fix (#1)" false).state.merge_feedback []
  assert not (merging $top)
  assert equal (^git -C $top rev-list --parents -n 1 HEAD | split row " " | length) 3
  rm --recursive --force $top $origin $other
}

def "test a plan keeps tasks whose files overlap out of one wave" [] {
  let task = {|id, files| { id: $id, title: "T", body: "B", type: "feature", category: "easy", files: $files } }
  let plan = {|tasks| { title: "P", summary: "S", waves: [{ number: 1, title: "W", goal: "G", tasks: $tasks }] } }
  assert (paths-overlap "a/b/" "./a/b/c.js")
  assert (paths-overlap "x.go" "x.go")
  assert not (paths-overlap "a/b" "a/bc.js")
  assert equal (plan-problems (do $plan [(do $task "1.1" [a.go]) (do $task "1.2" [b.go])])) []
  let shared = plan-problems (do $plan [(do $task "1.1" [web/assets/ a.go]) (do $task "1.2" [web/assets/page.js]) (do $task "1.3" [a.go])])
  assert equal ($shared | length) 2
  assert str contains $shared.0 "tasks 1.1 and 1.2 both touch web/assets/"
  assert str contains $shared.1 "tasks 1.1 and 1.3 both touch a.go"
}

def "test ticket-of names the branch and worktree and keeps the comments" [] {
  let issue = { number: 12, title: "Add a --json flag: to validate!", body: "The body.", labels: [{ name: "bug" }], comments: [{ author: { login: "ari" }, body: "Also lint." }] }
  let t = ticket-of $issue ".worktrees"
  assert equal $t.branch "bug/12/add-a-json-flag-to-validate"
  assert equal $t.worktree ".worktrees/bug-12-add-a-json-flag-to-validate"
  assert equal $t.items.0.task "# Add a --json flag: to validate!\n\nThe body.\n\n## Comments\n\n**ari**: Also lint."
  assert equal ($t.items.0 | columns | sort) [against branch task worktree worktrees_root]
  assert equal $t.items.0.against ""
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

def "test scope read sets the task in the state and scope print records what is wrong with a plan, then fails on it" [] {
  let top = repo
  let waves = [{ number: 1, title: "One", goal: "Do it.", tasks: [{ id: "1.1", title: "T", body: "B", type: "feature", category: "easy", files: ["a.go"] }] }]
  let read = in-state {} { do { cd $top; main scope read "# Task a\n\nIn two lines." | from json } }
  assert equal $read.out { source: "text", title: "Task a" }
  assert equal $read.state.scoped_task [{ source: "text", title: "Task a", text: "# Task a\n\nIn two lines." }]
  assert error { do { cd $top; main scope read } }
  let good = in-state { plan: $waves } { main scope print --record --title "A plan" --summary "Why." }
  assert equal $good.state.plan_problems []
  assert equal ((in-state { plan: $waves } { main scope print --title "A plan" --summary "Why." }).out | from json | get tasks) 1
  let bad = [{ number: 2, title: "One", goal: "Do it.", tasks: [] }]
  let recorded = in-state { plan: $bad } { main scope print --record --title "A plan" --summary "" }
  assert equal $recorded.state.plan_problems ["the plan has no summary" "wave 1 is numbered 2; waves are numbered from 1 in order" "wave 1 has no tasks"]
  assert error { in-state { plan: $bad } { main scope print --title "A plan" --summary "" } }
  assert error { in-state {} { main scope print --title "A plan" --summary "Why." } }
  rm --recursive --force $top
}

def "test scope print gives each wave of the plan as JSON, which wave start takes" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  let task = {|id| { id: $id, title: $"T($id)", body: "B", type: "feature", category: "easy", files: [$"($id).go"] } }
  let waves = [{ number: 1, title: "One", goal: "G", tasks: [(do $task "1.1")] } { number: 2, title: "Two", goal: "G", tasks: [(do $task "2.1") (do $task "2.2")] }]
  let printed = (in-state { plan: $waves } { main scope print --title "A plan" --summary "Why." }).out | from json
  assert equal ($printed.wave_json | length) 2
  assert equal ($printed.wave_json | each {|w| $w | describe }) ["string" "string"]
  assert equal ($printed.wave_json | each {|w| $w | from json }) $waves
  assert not ($printed.wave_json | any {|w| $w | str contains "\n" })
  let started = in-state { plan: [], done: [] } { do { cd $top; main wave start main .worktrees ...$printed.wave_json --title "A plan" --summary "Why." } | from json }
  assert equal $started.state.plan $waves
  rm --recursive --force $top $origin
}

def "test branch update-main fast-forwards main, branch commit commits only changes and worktree remove needs the merge into origin/main and leaves main alone" [] {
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
  do { cd $top; main branch update-main } | ignore
  assert equal (^git -C $top rev-parse main | str trim) (^git -C $other rev-parse main | str trim)
  do { cd $top; main worktree add feature/1/x .worktrees } | ignore
  let wt = $top | path join .worktrees feature-1-x
  let hooks = failing-hooks $top
  assert equal (do { cd $wt; main branch commit "Nothing" }) null
  "work\n" | save ($wt | path join work.txt)
  do { cd $wt; main branch commit "Add work" --issue 1 --push } | ignore
  assert equal (^git -C $wt log -1 --format=%s | str trim) "Add work (#1)"
  assert equal (^git -C $origin rev-parse feature/1/x | str trim) (^git -C $wt rev-parse HEAD | str trim)
  assert equal (^git -C $origin rev-parse main | str trim) (^git -C $other rev-parse main | str trim)
  "stray\n" | save ($top | path join stray.txt)
  let before = ^git -C $top rev-parse main | str trim
  assert error { do { cd $top; main branch commit "On main" --push } }
  assert equal (^git -C $top rev-parse main | str trim) $before
  rm ($top | path join stray.txt)
  assert error { do { cd $top; main worktree remove .worktrees/feature-1-x } }
  assert ($wt | path exists)
  ^git -C $other pull -q origin main
  ^git -C $other fetch -q origin
  ^git -C $other merge -q --no-edit origin/feature/1/x
  ^git -C $other push -q origin main
  let main_before = ^git -C $top rev-parse main | str trim
  "mine\n" | save ($top | path join mine.txt)
  do { cd $top; main worktree remove .worktrees/feature-1-x } | ignore
  assert not ($wt | path exists)
  assert ((^git -C $top branch --list feature/1/x | str trim) | is-empty)
  assert equal (^git -C $top rev-parse main | str trim) $main_before
  assert not equal (^git -C $top rev-parse origin/main | str trim) $main_before
  assert equal (^git -C $top rev-parse origin/main | str trim) (^git -C $other rev-parse main | str trim)
  assert equal (open --raw ($top | path join mine.txt)) "mine\n"
  rm --recursive --force $top $origin $other $hooks
}

def "test a release compares main with since, the last release or the first commit" [] {
  let releases = [
    { tagName: "looprail-2026.01.01-000000-aaaaaaa", createdAt: "2026-01-01T00:00:00Z" }
    { tagName: "looprail-2026.03.01-000000-bbbbbbb", createdAt: "2026-03-01T00:00:00Z" }
    { tagName: "other-1.0", createdAt: "2026-04-01T00:00:00Z" }
  ]
  assert equal (last-release $releases) "looprail-2026.03.01-000000-bbbbbbb"
  assert equal (last-release ($releases | first 1)) "looprail-2026.01.01-000000-aaaaaaa"
  assert equal (last-release []) ""
  let top = repo
  let first = ^git -C $top rev-parse HEAD | str trim
  release-ready $top
  "readme\n" | save ($top | path join README.md)
  assert error { release-ready $top }
  ^git -C $top add README.md
  ^git -C $top commit -q -m readme
  ^git -C $top tag looprail-1
  let none = release-of $top "" ""
  assert equal [$none.previous $none.base $none.changed $none.docs] ["none" $first false []]
  mkdir ($top | path join looprail)
  "package main\n" | save ($top | path join looprail main.go)
  ^git -C $top add looprail
  ^git -C $top commit -q -m code
  let since_tag = release-of $top "" looprail-1
  let tagged = ^git -C $top rev-parse looprail-1 | str trim
  assert equal [$since_tag.previous $since_tag.base $since_tag.changed] [looprail-1 $tagged true]
  assert equal $since_tag.docs [{ against: $tagged }]
  assert str contains $since_tag.paths "docs/looprail-install.md"
  assert equal (release-of $top HEAD looprail-1).changed false
  assert error { release-of $top nope "" }
  ^git -C $top switch -q -c work
  assert error { release-ready $top }
  rm --recursive --force $top
}

def "test release docs pushes main and publishing needs every binary of the HEAD version" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  "synced\n" | save --force ($top | path join file.txt)
  do { cd $top; main release docs } | ignore
  assert equal (^git -C $top log -1 --format=%s | str trim) "Sync the docs for the looprail release"
  assert equal (^git -C $origin rev-parse main | str trim) (^git -C $top rev-parse HEAD | str trim)
  do { cd $top; main release docs } | ignore
  ^git -C $top switch -q -c work
  "more\n" | save --force ($top | path join file.txt)
  assert error { do { cd $top; main release docs } }
  let commit = ^git -C $top rev-parse main | str trim
  let short = $commit | str substring 0..6
  assert equal (release-version-of $"2026.11.16-205420-($short)" $commit) $"2026.11.16-205420-($short)"
  assert error { release-version-of $"2026.11.16-205420-($short)-dirty" $commit }
  assert error { release-version-of "dev" $commit }
  assert error { release-version-of "2026.11.16-205420-0000000" $commit }
  assert equal (binary-version $"2026.11.16-205420-($short) \(spec 0.1.0\)\n") $"2026.11.16-205420-($short)"
  assert equal (binary-version "dev (spec 0.1.0)") "dev"
  let dir = dist-dir $top
  mkdir $dir
  "linux amd64" | save ($dir | path join looprail-linux-amd64)
  assert error { write-sums $dir }
  "linux arm64" | save ($dir | path join looprail-linux-arm64)
  "darwin arm64" | save ($dir | path join looprail-darwin-arm64)
  let files = write-sums $dir
  assert equal ($files | path basename) [looprail-linux-amd64 looprail-linux-arm64 looprail-darwin-arm64 SHA256SUMS]
  let sums = do { cd $dir; ^sha256sum looprail-linux-amd64 looprail-linux-arm64 looprail-darwin-arm64 }
  assert equal (open --raw ($dir | path join SHA256SUMS)) $"($sums)\n"
  assert equal (release-body "https://github.com/o/r" $commit "## Features") $"![LoopRails]\(https://github.com/o/r/raw/($commit)/assets/looprails.svg\)\n\n## Features"
  rm --recursive --force $top $origin
}

def "test the follow-up groups every finding the reviews left by category" [] {
  let top = repo
  assert equal (all-findings $top) []
  let dir = $top | path join .tmp review
  mkdir $dir
  "## Leak\nThe handle leaks.\n" | save ($dir | path join findings.md)
  "## Tests\nMore tests.\n" | save ($dir | path join optional-findings.md)
  "" | save ($dir | path join ignored-findings.md)
  let found = all-findings $top
  assert equal ($found | get name) [must_fix optional_fix]
  let body = followup-body 7 "https://example/pr/1" $found
  assert str contains $body "### must_fix, left unfixed\n\n#### Leak\nThe handle leaks."
  assert str contains $body "### optional_fix\n\n#### Tests\nMore tests."
  assert str contains $body "#7"
  assert not ($body | str contains "### ignore")
  rm --recursive --force $top
}

def "test every command is nested under its use and no flat name is left" [] {
  let main = $looprail_dev | path join main.nu
  let names = ^nu --no-config-file -c $"source '($main)'; scope commands | where name starts-with 'main' | get name | to json --raw" | from json
  let nested = [
    "check" "check list" "hook pre-commit" "hook pre-push" "auto-fix" "lint" "test" "gen" "run" "demo"
    "diff compute" "task init" "task round" "task feedback" "task failures" "task broken" "task blocked" "review findings" "review must-fix" "review feedback" "review followup"
    "worktree add" "worktree remove" "merge main" "merge broken" "merge commit" "merge early" "merge settle"
    "branch update-main" "branch commit" "branch push" "branch land" "ticket read" "pr open" "pr merge" "issue create" "issue fields" "scope filed" "scope link"
    "project set" "project file" "project read" "project verdicts" "project waves" "project move"
    "ci check" "ci diagnose" "ci pr-open" "ci run" "ci verdict"
    "wave plan" "wave done" "wave report" "wave more" "wave start" "wave next" "wave overlaps" "wave finish"
    "parallel plan" "parallel strays" "parallel overlaps" "parallel merge" "parallel merged" "parallel cleanup"
    "release check" "release docs" "release version" "release build" "release publish"
    "atlas scan" "atlas report"
  ]
  for name in $nested { assert ($"main ($name)" in $names) $"looprail-dev ($name) is not defined" }
  let nu_completions = open --raw ($looprail_dev | path join .. completions looprail-dev-completions.nu)
  for name in ($nested | where {|n| $n != "run" }) {
    assert str contains $nu_completions $"\"looprail-dev ($name)\"" $"the nu completions do not offer ($name)"
  }
  for file in [_looprail-dev looprail-dev.bash] {
    let text = open --raw ($looprail_dev | path join .. completions $file)
    for word in ($nested | split row " " | uniq) {
      assert str contains $text $word $"($file) does not complete ($word)"
    }
  }
  let flat = [
    list-checks diff-compute task-init review-findings followup worktree-add worktree-remove
    merge-main merge-broken merge-commit main-update commit pr-open pr-merge
    wave-plan wave-done wave-report release-check release-docs release-version release-build release-publish
  ]
  for name in $flat { assert ($"main ($name)" not-in $names) $"looprail-dev ($name) is still defined" }
  let ticket = ^nu --no-config-file $main ticket 1 | complete
  assert not ($ticket.exit_code == 0) "looprail-dev ticket <issue> still runs"
}

def gh-calls [dir: path] { open --raw ($dir | path join calls) }

def "test issue create labels the type and area, makes a missing area label and lists the related issues" [] {
  let dir = ^mktemp -d -t looprail-gh.XXXXXX | str trim
  fake-gh $dir
  [{ name: "area: repo-quality" } { name: "chore" }] | to json | save ($dir | path join labels.json)
  assert equal (issue-labels "needs-scoping" "docs") { labels: [chore "needs: scoping" "area: docs"], type: "Task" }
  assert equal (issue-body "B\n" "") "B"
  let filed = with-gh $dir { main issue create "T" "## Summary\n\nB\n" --area cli --type follow-up --related "- #3 (open) https://x/3: the same crash" } | from json
  assert equal $filed { url: "https://github.com/o/r/issues/42", number: 42 }
  let calls = gh-calls $dir
  assert str contains $calls "label create area: cli --description The looprail command line"
  assert str contains $calls "--body ## Summary\n\nB\n\n## Related issues\n\n- #3 (open) https://x/3: the same crash --label chore --label followup --label area: cli --type Task"
  "" | save --force ($dir | path join calls)
  let bug = with-gh $dir { main issue create "U" "Body" --area repo-quality --type bug } | from json
  assert equal $bug.number 43
  let calls = gh-calls $dir
  assert not ($calls | str contains "label create") "an area label that exists is made again"
  assert str contains $calls "--body Body --label bug --label area: repo-quality --type Bug"
  assert error { with-gh $dir { main issue create "V" "Body" --type nope } }
  assert error { with-gh $dir { main issue create "V" "Body" --area nope } }
  assert error { with-gh $dir { main issue create "two\nlines" "Body" } }
  rm --recursive --force $dir
}

def "test issue fields sets Priority and Effort and fails when the read-back differs" [] {
  let dir = ^mktemp -d -t looprail-gh.XXXXXX | str trim
  fake-gh $dir
  let shows = {|priority, effort|
    { data: { node: { issueFieldValues: { nodes: [{ name: $priority, field: { name: "Priority" } } {} { name: $effort, field: { name: "Effort" } }] } } } } | to json | save --force ($dir | path join fields.json)
  }
  do $shows "High" "Low"
  assert equal (with-gh $dir { main issue fields 42 --priority High --effort Low } | from json) { priority: "High", effort: "Low" }
  let calls = gh-calls $dir
  assert str contains $calls "issue view 42 --json id"
  assert str contains $calls 'setIssueFieldValue(input: { issueId: "I_42", issueFields: [{ fieldId: "IFSS_kgDOAvK2_Q", singleSelectOptionId: "IFSSO_kgDOBSlXVg" }, { fieldId: "IFSS_kgDOAvK3BQ", singleSelectOptionId: "IFSSO_kgDOBSlXZQ" }] })'
  assert error { with-gh $dir { main issue fields 42 --priority High --effort Medium } }
  "" | save --force ($dir | path join calls)
  assert error { with-gh $dir { main issue fields 42 --priority Huge --effort Low } }
  assert error { with-gh $dir { main issue fields 42 --priority High } }
  assert not (gh-calls $dir | str contains "mutation") "a value that is not an option was set"
  rm --recursive --force $dir
}

def "test the follow-up is listed for file-issue in the area of its issue, and none without findings" [] {
  let top = repo
  let dir = ^mktemp -d -t looprail-gh.XXXXXX | str trim
  fake-gh $dir
  assert equal (with-gh $dir { cd $top; main review followup 7 "Fix it" "https://example/pr/1" } | from json) { items: [] }
  assert equal (gh-calls $dir) "" "no findings asked gh anything"
  mkdir ($top | path join .tmp review)
  "## Leak\nThe handle leaks.\n" | save ($top | path join .tmp review findings.md)
  { labels: [{ name: "bug" } { name: "area: cli" }] } | to json | save ($dir | path join issue-7.json)
  let listed = with-gh $dir { cd $top; main review followup 7 "Fix it" "https://example/pr/1" } | from json
  assert equal ($listed.items | length) 1
  assert equal ($listed.items.0 | reject body) { title: "Follow-ups for #7: Fix it", area: "cli", type: "follow-up" }
  assert str contains $listed.items.0.body "#### Leak"
  assert not (gh-calls $dir | str contains "issue create") "review followup filed the issue itself"
  assert equal (followup-area ["area: nope" "bug"]) "repo-quality"
  rm --recursive --force $top $dir
}

def "test scope issues lists the issues of a plan and scope link links what file-issue filed" [] {
  let task = {|id, files, area| { id: $id, title: $"Task ($id)", body: "B", type: "bug", category: "easy", files: $files, area: $area } }
  let waves = [{ number: 1, title: "One", goal: "Do it.", tasks: [(do $task "1.1" [a.go] "cli") (do $task "1.2" [b.go] "cli")] }]
  let listed = in-state { plan: $waves, filed: [{ key: "parent", number: 1, url: "old" }] } { main scope issues "#3" --title "A plan" --summary "Why." | from json | get items }
  assert equal $listed.state.filed [] "an earlier run's filed issues are kept"
  let items = $listed.out
  assert equal ($items | get key) [parent wave-1 task-1.1 task-1.2]
  assert equal ($items | get area | uniq) [cli]
  assert equal ($items | get type) [feature feature bug bug]
  assert str contains $items.2.body "Task 1.1 of wave 1 of the plan \"A plan\"."
  assert error { in-state { plan: $waves, filed: [] } { main scope link "#3" --title "A plan" --summary "Why." } }
  let dir = ^mktemp -d -t looprail-gh.XXXXXX | str trim
  fake-gh $dir
  mut state = { plan: $waves, filed: [] }
  for i in ($items | enumerate) {
    let n = 10 + $i.index
    $state = (in-state $state { main scope filed $i.item.key $n $"https://github.com/o/r/issues/($n)" }).state
    { id: $"I_($n)", body: $"($i.item.body)\n\n## Related issues\n\n- #1" } | to json | save ($dir | path join $"issue-($n).json")
  }
  assert equal ($state.filed | get key) ($items | get key)
  let final = $state
  let linked = with-gh $dir { (in-state $final { main scope link "#3" --title "A plan" --summary "Why." }).out } | from json
  assert equal $linked { url: "https://github.com/o/r/issues/10", waves: "12,13" }
  let calls = gh-calls $dir
  assert str contains $calls "-F parent=I_10 -F child=I_11"
  assert str contains $calls "-F parent=I_11 -F child=I_13"
  assert str contains $calls "Wave 1 of 1 of #10. Its tasks"
  assert str contains $calls "Task 1.2 of wave 1 (#11) of #10.\n\n## Related issues"
  assert str contains $calls "## Waves\n\n- #11 Wave 1: One\n  - #12 1.1 Task 1.1\n  - #13 1.2 Task 1.2\n\n## Related issues"
  rm --recursive --force $dir
}

def fake-gh [dir: path] {
  let script = '#!/bin/sh
echo "$*" >> "$FAKE_GH/calls"
arg() { echo "$*" | sed "s/.*$1 \\([^ ]*\\).*/\\1/" | tr / -; }
case "$1 $2" in
  "run list") cat "$FAKE_GH/list-$(arg --branch "$@").json" 2>/dev/null || echo "[]" ;;
  "run view") case "$*" in *--log-failed*) cat "$FAKE_GH/log.txt" ;; *) cat "$FAKE_GH/view-$3.json" ;; esac ;;
  "workflow run") b=$(arg --ref "$@"); cp "$FAKE_GH/dispatch-$b.json" "$FAKE_GH/list-$b.json"; echo "https://github.com/o/r/actions/runs/dispatched" ;;
  "label list") cat "$FAKE_GH/labels.json" 2>/dev/null || echo "[]" ;;
  "label create" | "issue edit") ;;
  "issue create") n=$(cat "$FAKE_GH/next" 2>/dev/null || echo 42); echo $((n + 1)) > "$FAKE_GH/next"; echo "https://github.com/o/r/issues/$n" ;;
  "repo view") echo '{"nameWithOwner": "o/r"}' ;;
  "issue view") cat "$FAKE_GH/issue-$3.json" 2>/dev/null || echo "{\"id\": \"I_$3\", \"labels\": [], \"body\": \"\"}" ;;
  "api graphql") case "$*" in *addProjectV2ItemById*) cat "$FAKE_GH/item.json" ;; *mutation*) echo "{}" ;; *) cat "$FAKE_GH/fields.json" ;; esac ;;
  *) echo "unexpected gh $*" >&2; exit 3 ;;
esac
'
  $script | save --force ($dir | path join gh)
  ^chmod +x ($dir | path join gh)
  "" | save --force ($dir | path join calls)
}

def with-gh [dir: path, body: closure] {
  with-env { PATH: ($env.PATH | prepend $dir), FAKE_GH: $dir } { do $body }
}

def gh-run [id: int, sha: string, conclusion: string, --status: string = "completed", --jobs: list = []] {
  { databaseId: $id, headSha: $sha, status: $status, conclusion: $conclusion, event: "workflow_dispatch", url: $"https://ci/($id)", createdAt: "2026-11-19T10:00:00Z", jobs: $jobs }
}

def "test ci check names a fix only for a red run and diagnose prefers the failure of the branch" [] {
  let dir = ^mktemp -d -t looprail-gh.XXXXXX | str trim
  fake-gh $dir
  [(gh-run 3 "1111111aaaa" "cancelled") (gh-run 2 "abcdef1234" "failure")] | to json | save ($dir | path join list-main.json)
  let red = with-gh $dir { main ci check main .w } | from json
  assert equal $red.fix [{ branch: "fix/ci/abcdef1", worktrees_root: ".w", worktree: ".w/fix-ci-abcdef1" }]
  [(gh-run 4 "2222222bbbb" "success")] | to json | save --force ($dir | path join list-main.json)
  assert equal (with-gh $dir { main ci check } | from json) { fix: [] }
  [(gh-run 2 "abcdef1234" "failure") (gh-run 4 "2222222bbbb" "success")] | to json | save --force ($dir | path join list-main.json)
  let jobs = [
    { name: "lint", status: "completed", conclusion: "success", steps: [] }
    { name: "tests (-race)", status: "completed", conclusion: "failure", steps: [{ name: "Unit tests", conclusion: "failure" } { name: "Race tests", conclusion: "skipped" }] }
  ]
  gh-run 2 "abcdef1234" "failure" --jobs $jobs | to json | save ($dir | path join view-2.json)
  "tests (-race)\tUnit tests\t2026-11-19T10:01:02.1234567Z --- FAIL: TestRace\n" | save ($dir | path join log.txt)
  let first = with-gh $dir { main ci diagnose fix/ci/abcdef1 .w/fix-ci-abcdef1 } | from json
  assert equal [$first.branch $first.worktree] ["fix/ci/abcdef1" ".w/fix-ci-abcdef1"]
  assert str contains $first.task "https://ci/2"
  assert str contains $first.task "- tests (-race) (failure): failed at `Unit tests`"
  assert str contains $first.task "### tests (-race)\n\n```\n--- FAIL: TestRace\n```"
  assert not ($first.task | str contains "- lint")
  [(gh-run 6 "3333333cccc" "failure")] | to json | save ($dir | path join list-fix-ci-abcdef1.json)
  gh-run 6 "3333333cccc" "failure" | to json | save ($dir | path join view-6.json)
  let again = with-gh $dir { main ci diagnose fix/ci/abcdef1 .w/fix-ci-abcdef1 } | from json
  assert str contains $again.task "https://ci/6"
  assert str contains $again.task "failed before any job ran"
  rm --recursive --force $dir
}

# A repo with an origin, on the branch fix/ci/abcdef1 pushed to it with one
# commit beyond main: { top, origin, sha }.
def ci-branch [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git -C $top switch -q -c fix/ci/abcdef1
  "fixed\n" | save --force ($top | path join file.txt)
  ^git -C $top commit -q -am fix
  ^git -C $top push -q origin fix/ci/abcdef1:refs/heads/fix/ci/abcdef1
  { top: $top, origin: $origin, sha: (^git -C $top rev-parse HEAD | str trim) }
}

def "test ci run prints only its JSON on stdout and what gh prints on stderr" [] {
  let branch = ci-branch
  let sha = $branch.sha
  let dir = ^mktemp -d -t looprail-gh.XXXXXX | str trim
  fake-gh $dir
  [(gh-run 7 $sha "success" --status "queued")] | to json | save ($dir | path join dispatch-fix-ci-abcdef1.json)
  gh-run 7 $sha "success" --jobs [{ name: "checks", status: "completed", conclusion: "success" }] | to json | save ($dir | path join view-7.json)
  let main = $looprail_dev | path join main.nu
  let run = with-gh $dir { cd $branch.top; ^nu --no-config-file $main ci run fix/ci/abcdef1 --interval 0sec | complete }
  assert equal $run.exit_code 0 $run.stderr
  assert ("workflow run main-checks.yml --ref fix/ci/abcdef1" in (open --raw ($dir | path join calls) | lines)) "the workflow was not dispatched"
  assert equal ($run.stdout | lines) [({ run: "https://ci/7", problems: "" } | to json --raw)] "ci run's stdout holds more than its JSON"
  assert str contains $run.stderr "https://github.com/o/r/actions/runs/dispatched"
  rm --recursive --force $branch.top $branch.origin $dir
}

def "test ci run reports a red run as problems and fails when it cannot tell, and only a green one passes ci verdict" [] {
  let branch = ci-branch
  let top = $branch.top
  let origin = $branch.origin
  let sha = $branch.sha
  let dir = ^mktemp -d -t looprail-gh.XXXXXX | str trim
  fake-gh $dir
  let passed = [{ name: "checks", status: "completed", conclusion: "success" }]
  [(gh-run 7 $sha "success" --status "queued")] | to json | save ($dir | path join dispatch-fix-ci-abcdef1.json)
  gh-run 7 $sha "success" --jobs $passed | to json | save ($dir | path join view-7.json)
  let green = with-gh $dir { cd $top; main ci run fix/ci/abcdef1 --interval 0sec } | from json
  assert equal $green { run: "https://ci/7", problems: "" }
  assert ("workflow run main-checks.yml --ref fix/ci/abcdef1" in (open --raw ($dir | path join calls) | lines))
  main ci verdict $green.problems | ignore
  "" | save --force ($dir | path join calls)
  with-gh $dir { cd $top; main ci run fix/ci/abcdef1 --interval 0sec } | ignore
  assert not (open --raw ($dir | path join calls) | str contains "workflow run") "a green run of the head is taken, not dispatched again"
  gh-run 7 $sha "success" --jobs ($passed | append { name: "build", status: "completed", conclusion: "skipped" }) | to json | save --force ($dir | path join view-7.json)
  assert error { with-gh $dir { cd $top; main ci run fix/ci/abcdef1 --interval 0sec } }
  [(gh-run 8 "0000000dddd" "success")] | to json | save --force ($dir | path join list-fix-ci-abcdef1.json)
  [(gh-run 9 $sha "failure")] | to json | save --force ($dir | path join dispatch-fix-ci-abcdef1.json)
  gh-run 9 $sha "failure" --jobs ($passed | append { name: "tests", status: "completed", conclusion: "failure" }) | to json | save ($dir | path join view-9.json)
  let red = with-gh $dir { cd $top; main ci run fix/ci/abcdef1 --interval 0sec } | from json
  assert equal $red { run: "https://ci/9", problems: "tests concluded failure." }
  assert error { main ci verdict $red.problems }
  assert equal (run-problems (gh-run 9 $sha "timed_out") $sha) ["https://ci/9 concluded timed_out."]
  assert error { run-problems (gh-run 9 $sha "success" --jobs $passed) "other" }
  assert error { run-problems (gh-run 9 $sha "cancelled" --jobs $passed) $sha }
  "more\n" | save --force ($top | path join file.txt)
  ^git -C $top commit -q -am more
  "" | save --force ($dir | path join calls)
  assert error { with-gh $dir { cd $top; main ci run fix/ci/abcdef1 --interval 0sec } }
  assert equal (open --raw ($dir | path join calls)) "" "an unpushed commit fails before CI is asked"
  rm --recursive --force $top $origin $dir
}

def "test project set puts an issue on the project with its Status and project file maps the type" [] {
  let dir = ^mktemp -d -t looprail-gh.XXXXXX | str trim
  fake-gh $dir
  '{"data": {"addProjectV2ItemById": {"item": {"id": "PVTI_1"}}}}' | save --force ($dir | path join item.json)
  assert equal (with-gh $dir { main project set 42 "Follow Up" } | from json) { issue: 42, status: "Follow Up" }
  let calls = gh-calls $dir
  assert str contains $calls 'addProjectV2ItemById(input: { projectId: "PVT_kwDOFQMrd84BsrHG", contentId: "I_42" })'
  assert str contains $calls 'itemId: "PVTI_1", fieldId: "PVTSSF_lADOFQMrd84BsrHGzhq4JF8", value: { singleSelectOptionId: "8f5ac150" }'
  assert error { with-gh $dir { main project set 42 "Planned Next" } }
  "" | save --force ($dir | path join calls)
  assert equal (with-gh $dir { main project file 43 "needs-scoping" } | from json) { issue: 43, status: "Needs Scoping" }
  assert str contains (gh-calls $dir) 'singleSelectOptionId: "078534ff"'
  "" | save --force ($dir | path join calls)
  assert equal (with-gh $dir { main project file 44 "bug" } | from json) { issue: 44, status: "" }
  assert equal (gh-calls $dir) "" "a bug was put on the project"
  rm --recursive --force $dir
}

def "test status-items keeps the open issues of this repository with the Statuses and records each one" [] {
  let node = {|n, status, state, repo|
    { status: (if $status == null { null } else { { name: $status } }), content: { number: $n, title: $"T($n)", state: $state, repository: { nameWithOwner: $repo } } }
  }
  let page = { data: { organization: { projectV2: { items: { nodes: [
    (do $node 9 "Planned Next (Simple)" "OPEN" "o/r")
    (do $node 3 "Planned Next (Simple)" "OPEN" "o/r")
    (do $node 2 "Planned Next (Complex)" "OPEN" "o/r")
    (do $node 4 "Planned Next (Simple)" "CLOSED" "o/r")
    (do $node 5 "Planned Next (Simple)" "OPEN" "o/other")
    (do $node 6 "Needs Scoping" "OPEN" "o/r")
    (do $node 7 null "OPEN" "o/r")
    { status: null, content: {} }
  ] } } } } }
  assert equal (status-items [$page] "o/r" ["Planned Next (Simple)"]) [{ issue: 3, title: "T3", status: "Planned Next (Simple)" } { issue: 9, title: "T9", status: "Planned Next (Simple)" }]
  assert equal (status-items [$page] "o/r" ["Planned Next (Simple)" "Planned Next (Complex)"] | get issue) [2 3 9]
  assert equal (read-statuses []) ["Planned Next (Simple)" "Planned Next (Complex)"]
  assert equal (read-statuses ["Needs Scoping, Ready for Work" "Needs Scoping"]) ["Needs Scoping" "Ready for Work"]
  assert error { read-statuses ["Planned Next"] }
}

def "test project read reads both Planned Next columns and records the Status of each ticket" [] {
  let dir = ^mktemp -d -t looprail-gh.XXXXXX | str trim
  fake-gh $dir
  let node = {|n, status| { status: { name: $status }, content: { number: $n, title: $"T($n)", state: "OPEN", repository: { nameWithOwner: "o/r" } } } }
  { data: { organization: { projectV2: { items: { pageInfo: { hasNextPage: false, endCursor: null }, nodes: [
    (do $node 5 "Planned Next (Complex)") (do $node 4 "Planned Next (Simple)") (do $node 6 "Ready for Work")
  ] } } } } } | to json | save ($dir | path join fields.json)
  for n in [4 5] { { number: $n, title: $"T($n)", body: $"Body ($n).", comments: [] } | to json | save ($dir | path join $"issue-($n).json") }
  let read = with-gh $dir { in-state {} { main project read | from json } }
  let out = $read.out
  assert equal $out.count 2
  assert equal $out.items [{ issue: 4, title: "T4", status: "Planned Next (Simple)" } { issue: 5, title: "T5", status: "Planned Next (Complex)" }]
  assert equal ($read.state.tickets | reject text) $out.items
  let text = $read.state.tickets.1.text
  assert str contains $text "Project Status: Planned Next (Complex)"
  assert str contains $text "Body 5."
  let simple = with-gh $dir { in-state {} { main project read "Planned Next (Simple)" | from json } }
  assert equal ($simple.out.items | get issue) [4]
  assert equal ($simple.state.tickets | get issue) [4]
  rm --recursive --force $dir
}

def "test verdicts must cover every ticket once and give the reasons they need" [] {
  let simple = "Planned Next (Simple)"
  let read = [{ issue: 1, status: $simple } { issue: 2, status: $simple } { issue: 3, status: $simple } { issue: 4, status: $simple }]
  let ok = [{ issue: 1, verdict: "simple", reason: "" } { issue: 2, verdict: "needs-scoping", reason: "No LRP." } { issue: 3, verdict: "complex", reason: "Too big for one coder." } { issue: 4, verdict: "later", reason: "Waits on #9." }]
  assert equal (verdict-problems $ok $read) []
  assert equal (verdict-problems $ok [...$read { issue: 5, status: $simple }]) ["#5 has no verdict."]
  for v in ["complex" "needs-scoping" "later"] {
    assert equal (verdict-problems [{ issue: 1, verdict: $v, reason: " " }] [{ issue: 1, status: $simple }]) [$"#1 is ($v) and needs a reason."]
  }
  let moved = verdict-problems [{ issue: 1, verdict: "simple" }] [{ issue: 1, status: "Planned Next (Complex)" }]
  assert equal $moved ["#1 is simple and moves from Planned Next (Complex) to Planned Next (Simple), so it needs a reason."]
  assert equal (verdict-problems [{ issue: 1, verdict: "simple", reason: "One coder's change." }] [{ issue: 1, status: "Planned Next (Complex)" }]) []
  assert equal (verdict-problems [{ issue: 1, verdict: "simple" } { issue: 1, verdict: "simple" }] [{ issue: 1, status: $simple }]) ["#1 has more than one verdict."]
  let bad = verdict-problems [{ issue: 8, verdict: "simple" } { issue: 1, verdict: "ready" } { issue: 2, verdict: "large", reason: "x" }] [{ issue: 1, status: $simple } { issue: 2, status: $simple }]
  assert str contains ($bad | str join "\n") "#8 is not one of the tickets read."
  assert str contains ($bad | str join "\n") "#1 has the verdict \"ready\""
  assert str contains ($bad | str join "\n") "#2 has the verdict \"large\""
  assert equal (verdict-problems { tickets: [] } [{ issue: 1, status: $simple }]) ["The verdicts must be a list."]
}

def "test verdict-plan moves each ticket to the Status of its verdict, with the reason, unless it is there" [] {
  let s = "Planned Next (Simple)"
  let c = "Planned Next (Complex)"
  let tickets = [
    { issue: 1, title: "a", status: $s } { issue: 2, title: "b", status: $s } { issue: 3, title: "c", status: $s } { issue: 4, title: "d", status: $s }
    { issue: 5, title: "e", status: $c } { issue: 6, title: "f", status: $c } { issue: 7, title: "g", status: $c }
  ]
  assert error { verdict-plan { tickets: $tickets } }
  let verdicts = [
    { issue: 1, verdict: "simple", reason: "" }
    { issue: 2, verdict: "complex", reason: " Too big for one coder. " }
    { issue: 3, verdict: "needs-scoping", reason: "Needs an LRP for the new field." }
    { issue: 4, verdict: "later", reason: "LRP-0023 must merge first." }
    { issue: 5, verdict: "complex", reason: "Too big for one coder." }
    { issue: 6, verdict: "simple", reason: "One coder can do it in one pull request." }
    { issue: 7, verdict: "later", reason: "Waits on #4." }
  ]
  let plan = verdict-plan { tickets: $tickets, verdicts: $verdicts }
  assert equal $plan.simple [1 6]
  assert equal $plan.complex [2 5]
  assert equal ($plan.moves | select issue status) [
    { issue: 2, status: $c } { issue: 3, status: "Needs Scoping" } { issue: 4, status: "Ready for Work" } { issue: 6, status: $s } { issue: 7, status: "Ready for Work" }
  ]
  assert equal ($plan.moves | where issue == 2 | get 0.comment) $"The planned-next looprail moved this issue from ($s) to ($c).\n\nToo big for one coder."
  assert str contains ($plan.moves | where issue == 4 | get 0.comment) "LRP-0023 must merge first."
  assert str contains ($plan.moves | where issue == 6 | get 0.comment) $"from ($c) to ($s)"
  assert not ($plan.moves | get comment | str join "\n" | str contains "too complex")
  assert equal (verdict-plan { tickets: [], verdicts: [] }) { simple: [], complex: [], moves: [] }
  assert equal (verdict-plan {}) { simple: [], complex: [], moves: [] }
}

def "test project verdicts plans only the simple tickets and lists the complex ones for single-ticket-wave" [] {
  let tickets = [{ issue: 5, title: "a", status: "Planned Next (Simple)" } { issue: 6, title: "b", status: "Planned Next (Complex)" } { issue: 7, title: "c", status: "Planned Next (Simple)" }]
  let state = { tickets: $tickets, verdicts: [{ issue: 6, verdict: "complex", reason: "Too big for one coder." } { issue: 5, verdict: "needs-scoping", reason: "No criteria." } { issue: 7, verdict: "complex", reason: "Too big for one coder." }] }
  assert equal (in-state $state { main project verdicts --record }).state.verdict_problems []
  let out = (in-state $state { main project verdicts wt }).out | from json
  assert equal $out.simple_count 0
  assert equal $out.complex [{ issue: 6, worktrees_root: "wt" } { issue: 7, worktrees_root: "wt" }]
  assert equal ($out.moves | select issue status) [{ issue: 5, status: "Needs Scoping" } { issue: 7, status: "Planned Next (Complex)" }]
  assert equal ((in-state $state { main project waves wt }).out | from json) { items: [] }
  assert equal (in-state $state { main project waves --record }).state.wave_problems []
  let state = $state | update verdicts [{ issue: 6, verdict: "complex", reason: "Too big." } { issue: 5, verdict: "simple", reason: "" } { issue: 7, verdict: "simple", reason: "" }]
  let out = (in-state $state { main project verdicts }).out | from json
  assert equal [$out.simple_count $out.moves $out.complex] [2 [] [{ issue: 6, worktrees_root: ".worktrees" }]]
  let planned = $state | insert waves [{ tickets: [{ issue: 5, files: ["a.nu"] } { issue: 7, files: ["b.nu"] }] }]
  assert equal ((in-state $planned { main project waves wt }).out | from json) { items: [{ waves: "5,7", worktrees_root: "wt" }] }
  let clashing = $state | insert waves [{ tickets: [{ issue: 5, files: ["a.nu"] } { issue: 6, files: ["b.nu"] } { issue: 7, files: ["c.nu"] }] }]
  let recorded = in-state $clashing { main project waves --record }
  assert equal $recorded.state.wave_problems ["Wave 1 holds #6, which is not a simple ticket."]
  assert error { in-state $recorded.state { main project waves wt } }
}

def "test project verdicts records what is wrong with the verdicts and then fails on them" [] {
  let state = { tickets: [{ issue: 1, title: "a", status: "Planned Next (Simple)" } { issue: 2, title: "b", status: "Planned Next (Simple)" }], verdicts: [{ issue: 1, verdict: "later", reason: "" }] }
  let recorded = in-state $state { main project verdicts --record }
  assert equal $recorded.updates [{ name: verdict_problems, append: false, value: ["#1 is later and needs a reason." "#2 has no verdict."] }]
  let failed = try { in-state $recorded.state { main project verdicts }; "passed" } catch {|e| $e.msg }
  assert str contains $failed "The verdicts are not valid:\n- #1 is later and needs a reason.\n- #2 has no verdict."
  assert equal (in-state { tickets: [] } { main project verdicts --record }).state.verdict_problems []
  assert equal ((in-state { tickets: [] } { main project verdicts }).out | from json) { simple_count: 0, moves: [], complex: [] }
}

def "test waves keep a ticket in one wave, with files, and no shared file in a wave" [] {
  let ok = [{ tickets: [{ issue: 1, files: ["a.go" "docs/"] } { issue: 2, files: ["b.go"] }] } { tickets: [{ issue: 3, files: ["docs/x.md"] }] }]
  assert equal (wave-problems $ok [1 2 3]) []
  assert equal (wave-problems $ok [1 2 3 4]) ["#4 is in no wave."]
  let clash = [{ tickets: [{ issue: 1, files: ["docs/"] } { issue: 2, files: ["docs/x.md"] }] }]
  assert equal (wave-problems $clash [1 2]) ["Wave 1: #1 and #2 both touch docs/."]
  let bad = wave-problems [{ tickets: [{ issue: 1, files: [] } { issue: 9, files: ["z"] }] } { tickets: [{ issue: 1, files: ["y"] }] }] [1]
  assert str contains ($bad | str join "\n") "#1 names no files."
  assert str contains ($bad | str join "\n") "holds #9, which is not a simple ticket"
  assert str contains ($bad | str join "\n") "#1 is in more than one wave."
  assert equal (wave-problems [] [1]) ["The waves must be a non-empty list."]
}

def "test waves report files that are not a list of paths as a problem" [] {
  let text = wave-problems [{ tickets: [{ issue: 1, files: "a.go" }] }] [1]
  assert equal $text ["#1 must name its files as a list of paths."]
  let mixed = wave-problems [{ tickets: [{ issue: 1, files: ["a.go" 3] } { issue: 2, files: ["a.go"] }] }] [1 2]
  assert equal $mixed ["#1 must name its files as a list of paths."]
}

def "test parse-tasks lists the files of a task and of its siblings after its text, and a task without files reads as given" [] {
  let plain = parse-tasks '[{"task": "# Add a\n\nBody.", "category": "easy"}, {"task": "Add b", "category": "hard", "id": "x"}]' feat .worktrees
  assert equal ($plain | get task) ["# Add a\n\nBody." "Add b"]
  assert equal ($plain | get files) [[] []]
  let owned = parse-tasks '[{"task": "Add a", "category": "easy", "id": "1.1", "files": ["a/", "docs/a.md"]}, {"task": "Add b", "category": "easy", "id": "1.2", "files": ["b.go"]}, {"task": "Add c", "category": "easy", "id": "1.3"}]' feat .worktrees
  assert str contains $owned.0.task "Add a\n\n## The files this task owns\n\n- `a/`\n- `docs/a.md`"
  assert str contains $owned.0.task "## The files the other tasks own"
  assert str contains $owned.0.task "Do not change them; if you must, change as little as you can and say why in your summary."
  assert str contains $owned.0.task "- `b.go` (task 1.2)"
  assert not ($owned.0.task | str contains "- `a/` (task")
  assert str contains $owned.1.task "- `a/` (task 1.1)"
  assert equal $owned.2.task "Add c"
  assert equal $owned.1.files ["b.go"]
  let one = parse-tasks '[{"task": "Add a", "category": "easy", "files": ["a.go"]}]' feat .worktrees
  assert not ($one.0.task | str contains "other tasks")
  assert error { parse-tasks '[{"task": "Add a", "category": "easy", "files": "a.go"}]' feat .worktrees }
  assert error { parse-tasks '[{"task": "Add a", "category": "easy", "files": ["a.go", 3]}]' feat .worktrees }
  assert error { parse-tasks '[{"task": "Add a", "category": "easy", "files": [""]}]' feat .worktrees }
}

def "test a plan or waves that name a generated file are sent back to name the source" [] {
  let task = {|id, files| { id: $id, title: "T", body: "B", type: "feature", category: "easy", files: $files } }
  let plan = {|tasks| { title: "P", summary: "S", waves: [{ number: 1, title: "W", goal: "G", tasks: $tasks }] } }
  for f in ["looprail/PROTOCOL.md" "./looprail/MCP.md" "looprail/looprail.schema.json" "PROTOCOL.md" "docs/spec/state.md" "docs/spec/"] {
    let found = plan-problems (do $plan [(do $task "1.1" [a.go $f])])
    assert equal ($found | length) 1 $"($f) is not rejected"
    assert str contains $found.0 $"task 1 of wave 1 names ($f), which looprail-dev gen writes: name the source"
  }
  assert equal (plan-problems (do $plan [(do $task "1.1" [docs/ looprail/internal/spec/ docs/specs.md])])) []
  let waves = [{ tickets: [{ issue: 1, files: ["looprail/PROTOCOL.md"] }] }]
  assert str contains (wave-problems $waves [1] | str join "\n") "#1 names looprail/PROTOCOL.md, which looprail-dev gen writes"
}

def "test scope print warns of a task far bigger than the others of its wave" [] {
  let task = {|id, n| { id: $id, title: "T", body: "B", type: "feature", category: "easy", files: (1..$n | each {|i| $"($id)/f($i).go" }) } }
  let plan = { title: "P", summary: "S", waves: [
    { number: 1, title: "W", goal: "G", tasks: [(do $task "1.1" 1) (do $task "1.2" 2) (do $task "1.3" 7)] }
    { number: 2, title: "W", goal: "G", tasks: [(do $task "2.1" 9)] }
    { number: 3, title: "W", goal: "G", tasks: [(do $task "3.1" 2) (do $task "3.2" 6)] }
  ] }
  let warnings = size-warnings $plan
  assert equal ($warnings | length) 1
  assert str contains $warnings.0 "Task 1.3 names 7 files, more than three times the median of wave 1, 2"
  let printed = (in-state { plan: $plan.waves } { main scope print --title $plan.title --summary $plan.summary }).out | from json
  assert str contains $printed.plan "## Warnings\n\n- Task 1.3 names 7 files"
}

def "test state-append writes each new entry once and nothing outside a run" [] {
  let dir = ^mktemp -d -t looprail-state.XXXXXX | str trim
  let updates = $dir | path join updates
  let state = $dir | path join state.json
  "" | save $updates
  { strays: [{ files: ["a"], task: "1: A" }] } | to json | save $state
  with-env { LOOPRAIL_STATE_UPDATES: "" } { state-append strays [{ task: "2: B", files: ["b"] }] }
  assert equal (open --raw $updates) ""
  with-env { LOOPRAIL_STATE_UPDATES: $updates, LOOPRAIL_STATE: $state } {
    state-append strays [{ task: "1: A", files: ["a"] } { task: "2: B", files: ["b"] }]
  }
  assert equal (open --raw $updates) "strays+={\"task\":\"2: B\",\"files\":[\"b\"]}\n"
  rm --recursive --force $dir
}

def "test parallel strays records the files a task changed outside its own and merge records a conflict" [] {
  let top = repo | path expand
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  assert equal (stray-files ["a/x.go" "a/y/z.go" "b.go" "docs/c.md"] ["a/" "docs/c.md"]) ["b.go"]
  assert equal (stray-files ["looprail/PROTOCOL.md" "looprail/MCP.md" "looprail/looprail.schema.json" "docs/spec/index.md" "c.go"] ["a/"]) ["c.go"]
  let tasks = '[{"task": "Edit file", "category": "easy", "files": ["file.txt"]}, {"task": "Add b", "category": "easy", "files": ["b/"]}, {"task": "Free", "category": "easy"}]'
  let planned = (in-state { task_worktrees: [] } { do { cd $top; main parallel plan $tasks feat .worktrees } }).state
  for id in [1 2 3] { do { cd $top; main worktree add $"feat--($id)" .worktrees --base feat } | ignore }
  let wt = {|id| $top | path join .worktrees $"feat--($id)" }
  "one\n" | save --force (do $wt 1 | path join file.txt)
  ^git -C (do $wt 1) commit -q -am "Edit file"
  "stray\n" | save (do $wt 1 | path join stray.txt)
  mkdir (do $wt 1 | path join looprail)
  "regenerated\n" | save (do $wt 1 | path join looprail PROTOCOL.md)
  mkdir (do $wt 2 | path join b)
  "b\n" | save (do $wt 2 | path join b x.txt)
  "two\n" | save --force (do $wt 2 | path join file.txt)
  "free\n" | save (do $wt 3 | path join free.txt)
  let feat = $top | path join .worktrees feat
  let strays = in-state $planned { do { cd $feat; main parallel strays } }
  assert str contains $strays.out "1: Edit file with 1 files; 2: Add b with 1 files"
  assert equal $strays.updates.value [{ task: "1: Edit file", files: ["stray.txt"] } { task: "2: Add b", files: ["file.txt"] }]
  assert error { do { cd $feat; main parallel strays } }
  let merged = in-state $planned { do { cd $feat; main parallel merge } | from json }
  assert equal $merged.out { conflicted: true, task: "2: Add b", files: ["file.txt"] }
  assert equal $merged.updates [{ name: conflicts, append: true, value: { task: "2: Add b", files: ["file.txt"] } }]
  assert equal (gate-in-state $feat $planned parallel.nu "main parallel merged").exit_code 1
  ^git -C $feat merge --abort
  rm --recursive --force $top $origin
}

def "test parallel overlaps hands the strays and conflicts of the state to wave overlaps as one word" [] {
  let dir = ^mktemp -d -t looprail-state.XXXXXX | str trim
  let state = $dir | path join state.json
  { strays: [{ task: "1.1: A", files: ["x"] }], conflicts: [] } | to json --raw | save $state
  let printed = with-env { LOOPRAIL_STATE: $state } { main parallel overlaps } | from json
  assert equal ($printed.overlaps | from json) { strays: [{ task: "1.1: A", files: ["x"] }], conflicts: [] }
  let updates = $dir | path join updates
  "" | save $updates
  with-env { LOOPRAIL_STATE_UPDATES: $updates, LOOPRAIL_STATE: "" } { main wave overlaps 3 $printed.overlaps }
  assert equal (open --raw $updates | lines) ["strays+={\"wave\":3,\"task\":\"1.1: A\",\"files\":[\"x\"]}"]
  let empty = with-env { LOOPRAIL_STATE: "" } { main parallel overlaps } | from json
  assert equal ($empty.overlaps | from json) { strays: [], conflicts: [] }
  rm --recursive --force $dir
}

def "test wave overlaps tags the strays and conflicts of a wave with its number" [] {
  let dir = ^mktemp -d -t looprail-state.XXXXXX | str trim
  let updates = $dir | path join updates
  "" | save $updates
  let entry = { tasks: "[]", branch: "feat", strays: [{ task: "1.1: A", files: ["x"] }], conflicts: [{ task: "1.2: B", files: ["y"] }] } | to json --raw
  let printed = with-env { LOOPRAIL_STATE_UPDATES: $updates, LOOPRAIL_STATE: "" } { main wave overlaps 2 $entry }
  assert str contains $printed "Wave 2: 1 tasks changed files outside their files, 1 merges conflicted."
  assert equal (open --raw $updates | lines) [
    "strays+={\"wave\":2,\"task\":\"1.1: A\",\"files\":[\"x\"]}"
    "conflicts+={\"wave\":2,\"task\":\"1.2: B\",\"files\":[\"y\"]}"
  ]
  assert error { main wave overlaps 2 "not json" }
  rm --recursive --force $dir
}

# A repo of code in several languages, scripts with no extension, and prose
# and data the atlas skips.
def atlas-repo [] {
  let top = repo
  let files = {
    "main.go": "package main\n"
    "cmd/tool/tool.go": "package main\n"
    "nix/dev/run.nu": "def main [] {}\n"
    "hooks/pre-push": "#!/usr/bin/env bash\necho hi\n"
    "bin/build": "#!/bin/sh\n"
    "bin/tool": "#!/usr/bin/env -S nu --stdin\n"
    "bin/gen": "#!/usr/bin/python3.12\n"
    "web/app.js": "1\n"
    "web/page.html": "<p>\n"
    "web/style.css": "p {}\n"
    "web/types.ts": "let a = 1\n"
    "scripts/x.sh": "echo\n"
    "README.md": "# x\n"
    "conf.toml": "a = 1\n"
    "data.json": "{}\n"
    "conf.yaml": "a: 1\n"
    "flake.lock": "{}\n"
    "LICENSE": "MIT\n"
  }
  $files | transpose path text | each {|f|
    let file = $top | path join $f.path
    mkdir ($file | path dirname)
    $f.text | save $file
  }
  ^git -C $top add --all
  ^git -C $top commit -q -m files
  $top
}

def "test atlas scan classifies tracked files by extension and shebang and skips prose and data" [] {
  let top = atlas-repo
  let found = scan-languages $top
  let by = {|name| $found | where name == $name | get 0 }
  assert equal ($found | get name | sort) [css go html javascript nushell python shell typescript]
  assert equal ($found | get 0.name) shell "the language with the most files comes first"
  assert equal (do $by shell) { name: shell, files: 3, pathspecs: "'*.sh' 'bin/build' 'hooks/pre-push'", dirs: "bin (1), hooks (1), scripts (1)" }
  assert equal (do $by go) { name: go, files: 2, pathspecs: "'*.go'", dirs: ". (1), cmd/tool (1)" }
  assert equal (do $by nushell | get files pathspecs) [2 "'*.nu' 'bin/tool'"]
  assert equal (do $by python | get pathspecs) "'bin/gen'"
  assert equal (shebang-language "#compdef looprail-dev") shell
  assert equal (shebang-language "#!/usr/bin/env node") javascript
  assert equal (shebang-language "# not a shebang") null
  let listed = ^git -C $top ls-files -- ...((do $by shell).pathspecs | split row " " | str trim --char "'") | lines
  assert equal ($listed | sort) [bin/build hooks/pre-push scripts/x.sh] "the pathspecs list exactly the language's files"
  rm --recursive --force $top
}

def "test atlas scan keeps only the languages asked for and fails when none is left" [] {
  let top = atlas-repo
  assert equal (scan-languages $top " Go, bash ,rust" | get name) [shell go]
  let outputs = $top | path join outputs
  let line = do { cd $top; main atlas scan "go,css" --outputs $outputs }
  assert str contains $line "found_languages="
  assert equal ($line | str replace "found_languages=" "" | from json | get name) [go css]
  assert equal (open --raw $outputs) "count=2\n"
  assert str contains (error-of { scan-languages $top "rust,cobol" }) "No language is left"
  let empty = repo
  assert str contains (error-of { scan-languages $empty }) "tracks no file in a language"
  rm --recursive --force $top $empty
}

def "test atlas report merges aliases, drops dangling links and embeds the data in one page" [] {
  let dir = ^mktemp -d -t looprail-atlas.XXXXXX | str trim
  let node = {|id, parent = ""| { id: $id, language: (if ($id | str starts-with cross) { "cross" } else { "go" }), aspect: ($id | split row "/" | get 1), kind: k, name: $id, path: "", parent: $parent, summary: "s </script><b>", details: "" } }
  let state = {
    found_languages: [{ name: go, files: 2, pathspecs: "'*.go'", dirs: ". (2)" }]
    nodes: [
      (do $node go/structure/pkg) (do $node go/structure/engine go/structure/pkg) (do $node go/component/engine go/structure/pkg)
      (do $node go/structure/run go/component/engine) (do $node go/test/engine) (do $node cross/interop/wrap)
    ]
    links: [
      { from: go/test/engine, to: go/component/engine, relation: tests, note: "" }
      { from: go/test/engine, to: go/structure/engine, relation: tests, note: "" }
      { from: go/component/engine, to: go/structure/engine, relation: calls, note: "" }
      { from: go/structure/run, to: go/structure/run, relation: calls, note: "recursion" }
      { from: go/structure/pkg, to: go/structure/missing-path, relation: contains, note: "" }
      { from: go/structure/pkg, to: go/structure/nowhere, relation: imports, note: "" }
      { from: cross/interop/wrap, to: go/structure/pkg, relation: interop, note: "" }
    ]
    aliases: [
      { from: go/component/engine, to: go/structure/engine }
      { from: go/structure/missing-path, to: go/structure/run }
    ]
    summaries: [{ language: go, aspect: overview, summary: "the go code" }]
  }
  let file = $dir | path join state.json
  $state | to json | save $file
  let out = $dir | path join reports deep atlas.html
  let printed = main atlas report $file --out $out | lines
  assert equal $printed [$"file=($out)" "nodes=5" "links=4"]
  let page = open --raw $out
  assert str contains $page "<script type=\"application/json\" id=\"atlas-data\">"
  assert not ($page | str contains "__ATLAS_DATA__")
  assert not ($page =~ '(?i)<script[^>]+src=|<link[^>]+href=|https?://(?!www\.w3\.org/2000/svg)') "the page loads nothing from the network"
  let json = $page | parse --regex '(?s)id="atlas-data">(?P<data>.*?)</script>' | get 0.data
  assert not ($json | str contains "<") "no < in the data can close its script element"
  let data = $json | from json
  assert equal ($data.nodes | get id) [go/structure/pkg go/structure/engine go/structure/run go/test/engine cross/interop/wrap]
  assert equal ($data.nodes | where id == go/structure/run | get 0.parent) go/structure/engine "a parent that was merged names the node it went into"
  assert equal ($data.nodes | where id == go/structure/engine | get 0.merged.id) [go/component/engine]
  assert equal ($data.nodes | get 0.summary) "s </script><b>"
  assert equal ($data.links | select from to relation) [
    { from: go/test/engine, to: go/structure/engine, relation: tests }
    { from: go/structure/run, to: go/structure/run, relation: calls }
    { from: go/structure/pkg, to: go/structure/run, relation: contains }
    { from: cross/interop/wrap, to: go/structure/pkg, relation: interop }
  ]
  assert equal [$data.merged $data.dropped] [1 1]
  assert equal ($data.summaries | get 0.summary) "the go code"
  rm --recursive --force $dir
}

def main [] {
  # The tooling check runs these tests in a step of the checks looprail,
  # whose state they must neither read nor change.
  hide-env --ignore-errors LOOPRAIL_STATE LOOPRAIL_STATE_UPDATES
  let tests = [
    { name: "check list names every registered check", run: { test check list names every registered check } }
    { name: "a failure writes its file and a pass removes it", run: { test a failure writes its file and a pass removes it } }
    { name: "the checks looprail appends each failed check to its state and hands the failures on", run: { test the checks looprail appends each failed check to its state and hands the failures on } }
    { name: "check-failures fails on an entry of another shape, naming it", run: { test check-failures fails on an entry of another shape, naming it } }
    { name: "a check that fails once and passes its rerun is flaky, not failed", run: { test a check that fails once and passes its rerun is flaky, not failed } }
    { name: "a check that fails twice writes its failure from the rerun", run: { test a check that fails twice writes its failure from the rerun } }
    { name: "a staged export holds only the index", run: { test a staged export holds only the index } }
    { name: "a long Markdown file fails the docs check unless it is let off", run: { test a long Markdown file fails the docs check unless it is let off } }
    { name: "every check has one hook tier and completes", run: { test every check has one hook tier and completes } }
    { name: "a check with no tier or an unknown one stops the hooks", run: { test a check with no tier or an unknown one stops the hooks } }
    { name: "each hook runs its tier and pre-push the tests, reporting every failure", run: { test each hook runs its tier and pre-push the tests, reporting every failure } }
    { name: "every commit, merge and push looprail-dev makes skips the hooks", run: { test every commit, merge and push looprail-dev makes skips the hooks } }
    { name: "the tracked hooks call looprail-dev hook in a worktree and stop on failure", run: { test the tracked hooks call looprail-dev hook in a worktree and stop on failure } }
    { name: "every fixer names a check that exists, and every fixer and group completes", run: { test every fixer names a check that exists, and every fixer and group completes } }
    { name: "auto-fix lists the groups and runs the fixers of a group in order past one that fails", run: { test auto-fix lists the groups and runs the fixers of a group in order past one that fails } }
    { name: "the packages file is read from the given checkout and names the file and key it lacks", run: { test the packages file is read from the given checkout and names the file and key it lacks } }
    { name: "every package in the packages file is in the checkout", run: { test every package in the packages file is in the checkout } }
    { name: "a snapshot holds untracked files and leaves the index alone", run: { test a snapshot holds untracked files and leaves the index alone } }
    { name: "nix-files finds the files of a worktree and skips the folders inside it", run: { test nix-files finds the files of a worktree and skips the folders inside it } }
    { name: "task init puts the feedback and the notes handed on in the state", run: { test task init puts the feedback and the notes handed on in the state } }
    { name: "task round hands implement the feedback in the state and empties it", run: { test task round hands implement the feedback in the state and empties it } }
    { name: "review must-fix and review feedback set the state from the findings", run: { test review must-fix and review feedback set the state from the findings } }
    { name: "task init empties a scratch folder in the cache that looprail-dev then uses", run: { test task init empties a scratch folder in the cache that looprail-dev then uses } }
    { name: "task failures lists failed checks and tests and fails the gate", run: { test task failures lists failed checks and tests and fails the gate } }
    { name: "test all records a failure of the tests in the state and passes", run: { test test all records a failure of the tests in the state and passes } }
    { name: "affected selects the package a change is in and its importers, and no other", run: { test affected selects the package a change is in and its importers, and no other } }
    { name: "affected selects what a read_by_tests file or folder names, and less without the entry", run: { test affected selects what a read_by_tests file or folder names, and less without the entry } }
    { name: "affected selects everything for the module and flake files and with no merge base", run: { test affected selects everything for the module and flake files and with no merge base } }
    { name: "affected selects nothing for a change that reaches no package", run: { test affected selects nothing for a change that reaches no package } }
    { name: "test affected and race run go test on what the changes of the branch reach", run: { test test affected and race run go test on what the changes of the branch reach } }
    { name: "the lrp check needs a new LRP and a bump for a format change", run: { test the lrp check needs a new LRP and a bump for a format change } }
    { name: "the lrp check takes a draft LRP that the change implements", run: { test the lrp check takes a draft LRP that the change implements } }
    { name: "the lrp check fails a version bump with no LRP and points to the rule", run: { test the lrp check fails a version bump with no LRP and points to the rule } }
    { name: "a check report over 128 KB reaches the gate and the fixer through the state", run: { test a check report over 128 KB reaches the gate and the fixer through the state } }
    { name: "task blocked fails the gate with the coder note and task init clears it", run: { test task blocked fails the gate with the coder note and task init clears it } }
    { name: "worktree add makes an untracked branch from origin/main and reuses only its own", run: { test worktree add makes an untracked branch from origin/main and reuses only its own } }
    { name: "wave start hands the task on in its item and leaves no task file", run: { test wave start hands the task on in its item and leaves no task file } }
    { name: "wave next picks the first wave not yet done and wave more goes on until every wave is", run: { test wave next picks the first wave not yet done and wave more goes on until every wave is } }
    { name: "parallel cleanup removes a merged task worktree reached through a link", run: { test parallel cleanup removes a merged task worktree reached through a link } }
    { name: "sanitize-branch makes one folder name", run: { test sanitize-branch makes one folder name } }
    { name: "merge main opens a conflicted merge and merge commit closes it", run: { test merge main opens a conflicted merge and merge commit closes it } }
    { name: "merge early merges main before the review only when asked and main moved", run: { test merge early merges main before the review only when asked and main moved } }
    { name: "a plan keeps tasks whose files overlap out of one wave", run: { test a plan keeps tasks whose files overlap out of one wave } }
    { name: "ticket-of names the branch and worktree and keeps the comments", run: { test ticket-of names the branch and worktree and keeps the comments } }
    { name: "the follow-up groups every finding the reviews left by category", run: { test the follow-up groups every finding the reviews left by category } }
    { name: "waves plan the first open wave and go on only once it is closed", run: { test waves plan the first open wave and go on only once it is closed } }
    { name: "scope read sets the task in the state and scope print records what is wrong with a plan, then fails on it", run: { test scope read sets the task in the state and scope print records what is wrong with a plan, then fails on it } }
    { name: "scope print gives each wave of the plan as JSON, which wave start takes", run: { test scope print gives each wave of the plan as JSON, which wave start takes } }
    { name: "branch update-main fast-forwards main, branch commit commits only changes and worktree remove needs the merge into origin/main and leaves main alone", run: { test branch update-main fast-forwards main, branch commit commits only changes and worktree remove needs the merge into origin/main and leaves main alone } }
    { name: "a release compares main with since, the last release or the first commit", run: { test a release compares main with since, the last release or the first commit } }
    { name: "release docs pushes main and publishing needs every binary of the HEAD version", run: { test release docs pushes main and publishing needs every binary of the HEAD version } }
    { name: "every command is nested under its use and no flat name is left", run: { test every command is nested under its use and no flat name is left } }
    { name: "every demo has its file and is completed", run: { test every demo has its file and is completed } }
    { name: "tree-state sees edited, untracked and removed files", run: { test tree-state sees edited, untracked and removed files } }
    { name: "issue create labels the type and area, makes a missing area label and lists the related issues", run: { test issue create labels the type and area, makes a missing area label and lists the related issues } }
    { name: "issue fields sets Priority and Effort and fails when the read-back differs", run: { test issue fields sets Priority and Effort and fails when the read-back differs } }
    { name: "the follow-up is listed for file-issue in the area of its issue, and none without findings", run: { test the follow-up is listed for file-issue in the area of its issue, and none without findings } }
    { name: "scope issues lists the issues of a plan and scope link links what file-issue filed", run: { test scope issues lists the issues of a plan and scope link links what file-issue filed } }
    { name: "ci check names a fix only for a red run and diagnose prefers the failure of the branch", run: { test ci check names a fix only for a red run and diagnose prefers the failure of the branch } }
    { name: "ci run prints only its JSON on stdout and what gh prints on stderr", run: { test ci run prints only its JSON on stdout and what gh prints on stderr } }
    { name: "ci run reports a red run as problems and fails when it cannot tell, and only a green one passes ci verdict", run: { test ci run reports a red run as problems and fails when it cannot tell, and only a green one passes ci verdict } }
    { name: "project set puts an issue on the project with its Status and project file maps the type", run: { test project set puts an issue on the project with its Status and project file maps the type } }
    { name: "status-items keeps the open issues of this repository with the Statuses and records each one", run: { test status-items keeps the open issues of this repository with the Statuses and records each one } }
    { name: "project read reads both Planned Next columns and records the Status of each ticket", run: { test project read reads both Planned Next columns and records the Status of each ticket } }
    { name: "verdicts must cover every ticket once and give the reasons they need", run: { test verdicts must cover every ticket once and give the reasons they need } }
    { name: "verdict-plan moves each ticket to the Status of its verdict, with the reason, unless it is there", run: { test verdict-plan moves each ticket to the Status of its verdict, with the reason, unless it is there } }
    { name: "project verdicts plans only the simple tickets and lists the complex ones for single-ticket-wave", run: { test project verdicts plans only the simple tickets and lists the complex ones for single-ticket-wave } }
    { name: "project verdicts records what is wrong with the verdicts and then fails on them", run: { test project verdicts records what is wrong with the verdicts and then fails on them } }
    { name: "waves keep a ticket in one wave, with files, and no shared file in a wave", run: { test waves keep a ticket in one wave, with files, and no shared file in a wave } }
    { name: "waves report files that are not a list of paths as a problem", run: { test waves report files that are not a list of paths as a problem } }
    { name: "parse-tasks lists the files of a task and of its siblings after its text, and a task without files reads as given", run: { test parse-tasks lists the files of a task and of its siblings after its text, and a task without files reads as given } }
    { name: "a plan or waves that name a generated file are sent back to name the source", run: { test a plan or waves that name a generated file are sent back to name the source } }
    { name: "scope print warns of a task far bigger than the others of its wave", run: { test scope print warns of a task far bigger than the others of its wave } }
    { name: "state-append writes each new entry once and nothing outside a run", run: { test state-append writes each new entry once and nothing outside a run } }
    { name: "parallel strays records the files a task changed outside its own and merge records a conflict", run: { test parallel strays records the files a task changed outside its own and merge records a conflict } }
    { name: "parallel overlaps hands the strays and conflicts of the state to wave overlaps as one word", run: { test parallel overlaps hands the strays and conflicts of the state to wave overlaps as one word } }
    { name: "wave overlaps tags the strays and conflicts of a wave with its number", run: { test wave overlaps tags the strays and conflicts of a wave with its number } }
    { name: "atlas scan classifies tracked files by extension and shebang and skips prose and data", run: { test atlas scan classifies tracked files by extension and shebang and skips prose and data } }
    { name: "atlas scan keeps only the languages asked for and fails when none is left", run: { test atlas scan keeps only the languages asked for and fails when none is left } }
    { name: "atlas report merges aliases, drops dangling links and embeds the data in one page", run: { test atlas report merges aliases, drops dangling links and embeds the data in one page } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
