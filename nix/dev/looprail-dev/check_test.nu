# Regression tests for the check runner, run by `looprail-dev check tooling`.
use std/assert
use check.nu *
use hook.nu *
use test.nu *
use shared.nu [go-generate go-packages packages_file failure-dir nix-files merging scratch-dir use-scratch-dir commit-message record-ticket branch-ticket]
use scratch.nu *
use gen.nu [tree-state]
use python-tools.nu [python-tool]
use branch.nu *
use diff.nu *
use autofix.nu *
use merge.nu *
use ticket.nu [ticket-of prs-for]
use pr.nu [body-for-base issue-to-close]
use worktree.nu *
use scope.nu [plan-issues link-lists]
use wave.nu [head-tickets ticket-state landed-tickets waves-to-close]

const looprail_dev = path self | path dirname
const affected_module = "example.com/lr"

# looprail-dev's completions as looprail-dev.nix generates them: a record of
# each shell's file, keyed by bash, zsh, fish and nu.
def completions [] {
  let main = $looprail_dev | path join main.nu
  [bash zsh fish nu]
  | par-each {|shell| { shell: $shell, text: (^$nu.current-exe --no-config-file -c $"source '($main)'; looprail-dev-completions ($shell)") } }
  | reduce --fold {} {|c, all| $all | insert $c.shell $c.text }
}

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

def "test named check JSON on stdout and exit status" [] {
  let top = repo
  let cli = $looprail_dev | path join main.nu
  let passed = do { cd $top; ^nu --no-config-file $cli check docs --json --staged | complete }
  assert equal $passed.exit_code 0
  assert equal ($passed.stdout | from json) { name: docs, status: passed, report: "" }
  assert str contains $passed.stderr "==> docs"

  1..301 | each { "line" } | str join "\n" | save ($top | path join long.md)
  let failed = do { cd $top; ^nu --no-config-file $cli check docs --json | complete }
  assert equal $failed.exit_code 1
  let result = $failed.stdout | from json
  assert equal $result { name: docs, status: failed, report: (open --raw (failure-dir $top | path join docs.failure)) }
  assert str contains $result.report "long.md"
  rm --recursive --force $top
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
  let results = check-runs $top [vet tidy] --registry $fake
  assert equal (results-json all $results | from json) { checks: [
    { name: vet, status: failed, report: "diagnostic output\nvet: boom\n" }
    { name: tidy, status: passed, report: "" }
  ] }
  rm --recursive --force $top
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
  let results = check-runs $top [vet] --registry $fake
  assert equal (results-json vet $results | from json) { name: vet, status: flaky, report: "first output\nvet: boom\n" }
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

def words [n: int] { 1..$n | each { "word" } | str join " " }

def chars [n: int, c: string = "x"] { 1..$n | each { $c } | str join "" }

def "test each docs rule fails the docs check in any file, and a page at every limit passes" [] {
  let top = repo
  let at_limits = [
    "# Page"
    $"(words 50)."
    $"| (chars 300) | b |"
    (chars 600)
    ...(5..300 | each {|n| $"line ($n)" })
  ] | str join "\n"
  mkdir ($top | path join site mds)
  $at_limits | save ($top | path join site mds page.md)
  assert equal (doc-rule-problems $top false) [] "a page at every limit breaks no rule"
  assert equal (run-checks $top [docs]) []
  let breaks = [
    { file: "README.md", text: (1..301 | each {|n| $"line ($n)" } | str join "\n"), line: 301, rule: lines, size: 301 }
    { file: "looprail/lrp/proposals/steps.md", text: $"| a | (chars 301) |\n", line: 1, rule: cell, size: 301 }
    { file: "docs/contributing/run.md", text: $"# Run\n\n(words 51).\n", line: 3, rule: sentence, size: 51 }
    { file: ".agents/skills/x/SKILL.md", text: $"(chars 601)\n", line: 1, rule: line, size: 601 }
  ]
  for b in $breaks {
    let path = $top | path join $b.file
    mkdir ($path | path dirname)
    $b.text | save $path
    assert equal (doc-rule-problems $top false) [{ file: $b.file, line: $b.line, rule: $b.rule, size: $b.size }] $"($b.rule) in ($b.file)"
    assert equal (doc-rule-problems $top true) [{ file: $b.file, line: $b.line, rule: $b.rule, size: $b.size }]
    assert equal (run-checks $top [docs]) [docs] $"no path is let off the ($b.rule) rule"
    rm $path
  }
  rm --recursive --force $top
}

def "test the docs check names each file, line, rule and size, outside fences" [] {
  let top = repo
  mkdir ($top | path join site mds) ($top | path join looprail lrp proposals)
  # 301 characters, or 299 if the escaped pipe split the cell.
  let cell = $"(1..99 | each { 'abc' } | str join '')a\\|b"
  let page = [
    "# Page"
    ""
    $"(words 50). (words 51)! (words 10)."
    "| Short | Cell |"
    "| ----- | ---- |"
    $"| ok |  ($cell)  | (words 51) |"
    $"(words 30) (chars 600)"
    "````text"
    $"(words 60)"
    "```"
    "~~~"
    $"| (chars 400 y) |"
    "````"
    $"Last: (words 52)"
  ] | str join "\n"
  $page | save ($top | path join site mds page.md)
  $"(words 51)\n" | save ($top | path join looprail lrp proposals steps.md)
  let expected = [
    { file: "site/mds/page.md", line: 3, rule: sentence, size: 51 }
    { file: "site/mds/page.md", line: 6, rule: cell, size: 301 }
    { file: "site/mds/page.md", line: 6, rule: sentence, size: 51 }
    { file: "site/mds/page.md", line: 7, rule: line, size: 750 }
    { file: "site/mds/page.md", line: 14, rule: sentence, size: 53 }
    { file: "looprail/lrp/proposals/steps.md", line: 1, rule: sentence, size: 51 }
  ]
  assert equal (doc-rule-problems $top false) ($expected | sort-by file) "a trimmed cell keeps its escaped pipe, fences are skipped and no file is let off"
  assert equal (doc-rule-problems $top true) ($expected | sort-by file)
  let cli = $looprail_dev | path join main.nu
  let run = do { cd $top; ^nu --no-config-file $cli check docs --json | complete }
  assert equal $run.exit_code 1
  let report = $run.stdout | from json | get report
  assert str contains $report "site/mds/page.md:6: cell of 301 characters, over 300\n"
  assert str contains $report "site/mds/page.md:7: line of 750 characters, over 600\n"
  assert str contains $report "site/mds/page.md:14: sentence of 53 words, over 50\n"
  assert str contains $report "looprail/lrp/proposals/steps.md:1: sentence of 51 words, over 50\n"
  rm --recursive --force $top
}

def "test the toml-lint check fails on a warning, not only on an error" [] {
  let top = repo
  "[a]\nx = 1\n" | save ($top | path join x.toml)
  assert equal (run-checks $top [toml-lint]) [] "a clean TOML file passes"
  # Tables out of order are only a warning to tombi.
  "[a.b]\nx = 1\n[c]\ny = 1\n[a.d]\nz = 1\n" | save --force ($top | path join x.toml)
  assert equal (run-checks $top [toml-lint]) [toml-lint] "a warning fails the check"
  rm --recursive --force $top
}

# A looprail file named NAME with one shell step, or with BODY as its steps.
def looprail-file [name: string, body: string = "[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"] {
  $"[metadata]\nspec_version = \"1.0.0\"\nname = \"($name)\"\n\n($body)"
}

def "test the looprails check loads every looprail file from the root and names each that does not load" [] {
  let source = ^git rev-parse --show-toplevel | str trim
  let temp = ^mktemp -d -t looprail-check-test.XXXXXX | str trim
  let bin = $temp | path join looprail
  go-generate $source
  ^go build -C ($source | path join looprail) -o $bin (go-packages $source binary)
  let top = repo
  mkdir ($top | path join .agents looprails) ($top | path join docs examples hello)
  looprail-file child | save ($top | path join .agents looprails child.toml)
  let nests = "[[step.child]]\nkind = \"looprail\"\ndescription = \"Runs child.\"\nlooprail = \".agents/looprails/child.toml\"\n"
  looprail-file parent $nests | save ($top | path join .agents looprails parent.toml)
  looprail-file hello | save ($top | path join docs examples hello hello.toml)
  let c = { root: $top, log: ($temp | path join diagnostics), json: true }
  assert equal (looprail-files $top) [.agents/looprails/child.toml .agents/looprails/parent.toml docs/examples/hello/hello.toml]
  assert equal (error-of { validate-looprails $c $bin }) null "a nested looprail resolves from the root"

  let unreachable = "[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nneeds = [\"gone\"]\nrun = [\"true\"]\n"
  looprail-file broken $unreachable | save ($top | path join docs examples hello broken.toml)
  let failure = error-of { validate-looprails $c $bin }
  assert str contains $failure "docs/examples/hello/broken.toml"
  assert not ($failure | str contains "parent.toml") "only the file that does not load is named"
  assert str contains (open --raw $c.log) "no step is named \"gone\""
  rm --recursive --force $top $temp
}

def "test the naming check holds the title of each looprail to its entry, naming the file" [] {
  let source = ^git rev-parse --show-toplevel | str trim
  assert equal (naming-problems $source) [] "every looprail of the checkout declares its entry's title"
  let top = repo
  let dir = $top | path join .agents looprails
  mkdir $dir
  looprail-file "Deterministic Checks" | save ($dir | path join checks.toml)
  looprail-file "Planned Next (Simple)" | save ($dir | path join planned-next-simple.toml)
  let titles = [[file title]; ["checks.toml" "Deterministic Checks"] ["planned-next-simple.toml" "Planned Next (Simple)"]]
  assert equal (naming-problems $top $titles) [] "titles that match their entries pass"
  assert equal (run-checks $top [naming]) [naming] "the check holds the folder to looprail_titles"

  looprail-file deterministic_checks | save --force ($dir | path join checks.toml)
  let differ = naming-problems $top $titles
  assert equal ($differ | length) 1
  assert str contains $differ.0 "checks.toml"
  assert str contains $differ.0 '"deterministic_checks"'
  assert str contains $differ.0 '"Deterministic Checks"'

  looprail-file "Deterministic Checks" | save --force ($dir | path join checks.toml)
  looprail-file Foo | save ($dir | path join foo.toml)
  let missing = naming-problems $top $titles
  assert equal ($missing | length) 1
  assert str contains $missing.0 ".agents/looprails/foo.toml: no entry"

  rm ($dir | path join foo.toml) ($dir | path join planned-next-simple.toml)
  let gone = naming-problems $top $titles
  assert equal ($gone | length) 1
  assert str contains $gone.0 ".agents/looprails/planned-next-simple.toml: looprail_titles gives it"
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
  for c in (completions | transpose shell text) {
    for name in $names {
      assert str contains $c.text $name $"the ($c.shell) completions do not complete ($name)"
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
  let wt = $top | path join .worktrees feature-h
  ^git -C $top worktree add -q -b feature/h $wt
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
  for c in (completions | transpose shell text) {
    for name in ([list] ++ $groups ++ ($registry | columns)) {
      assert str contains $c.text $name $"the ($c.shell) completions do not complete auto-fix ($name)"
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
  assert equal (go-test-runs $top std) [[-run "^TestX" "./a" "./b"] [-skip "^TestY" "./c"]]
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
  assert equal $checks [lrp parity structure generated format std mcp acp shell web structure-vocabulary]
  let packages = $checks | each {|name| go-test-runs $top $name | flatten | where {|a| $a | str starts-with "." } } | flatten
  for dir in ([(go-packages $top generator) (go-packages $top binary) (go-packages $top demo)] ++ $packages) {
    assert ($go | path join $dir | path exists) $"looprail/($dir) is not in the checkout"
  }
  for read in (go-packages $top read_by_tests | transpose file dirs) {
    assert ($top | path join $read.file | path exists) $"($read.file) is not in the checkout"
    for dir in $read.dirs { assert ($top | path join $dir | path exists) $"($dir) is not in the checkout" }
  }
  for src in (go-packages $top nix_build_sources) {
    assert ($top | path join $src | path exists) $"($src) is not in the checkout"
  }
}

def "test relevant takes a source and what is below a source folder, and nothing beside them" [] {
  let sources = [flake.nix nix README.md]
  for file in [flake.nix nix/packages/install.sh README.md] { assert (relevant $sources $file) $"($file) is not relevant" }
  for file in [flake.nix.bak nixos/a.nix README.md.orig docs/README.md] { assert not (relevant $sources $file) $"($file) is relevant" }
}

def "test nix-build builds the release and the site, from every file they read" [] {
  let top = ^git rev-parse --show-toplevel | str trim
  assert equal (go-packages $top nix_build) [looprail looprail-release looprail-site looprail-python looprail-python-dist]
  let sources = go-packages $top nix_build_sources
  let inputs = [
    flake.nix flake.lock looprail/go.mod looprail/go.sum looprail/cmd/looprail/main.go looprail/looprail.schema.json
    nix/packages/looprail.nix nix/packages/looprail-release.nix nix/packages/release-targets.json
    nix/packages/looprail-site.nix nix/packages/version.nix nix/packages/install.sh looprail/sitegen/main.go
    nix/packages/looprail-python.nix nix/packages/looprail-python-dist.nix nix/packages/looprail-python-src.nix
    nix/packages/python-tools.nix python/pyproject.toml python/src/looprail/protocol.py
    site/templates/layout.html docs/examples/tidy/tidy.toml assets/diagrams/runs.svg
  ]
  for file in $inputs {
    assert ($top | path join $file | path exists) $"($file) is not in the checkout"
    assert (relevant $sources $file) $"nix-build skips a change to ($file)"
  }
}

def "test python fixers are in the go group before generated" [] {
  let names = fixers-of (fixers) go
  let at = {|name|
    let hit = $names | enumerate | where {|e| $e.item == $name }
    if ($hit | is-empty) { error make --unspanned { msg: $"($name) is not in the go group" } }
    $hit.index | first
  }
  assert ((do $at python-lint) < (do $at python-format))
  assert ((do $at python-format) < (do $at generated))
  assert equal ((fixers).python-lint.group) go
  assert equal ((fixers).python-lint.check) python-lint
  assert equal ((fixers).python-format.check) python-format
  assert equal ((registry).python-lint.tier) commit
  assert equal ((registry).python-format.tier) commit
  assert equal ((registry).python-types.tier) commit
  assert equal ((registry).python-unit.tier) commit
  assert equal ((registry).python-dist.tier) push
}

# A tiny package the Python checks accept, so a later edit is the only violation.
def python-sample [top: path] {
  mkdir ($top | path join python/src/looprail) ($top | path join python/tests) ($top | path join nix/dev)
  "[project]\nname = \"looprail\"\nrequires-python = \">=3.11\"\ndependencies = []\ndynamic = [\"version\"]\n\n[tool.ruff]\ntarget-version = \"py311\"\nline-length = 100\nsrc = [\"src\"]\n\n[tool.ruff.lint]\nselect = [\"E\", \"F\", \"I\", \"UP\", \"ANN\"]\n\n[tool.ty.environment]\npython-version = \"3.11\"\nroot = [\"./src\"]\n\n[tool.ty.src]\ninclude = [\"src\", \"tests\"]\n\n[tool.ty.terminal]\nerror-on-warning = true\n" | save --force ($top | path join python/pyproject.toml)
  "\"\"\"Package.\"\"\"\n\n__version__ = \"0.dev0\"\n" | save --force ($top | path join python/src/looprail/__init__.py)
  "\"\"\"A clean module.\"\"\"\n\n\ndef ready(value: int) -> int:\n    return value\n" | save --force ($top | path join python/src/looprail/clean.py)
  "\"\"\"Generated stand-in.\"\"\"\n\n\ndef ready(value: int) -> int:\n    return value\n" | save --force ($top | path join python/src/looprail/protocol.py)
  "\"\"\"Tests.\"\"\"\n\nimport unittest\n\nfrom looprail.clean import ready\n\n\nclass ReadyTest(unittest.TestCase):\n    def test_ready(self) -> None:\n        self.assertEqual(ready(1), 1)\n" | save --force ($top | path join python/tests/test_ready.py)
  "\"\"\"A script outside the package.\"\"\"\n\n\ndef ready(value: int) -> int:\n    return value\n" | save --force ($top | path join nix/dev/script.py)
}

def "test python checks fail on a seeded violation of their own rule" [] {
  let top = repo
  python-sample $top
  assert equal (run-checks $top [python-lint python-format python-types python-unit]) []
  let test_file = $top | path join python/tests/test_ready.py
  let protocol = $top | path join python/src/looprail/protocol.py
  let script = $top | path join nix/dev/script.py
  "\ndef broken(value):\n    return value\n" | save --append $test_file
  "\ndef broken(value):\n    return value\n" | save --append $protocol
  # Ruff's defaults leave an unannotated function be: only the package's rules fail it.
  "\ndef broken(value):\n    return value\n" | save --append $script
  let lint = check-runs $top [python-lint]
  assert equal ($lint | first | get status) failed
  assert str contains ($lint | first | get report) "tests/test_ready.py"
  assert str contains ($lint | first | get report) "src/looprail/protocol.py"
  assert str contains ($lint | first | get report) "nix/dev/script.py"
  python-sample $top
  "def ready(value: int)->int:\n    return value\n" | save --force ($top | path join python/src/looprail/clean.py)
  assert equal (run-checks $top [python-format]) [python-format]
  python-sample $top
  "\"\"\"Script.\"\"\"\n\n\ndef ready(value: int)->int:\n    return value\n" | save --force $script
  assert equal (run-checks $top [python-format]) [python-format]
  python-sample $top
  "def broken(value: int) -> str:\n    return value\n" | save --force $test_file
  "def broken(value: int) -> str:\n    return value\n" | save --force $protocol
  let types = check-runs $top [python-types]
  assert equal ($types | first | get status) failed
  assert str contains ($types | first | get report) "tests/test_ready.py"
  assert str contains ($types | first | get report) "protocol.py"
  python-sample $top
  "def broken(value: int) -> str:\n    return value\n" | save --force $script
  let script_types = check-runs $top [python-types]
  assert equal ($script_types | first | get status) failed
  assert str contains ($script_types | first | get report) "nix/dev/script.py"
  python-sample $top
  "\"\"\"Tests.\"\"\"\n\nimport unittest\n\n\nclass ReadyTest(unittest.TestCase):\n    def test_seed(self) -> None:\n        self.fail(\"seed\")\n" | save --force $test_file
  assert equal (run-checks $top [python-unit]) [python-unit]
  rm --recursive --force $top
}

# The package's src = ["src"] makes looprail first-party, so it sorts in its
# own block after a third-party import, in the check and in the fixer alike.
def "test python-lint and its fixer sort looprail as first-party" [] {
  let top = repo
  python-sample $top
  let test_file = $top | path join python/tests/test_ready.py
  let text = "\"\"\"Tests.\"\"\"\n\nimport unittest\n\nimport requests\n\nfrom looprail.clean import ready\n\n\nclass ReadyTest(unittest.TestCase):\n    def test_ready(self) -> None:\n        self.assertEqual(ready(1), 1)\n        self.assertIsNotNone(requests)\n"
  $text | save --force $test_file
  assert equal (run-checks $top [python-lint]) []
  do ((fixers).python-lint.run) $top
  assert equal (open --raw $test_file) $text
  rm --recursive --force $top
}

def "test a staged python check ignores an unstaged edit" [] {
  let top = repo
  python-sample $top
  ^git -C $top add python
  ^git -C $top commit -q -m python
  "\ndef broken(value):\n    return value\n" | save --append ($top | path join python/src/looprail/clean.py)
  assert equal (run-checks $top [python-lint] --staged) []
  assert equal (run-checks $top [python-lint]) [python-lint]
  rm --recursive --force $top
}

def "test auto-fix rewrites handwritten python once and leaves the generated modules" [] {
  let top = repo
  python-sample $top
  let hand = $top | path join python/src/looprail/clean.py
  "import os\n\n\ndef ready(value: int)->int:\n    return value\n" | save --force $hand
  let proto = $top | path join python/src/looprail/protocol.py
  let proto_text = "import os\n\n\ndef stay(value: int)->int:\n    return value\n"
  $proto_text | save --force $proto
  let model = $top | path join python/src/looprail/looprail_model.py
  $proto_text | save --force $model
  let script = $top | path join nix/dev/script.py
  "def ready(value: int)->int:\n    return value\n" | save --force $script
  let real = fixers
  let registry = {
    go-format: { group: go, check: go-format, run: {|top| null } }
    tidy: { group: go, check: tidy, run: {|top| null } }
    toml-format: { group: go, check: toml-format, run: {|top| null } }
    python-lint: ($real.python-lint)
    python-format: ($real.python-format)
    generated: { group: go, check: generated, run: {|top| null } }
    nix-format: { group: nix, check: nix-format, run: {|top| null } }
  }
  let names = fixers-of $registry all
  assert equal (run-fixers $top $names --registry $registry) []
  let fixed = open --raw $hand
  assert not ($fixed | str contains "import os")
  assert ($fixed | str contains "-> ")
  assert equal (open --raw $proto) $proto_text
  assert equal (open --raw $model) $proto_text
  assert ((open --raw $script) | str contains "-> ")
  let state = tree-state $top
  assert equal (run-fixers $top $names --registry $registry) []
  assert equal (tree-state $top) $state
  rm --recursive --force $top
}

# With no ruff on PATH, python-tool says to enter nix develop, and builds nothing.
def "test python-tool fails when the tool is not on PATH and starts no nix" [] {
  let bin = ^mktemp -d -t looprail-bin.XXXXXX | str trim
  let marker = $bin | path join nix-ran
  $"#!/bin/sh\ntouch '($marker)'\n" | save ($bin | path join nix)
  ^chmod +x ($bin | path join nix)
  let msg = with-env { PATH: [$bin] } {
    try { python-tool ruff; "" } catch {|e| $e.msg }
  }
  assert equal $msg "ruff is not on PATH: run this inside nix develop"
  assert not ($marker | path exists)
  rm --recursive --force $bin
}

# A wheel tree the archive rules accept, then one wrong version and a second
# requirement, and one extra file.
def "test python-dist rejects a version mismatch and an unexpected file" [] {
  let root = ^mktemp -d -t looprail-python-archive.XXXXXX | str trim
  let info = $root | path join "looprail-2026.12.17.dist-info"
  mkdir ($root | path join looprail) $info
  "class X:\n    pass\n" | save ($root | path join looprail protocol.py)
  "\n" | save ($root | path join looprail py.typed)
  "__version__ = \"2026.12.17\"\n" | save ($root | path join looprail _version.py)
  "" | save ($root | path join looprail __init__.py)
  "License\n" | save ($info | path join LICENSE)
  "Metadata-Version: 2.1\nName: looprail\nVersion: 2026.12.17\nRequires-Dist: pydantic<3,>=2.11\n" | save ($info | path join METADATA)
  assert equal (python-archive-problems wheel $root "2026.12.17") []
  "Metadata-Version: 2.1\nName: looprail\nVersion: 0.dev0\nRequires-Dist: pydantic<3,>=2.11\nRequires-Dist: requests\n" | save --force ($info | path join METADATA)
  let mismatch = python-archive-problems wheel $root "2026.12.17" | str join "\n"
  assert str contains $mismatch "version does not match"
  assert str contains $mismatch "want only pydantic"
  "Metadata-Version: 2.1\nName: looprail\nVersion: 2026.12.17\nRequires-Dist: pydantic<3,>=2.11\n" | save --force ($info | path join METADATA)
  mkdir ($root | path join docs)
  "x\n" | save ($root | path join docs readme.md)
  let extra = python-archive-problems wheel $root "2026.12.17" | str join "\n"
  assert str contains $extra "docs/readme.md"
  rm --recursive --force $root
}

# The archive rules refuse a bad platform wheel: a RECORD that omits the CLI,
# a CLI that is missing, not executable, of another target or of another
# version, and a CLI that says another version when python-archive.py said
# runs it. python_archive_test.py holds the cases, on fake wheels.
def "test the archive rules refuse a bad platform wheel" [] {
  let py = python-tool python3
  let tests = $looprail_dev | path join .. python_archive_test.py
  let run = ^$py -P $tests | complete
  assert equal $run.exit_code 0 $run.stderr
}

# The check itself builds a copy of python/ and the license, with the CLI of
# each release target built from looprail/, and fails when the archives hold
# a file the rules do not name.
def "test the python-dist check builds the package and fails on an unexpected file" [] {
  let top = repo
  let checkout = $looprail_dev | path join .. .. .. | path expand
  ^cp -a ($checkout | path join python) ($top | path join python)
  ^cp -a ($checkout | path join LICENSE) ($top | path join LICENSE)
  ^cp -a ($checkout | path join looprail) ($top | path join looprail)
  mkdir ($top | path join nix/packages)
  ^cp -a ($checkout | path join nix/packages/release-targets.json) ($top | path join nix/packages/release-targets.json)
  assert equal (run-checks $top [python-dist]) []
  "VALUE = 1\n" | save ($top | path join python/src/looprail/extra.py)
  assert equal (run-checks $top [python-dist]) [python-dist]
  rm --recursive --force $top
}

def "test nix-build skips a change that reaches no source and refuses an untracked source" [] {
  let top = repo
  mkdir ($top | path join nix/dev) ($top | path join site)
  "nix_build = [\"looprail\"]\nnix_build_sources = [\"site\"]\n" | save ($top | path join $packages_file)
  let log = $top | path join log
  let context = {|changes| { root: $top, top: $top, log: $log, changes: $changes, staged: false, json: false, timestamp: "0" } }
  let check = (registry).nix-build.run
  do $check (do $context [file.txt])
  "new\n" | save ($top | path join site/new.html)
  "notes\n" | save ($top | path join notes.txt)
  let error = error-of { do $check (do $context [site/templates/layout.html]) }
  assert str contains $error "omit untracked build inputs"
  assert str contains $error "site/new.html"
  assert not ($error | str contains "notes.txt")
  rm --recursive --force $top
}

def "test every demo has its file and is completed" [] {
  let top = ^git rev-parse --show-toplevel | str trim
  let demos = { home: demo.toml, parallel: parallel.toml, foreach: foreach.toml, wave: wave.toml, state: state.toml }
  let dir = $top | path join looprail (go-packages $top demo)
  let texts = completions | transpose shell text
  for demo in ($demos | transpose name file) {
    assert ($dir | path join $demo.file | path exists) $"the ($demo.name) demo's ($demo.file) is not in ($dir)"
    for c in $texts {
      assert str contains $c.text $demo.name $"the ($c.shell) completions do not complete the ($demo.name) demo"
    }
  }
  let unknown = ^nu --no-config-file ($looprail_dev | path join main.nu) demo nosuch | complete
  assert not ($unknown.exit_code == 0) "looprail-dev demo nosuch runs"
  assert str contains $unknown.stderr "use home, parallel, foreach, wave or state"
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

def affected-reads [] { { "site/mds/usage.md": ["looprail/internal/b"], "site/static/": ["looprail/internal/d"] } }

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
  assert equal (affected [site/mds/usage.md] $reads) [$"($m)/internal/b" $"($m)/internal/c"]
  assert equal (affected [site/mds/usage.md] ($reads | reject "site/mds/usage.md")) []
  assert equal (affected [site/static/rules/file.md] $reads) [$m $"($m)/internal/d"]
  assert equal (affected [site/static/rules/file.md] ($reads | reject "site/static/")) []
  assert equal (affected [site/static.md site/mds/usage.md.orig] $reads) [] "a key matches only its own file or what is below its folder"
  assert equal (affected [site/mds/usage.md looprail/internal/a/sub/s.go] $reads) [$"($m)/internal/a/sub" $"($m)/internal/b" $"($m)/internal/c"]
  assert equal (affected [site/mds/usage.md looprail/internal/a/sub/s.go] ($reads | reject "site/mds/usage.md")) [$"($m)/internal/a/sub"]
}

def "test a change to the pages' lint config runs the render package's tests" [] {
  let top = ^git rev-parse --show-toplevel | str trim
  let m = $affected_module
  let front = {|d| { path: $"($m)/internal/front/($d)", dir: $"looprail/internal/front/($d)", deps: [] } }
  let pkgs = [(do $front render) (do $front confirm) (do $front web/simple)]
  let reads = go-packages $top read_by_tests
  for f in [looprail/internal/front/biome.json looprail/internal/front/lint/html-sinks.grit looprail/internal/front/lint/README.md] {
    assert equal (affected-selection [$f] $pkgs $reads $m) [$"($m)/internal/front/render"] $"($f) does not run the render tests"
  }
  assert equal (affected-selection [looprail/internal/front/ts/common/schema.cases.json] $pkgs $reads $m) [$"($m)/internal/front/render" $"($m)/internal/front/confirm" $"($m)/internal/front/web/simple"]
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
  assert equal (affected [docs/contributing/development.md README.md nix/dev/looprail-dev/test.nu] (affected-reads)) []
}

def "test test affected and race run go test on what the changes of the branch reach" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git -C $top fetch -q origin
  ^git -C $top switch -q -c feature/x
  mkdir ($top | path join nix dev) ($top | path join looprail internal a) ($top | path join site mds) ($top | path join docs)
  "[read_by_tests]\n\"site/mds/usage.md\" = [\"looprail/internal/b\"]\n" | save ($top | path join $packages_file)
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
  assert equal (do $run affected) ["generate ./..." "test example.com/lr/internal/a example.com/lr/internal/b"]
  assert equal (do $run race) ["generate ./..." "test -race example.com/lr/internal/a example.com/lr/internal/b"]
  rm ($top | path join looprail internal a a.go)
  "# CLI\n" | save ($top | path join site mds usage.md)
  assert equal (do $run affected) ["generate ./..." "test example.com/lr/internal/b"]
  rm ($top | path join site mds usage.md)
  "# Other\n" | save ($top | path join docs other.md)
  assert equal (do $run affected) [] "a change that reaches nothing runs no go test"
  "go 1.25\n" | save ($top | path join looprail go.mod)
  assert equal (do $run affected) ["generate ./..." "test ./..."]
  rm ($top | path join looprail go.mod)
  ^git -C $top remote remove origin
  assert equal (do $run affected) ["generate ./..." "test ./..."] "with no merge base it tests everything"
  rm --recursive --force $top $origin $go
}

def "test check --state records a failed result and exits 0" [] {
  let top = repo
  let cli = $looprail_dev | path join main.nu
  let updates = $top | path join state-updates
  1..301 | each { "line" } | str join "\n" | save ($top | path join long.md)
  let run = do { cd $top; with-env { LOOPRAIL_STATE_UPDATES: $updates } { ^nu --no-config-file $cli check docs --state | complete } }
  assert equal $run.exit_code 0
  assert str contains $run.stdout "==> docs"
  let recorded = open --raw $updates | lines | each {|l| $l | str replace "failures+=" "" | from json }
  assert equal ($recorded | select name status) [{ name: docs, status: failed }]
  rm --recursive --force $top
}

def "test Go test JSON includes outcomes and diagnostics" [] {
  let top = repo
  let module = $top | path join looprail
  mkdir $module
  "module example.com/testjson\ngo 1.25\n" | save ($module | path join go.mod)
  [
    'package fixture'
    'import "testing"'
    'func TestPass(t *testing.T) {}'
    'func TestSkip(t *testing.T) { t.Skip("skip reason") }'
    'func TestFail(t *testing.T) { t.Run("child", func(t *testing.T) { t.Fatal("child failure") }) }'
  ] | str join "\n" | save ($module | path join fixture_test.go)
  let cli = $looprail_dev | path join main.nu
  let run = {|args| cd $top; ^nu --no-config-file $cli test ...$args --json | complete }
  let passed = do $run [affected --run "^TestPass$" --count 2 -v .]
  assert equal $passed.exit_code 0
  assert equal ($passed.stdout | from json) { name: example.com/testjson.TestPass, status: passed, report: "" }
  assert str contains $passed.stderr "TestPass"

  let mixed = do $run [all]
  assert equal $mixed.exit_code 1
  let tests = $mixed.stdout | from json | get tests

  let updates = $top | path join state-updates
  let recorded = do { cd $top; with-env { LOOPRAIL_STATE_UPDATES: $updates } { ^nu --no-config-file $cli test all --state | complete } }
  assert equal $recorded.exit_code 0
  assert str contains $recorded.stdout "child failure"
  assert str contains $recorded.stdout "FAIL\texample.com/testjson"
  assert not ($recorded.stdout | str contains "TestPass")
  let failures = open --raw $updates | lines | each {|l| $l | str replace "failures+=" "" | from json }
  assert equal ($failures | select name status) [{ name: example.com/testjson.TestFail, status: failed }]
  assert equal $tests.status [passed skipped failed]
  assert str contains $tests.1.report "skip reason"
  assert str contains $tests.2.report "child failure"

  let empty = do $run [unit --run NoMatch .]
  assert equal $empty.exit_code 0
  assert equal ($empty.stdout | from json) { tests: [] }

  "package fixture\nvar _ = missingName\n" | save ($module | path join broken.go)
  let broken = do $run [unit]
  assert equal $broken.exit_code 1
  let failure = $broken.stdout | from json | get tests.0
  assert equal $failure.name "example.com/testjson"
  assert equal $failure.status failed
  assert str contains $failure.report "missingName"
  rm --recursive --force $top
}

# A rules.New line of a Go rule file, declaring the rule ID with WORDS.
def rule-line [id: string, words: string = "The rule."] {
  $"\trule_($id | str replace --all '-' '_') = rules.New\(rules.File, \"($id)\", \"($words)\", \"%s\"\)\n"
}

def format-repo [] {
  let top = repo
  let files = {
    "looprail/internal/spec/version.go": "package spec\n\nconst Version = \"0.1.0\"\n"
    "looprail/internal/spec/since.go": "package spec\n\n// The table.\nvar SinceTable = map[int][]string{1: {\"metadata\"}}\n"
    "looprail/looprail.schema.json": "{\"description\": \"A file.\", \"properties\": {\"description\": {\"type\": \"string\", \"description\": \"What it does.\"}}}\n"
    "looprail/internal/spec/rules.go": $"package spec\n\nvar \(\n(rule-line name-required 'The name is missing.')\truleSchemaTable = rules.New\(rules.Types, schema.RuleTable, \"A schema is not a table.\", \"%s\"\)\n\)\n"
    "looprail/internal/spec/tmpl/rules.go": $"package tmpl\n\nvar \(\n(rule-line when-form)\)\n"
    "looprail/internal/spec/schema/load.go": "package schema\n\nconst (\n\tRuleTable = \"schema-table\"\n)\n"
    "looprail/lrp/proposals/0000-proposals.md": "---\nlrp: 0\nsince: 0.1.0\n---\n"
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
  edit $top looprail/internal/spec/rules.go "The name is missing." "The name is not set."
  edit $top looprail/looprail.schema.json "What it does." "One sentence on what it does."
  edit $top looprail/internal/spec/since.go "The table." "The since table."
  assert equal (do $problems) "" "a change to wording alone is no format change"
  edit $top looprail/looprail.schema.json "{\"type\": \"string\"," "{\"additionalProperties\": true, \"type\": \"string\","
  assert equal (do $problems) "" "additionalProperties: true, the default, is no format change"
  edit $top looprail/internal/spec/since.go "1: {\"metadata\"}" "1: {\"metadata\"}, 2: {\"step.timeout\"}"
  let none = do $problems
  assert str contains $none "These files changed the looprail file format:\n  looprail/internal/spec/since.go"
  assert str contains $none "spec.Version in looprail/internal/spec/version.go is still 0.1.0"
  assert str contains $none "No new LRP was added"
  edit $top looprail/internal/spec/rules.go "var (\n" $"var \(\n(rule-line timeout-range 'Out of range.')"
  assert str contains (do $problems) "  looprail/internal/spec/rules.go: rule timeout-range added"
  edit $top looprail/internal/spec/version.go "0.1.0" "0.1.1"
  let lrp = $top | path join looprail/lrp/proposals/0001-timeouts.md
  "---\nlrp: 1\nsince: 0.2.0\n---\n" | save $lrp
  assert str contains (do $problems) "No new LRP has since: 0.1.1, the new spec.Version: looprail/lrp/proposals/0001-timeouts.md has since: 0.2.0"
  "---\nlrp: 1\nsince: 0.1.1\n---\n" | save --force $lrp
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

def "test the lrp check reads the rule ids of the rules.New calls, so a rule may be reworded or move" [] {
  let r = format-repo
  let top = $r.top
  let rules = "looprail/internal/spec/rules.go"
  let tmpl = "looprail/internal/spec/tmpl/rules.go"
  let consts = "looprail/internal/spec/schema/load.go"
  edit $top $rules "var (\n" $"var \(\n(rule-line steps-unique)"
  ^git -C $top add -A
  ^git -C $top commit -q -m "three rules"
  ^git -C $top push -q origin feature/x:refs/heads/main
  ^git -C $top fetch -q origin
  let problems = {|| lrp-problems $top $top false | str join "\n" }
  let reset = {|| ^git -C $top checkout -q -- looprail }
  assert equal (rule-ids (open --raw ($top | path join $rules)) (open --raw ($top | path join $consts))) [steps-unique name-required schema-table] "a constant id is read from its declaration"
  edit $top $rules "The name is missing." "The name is not set."
  edit $top $tmpl "The rule." "`when` is not one expression."
  assert equal (do $problems) "" "a wording edit is no format change"
  do $reset
  edit $top $tmpl "var (\n" $"var \(\n(rule-line timeout-range)"
  assert str contains (do $problems) $"  ($tmpl): rule timeout-range added" "an id added is a format change"
  do $reset
  edit $top $rules (rule-line steps-unique) ""
  assert str contains (do $problems) $"  ($rules): rule steps-unique removed" "an id removed is a format change"
  do $reset
  edit $top $rules (rule-line steps-unique) ""
  edit $top $tmpl "var (\n" $"var \(\n(rule-line steps-unique 'Two steps share a name.')"
  assert equal (do $problems) "" "a rule moved to the other file is no format change"
  edit $top $rules "var (\n" $"var \(\n(rule-line steps-unique)"
  assert str contains (do $problems) $"($rules), ($tmpl): rule steps-unique declared 2 times, was 1" "an id declared twice is a format change"
  do $reset
  edit $top $consts "\"schema-table\"" "\"schema-tables\""
  let renamed = do $problems
  assert str contains $renamed $"  ($rules): rule schema-table removed" "a constant's new value is a format change"
  assert str contains $renamed $"  ($rules): rule schema-tables added"
  do $reset
  edit $top $consts "RuleTable =" "RuleNotATable ="
  edit $top $rules "schema.RuleTable" "schema.RuleNotATable"
  assert equal (do $problems) "" "a constant renamed with its value kept is no format change"
  ^git -C $top add -A
  assert equal (lrp-problems $top $top true) [] "nor in the staged index"
  ^git -C $top reset -q
  do $reset
  edit $top $rules (rule-line name-required 'The name is missing.') ""
  ^git -C $top add -A
  assert str contains (lrp-problems $top $top true | str join "\n") $"  ($rules): rule name-required removed" "the staged index drops an id too"
  rm --recursive --force $top $r.origin
}

def "test the lrp check takes a draft LRP that the change implements" [] {
  let r = format-repo
  let top = $r.top
  let lrp = $top | path join looprail/lrp/proposals/0001-timeouts.md
  "---\nlrp: 1\nstatus: draft\nsince:\n---\n" | save $lrp
  "---\nlrp: 0\nsince: 0.1.0\n---\n\nMore.\n" | save --force ($top | path join looprail/lrp/proposals/0000-proposals.md)
  ^git -C $top add -A
  ^git -C $top commit -q -m "draft LRP"
  ^git -C $top push -q origin feature/x:refs/heads/main
  ^git -C $top fetch -q origin
  let problems = {|| lrp-problems $top $top false | str join "\n" }
  assert equal (do $problems) ""
  edit $top looprail/internal/spec/since.go "1: {\"metadata\"}" "1: {\"metadata\"}, 2: {\"step.timeout\"}"
  edit $top looprail/internal/spec/version.go "0.1.0" "0.1.1"
  edit $top looprail/lrp/proposals/0000-proposals.md "More." "Edited."
  assert str contains (do $problems) "No new LRP was added" "an edit to an implemented LRP does not count"
  "---\nlrp: 1\nstatus: draft\nsince:\n---\n\nEdited.\n" | save --force $lrp
  assert str contains (do $problems) "No new LRP was added" "an edit to a draft that leaves it a draft does not count"
  "---\nlrp: 1\nstatus: implemented\nsince: 0.2.0\n---\n" | save --force $lrp
  assert str contains (do $problems) "No new LRP has since: 0.1.1"
  "---\nlrp: 1\nstatus: implemented\nsince: 0.1.1\n---\n" | save --force $lrp
  assert equal (do $problems) "" "implementing a draft LRP from main passes"
  rm --recursive --force $top $r.origin
}

def "test the lrp check freezes the test data of a released migrator" [] {
  let r = format-repo
  let top = $r.top
  let data = "looprail/internal/spec/migrate/testdata"
  let files = {
    $"($data)/0.1.0/spec-version/before.toml": "spec_version = \"0.0.1\"\n"
    $"($data)/0.1.0/spec-version/after.toml": "spec_version = \"0.1.0\"\n"
    $"($data)/0.2.0/timeout/after.toml": "timeout = \"1m\"\n"
  }
  for f in ($files | transpose path text) {
    mkdir ($top | path join $f.path | path dirname)
    $f.text | save ($top | path join $f.path)
  }
  ^git -C $top add -A
  ^git -C $top commit -q -m "migrator test data"
  ^git -C $top push -q origin feature/x:refs/heads/main
  ^git -C $top fetch -q origin
  let problems = {|| released-problems $top $top false | str join "\n" }
  assert equal (do $problems) ""
  edit $top $"($data)/0.1.0/spec-version/after.toml" "0.1.0" "0.1.1"
  let found = do $problems
  assert str contains $found $"changed or went:\n  ($data)/0.1.0/spec-version/after.toml"
  assert str contains $found "a later change to the loader cannot break it"
  ^git -C $top add -A
  assert str contains (released-problems $top $top true | str join "\n") $"($data)/0.1.0/spec-version/after.toml" "the staged index is compared too"
  ^git -C $top checkout -q HEAD -- $data
  for f in [before after] {
    let path = $top | path join $"($data)/0.1.0/steps/($f).toml"
    mkdir ($path | path dirname)
    "steps = []\n" | save $path
  }
  edit $top $"($data)/0.2.0/timeout/after.toml" "1m" "2m"
  assert equal (do $problems) "" "a new pair of a released version and a change to an unreleased one pass"
  rm ($top | path join $"($data)/0.1.0/spec-version/before.toml")
  assert str contains (do $problems) $"($data)/0.1.0/spec-version/before.toml" "a released file may not go"
  rm --recursive --force $top $r.origin
}

def "test the lrp check fails a version bump with no LRP and points to the rule" [] {
  let r = format-repo
  let top = $r.top
  edit $top looprail/internal/spec/version.go "0.1.0" "0.2.0"
  let found = lrp-problems $top $top false
  assert equal $found ["spec.Version in looprail/internal/spec/version.go changed from 0.1.0 to 0.2.0." "No new LRP was added under looprail/lrp/proposals/, and no draft one implemented."]
  let failed = run-checks $top [lrp]
  assert equal $failed [lrp]
  let failure = open --raw (failure-dir $top | path join lrp.failure)
  assert str contains $failure "changed from 0.1.0 to 0.2.0"
  assert str contains $failure "Behaviour you must not break\" in AGENTS.md"
  rm --recursive --force $top $r.origin
}

def "test branch update-main fast-forwards main" [] {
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
  rm --recursive --force $top $origin $other
}

def "test diff snapshots the checkout against the selected remote branch" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  cd $top
  "branch work" | save committed.txt
  ^git add committed.txt
  ^git commit -qm feature
  ^git push -q origin HEAD:refs/heads/release/v2

  "staged" | save --force file.txt
  ^git add file.txt
  "working" | save --force file.txt
  "new" | save untracked.txt
  let cli = $looprail_dev | path join main.nu
  let runs = 1..10 | par-each {|i| ^nu --no-config-file $cli diff | complete }
  for result in $runs {
    assert equal $result.exit_code 0 $result.stderr
    assert equal $result.stdout $runs.0.stdout
  }
  for text in ["+branch work" "+working" "+new"] { assert str contains $runs.0.stdout $text }
  let release = ^nu --no-config-file $cli diff origin/release/v2 | complete
  assert equal $release.exit_code 0 $release.stderr
  assert not ($release.stdout | str contains committed.txt)
  assert equal (^git show :file.txt) staged
  assert equal (^git ls-files --others --exclude-standard) untracked.txt
  cd -
  rm --recursive --force $top $origin
}

def "test branch start commits the work once, and with a base commits nothing" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git -C $top fetch -q origin
  let first = ^git -C $top rev-parse HEAD | str trim
  let on_main = try { do { cd $top; main branch start }; false } catch { true }
  assert $on_main "branch start ran on main"
  assert equal (^git -C $top rev-list --count HEAD | str trim) "1"
  ^git -C $top checkout -q -b work
  "work\n" | save ($top | path join work.txt)
  let started = do { cd $top; main branch start } | from json
  let head = ^git -C $top rev-parse HEAD | str trim
  assert equal $started.base $head
  assert equal (^git -C $top rev-list --count origin/main..HEAD | str trim) "1"
  assert equal (^git -C $top log -1 --format=%s | str trim) "Work before the code loop"
  assert equal (do { cd $top; main branch start } | from json | get base) $head
  assert equal (^git -C $top rev-list --count origin/main..HEAD | str trim) "1"
  assert equal (do { cd $top; main branch start --base $first } | from json | get base) $first
  assert equal (do { cd $top; main branch start --base origin/main } | from json | get base) $first
  assert equal (^git -C $top rev-list --count origin/main..HEAD | str trim) "1"
  let missing = try { do { cd $top; main branch start --base nope }; false } catch {|e| $e.msg | str contains "nope" }
  assert $missing "a revision that does not resolve is not named"
  rm --recursive --force $top $origin
}

def "test diff --base shows what changed after base and leaves out what a merge of origin/main brought, and all of it on main" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  let other = ^mktemp -d -t looprail-other.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git clone -q $origin $other
  ^git -C $other config user.email test@example.com
  ^git -C $other config user.name test
  ^git -C $top checkout -q -b work
  "before\n" | save ($top | path join before.txt)
  ^git -C $top add before.txt
  ^git -C $top commit -q -m before
  let base = ^git -C $top rev-parse HEAD | str trim
  "after\n" | save --force ($top | path join file.txt)
  "untracked\n" | save ($top | path join new.txt)
  let changed = do { cd $top; main diff --base $base } | into string
  for text in ["+after" "+untracked"] { assert str contains $changed $text }
  assert not ($changed | str contains before.txt)
  "main\n" | save ($other | path join main.txt)
  ^git -C $other add main.txt
  ^git -C $other commit -q -m main
  ^git -C $other push -q origin main
  ^git -C $top add --all
  ^git -C $top commit -q -m coder
  ^git -C $top fetch -q origin
  ^git -C $top merge -q --no-edit origin/main
  "more\n" | save ($top | path join more.txt)
  let merged = do { cd $top; main diff --base $base } | into string
  for text in ["+after" "+untracked" "+more"] { assert str contains $merged $text }
  assert not ($merged | str contains main.txt)
  assert not ($merged | str contains before.txt)
  assert str contains (do { cd $top; main diff } | into string) before.txt
  let released = ^git -C $other rev-parse HEAD~1 | str trim
  let on_main = do { cd $other; main diff --base $released } | into string
  assert str contains $on_main "+main" "on main, diff --base keeps main's own commits since base"
  rm --recursive --force $top $origin $other
}

def "test ticket read hands the code loop origin/main as its base" [] {
  let found = ticket-of { number: 7, title: "Fix it", body: "", comments: [], issueType: null } ".worktrees"
  assert equal $found.items.0.base "origin/main"
  assert equal $found.items.0.remote "origin/main"
  assert equal $found.items.0.merge_main "Fix it"
  assert equal $found.branch "feature/7/fix-it"
}

def "test ticket read names the branch from the issue type, whatever the labels" [] {
  let issue = { number: 7, title: "Fix it", body: "", comments: [], labels: [{ name: "feature" } { name: "chore" }] }
  for case in [[type branch]; [Bug "bug/7/fix-it"] [Task "chore/7/fix-it"] [Feature "feature/7/fix-it"] [Epic "feature/7/fix-it"]] {
    let found = ticket-of ($issue | insert issueType { name: $case.type }) ".worktrees"
    assert equal $found.branch $case.branch $"an issue of the type ($case.type)"
  }
  assert equal (ticket-of ($issue | insert issueType { name: "Bug" }) ".worktrees" "main" "ticket").branch "ticket/7/fix-it" "--prefix wins over the issue type"
}

def "test ticket read names a ticket branch and hands a task the ticket branch as its base" [] {
  let issue = { number: 7, title: "Fix it", body: "", comments: [], issueType: null }
  let ticket = ticket-of $issue ".worktrees" "main" "ticket"
  assert equal $ticket.branch "ticket/7/fix-it"
  let task = ticket-of ($issue | merge { number: 9 }) ".worktrees" "ticket/7/fix-it"
  assert equal $task.branch "feature/9/fix-it"
  assert equal $task.items.0.base "origin/ticket/7/fix-it"
  assert equal $task.items.0.remote "origin/ticket/7/fix-it"
}

def "test ticket read --reuse starts from the earlier branch and catches it up with the base first" [] {
  let issue = { number: 7, title: "Fix it", body: "", comments: [], issueType: null }
  let fresh = ticket-of $issue ".worktrees" "ticket/3/x"
  assert equal $fresh.start "origin/ticket/3/x"
  assert equal $fresh.catch_up []
  let reused = ticket-of $issue ".worktrees" "ticket/3/x" "" "bug/7/old"
  assert equal $reused.branch "bug/7/old"
  assert equal $reused.worktree ".worktrees/bug-7-old"
  assert equal $reused.start "origin/bug/7/old"
  assert equal ($reused.catch_up | length) 1
  assert equal ($reused.catch_up.0 | reject task) { worktree: ".worktrees/bug-7-old", merge_main: "Fix it", remote: "origin/ticket/3/x", resolve: true }
  assert str contains $reused.task "bug/7/old already holds work"
}

def "test ticket pr finds the pull requests of an issue by branch or body, never from a fork" [] {
  let prs = [
    { url: a, headRefName: "feature/7/x", body: "", isCrossRepository: false }
    { url: b, headRefName: "feature/70/x", body: "Closes #70", isCrossRepository: false }
    { url: c, headRefName: "y", body: "Part of #7.", isCrossRepository: false }
    { url: d, headRefName: "z", body: "fixes #7", isCrossRepository: false }
    { url: e, headRefName: "feature/7/x", body: null, isCrossRepository: true }
  ]
  assert equal (prs-for $prs 7 | get url) [a c d]
}

def "test pr open names the issue in the body of a moved pull request the way its new base needs" [] {
  assert equal (body-for-base "Part of #7" 7 main) "Closes #7"
  assert equal (body-for-base "Notes" 7 main) "Notes\n\nCloses #7"
  assert equal (body-for-base "Fixes #7" 7 main) "Fixes #7"
  assert equal (body-for-base "Closes #7" 7 "ticket/3/x") "Part of #7"
  assert equal (body-for-base "" 7 "ticket/3/x") "Part of #7"
}

def "test pr merge closes the issue of --close unless --close-if is false" [] {
  assert equal (issue-to-close 7 "true") 7
  assert equal (issue-to-close 0 "true") 0
  assert equal (issue-to-close 7 "false") 0
  let refused = try { issue-to-close 7 "maybe"; "" } catch {|e| $e.msg }
  assert str contains $refused "give true or false"
  # nu reads a bare true or false as a bool. Outside a repo, pr merge fails
  # at its first git command, after its flags are parsed.
  let dir = ^mktemp -d -t looprail-check-test.XXXXXX | str trim
  for value in [true false] {
    let result = do { cd $dir; ^$nu.current-exe --no-config-file ($looprail_dev | path join main.nu) pr merge url --close 7 --close-if ($value | into string) } | complete
    assert str contains $result.stderr "not a git repository"
  }
  rm -r $dir
}

def "test plan-issues files no parent and names the given issue when it nests the waves" [] {
  let plan = {
    title: "Big", summary: "How."
    waves: [{ number: 1, title: "One", goal: "Goal.", tasks: [{ id: a, title: "A", body: "Do a.", type: feature, category: easy, files: ["x.go"] }] }]
  }
  let own = plan-issues $plan "#5"
  assert equal ($own | get key) [parent wave-1 task-a]
  assert str contains ($own | get 1 | get body) "the plan \"Big\""
  let nested = plan-issues $plan "#5" 5
  assert equal ($nested | get key) [wave-1 task-a]
  assert str contains ($nested | get 0 | get body) "of #5"
  assert str contains ($nested | get 0 | get body) "merged into the branch of the issue"
  assert str contains ($nested | get 1 | get body) "wave 1 of #5"
}

def "test scope link gives the task issues and the wave issues in wave order" [] {
  let waves = [
    { number: 15, title: "Wave 1: One", tasks: [{ number: 16, id: a, title: "A" } { number: 17, id: b, title: "B" }] }
    { number: 18, title: "Wave 2: Two", tasks: [{ number: 19, id: c, title: "C" }] }
  ]
  assert equal (link-lists $waves) { waves: [[16 17] [19]], wave_issues: [15 18] }
}

def "test a ticket lands into main when its issue closes, and into another branch when its issue closes or its pull request merges" [] {
  let issues = [
    { number: 1, state: CLOSED, title: a }
    { number: 2, state: OPEN, title: b }
    { number: 3, state: OPEN, title: c }
  ]
  let merged = head-tickets ["feature/2/x" "ticket/9/y" "no-ticket" "bug/2/z"]
  assert equal $merged [2 9]
  let base = "ticket/5/big"
  assert equal ([1 2 3 4 9] | each {|n| ticket-state $n $base $issues $merged }) [CLOSED MERGED OPEN MISSING MERGED]
  assert equal ([1 2 3 4] | each {|n| ticket-state $n main $issues $merged }) [CLOSED OPEN OPEN MISSING]
  assert equal (landed-tickets [1 2 3] $base $issues $merged) [1 2]
  assert equal (landed-tickets [1 2 3] main $issues $merged) [1]
}

def "test wave close closes only the open wave issues whose tasks have all landed" [] {
  let issues = [
    { number: 1, state: CLOSED, title: a }
    { number: 2, state: OPEN, title: b }
    { number: 3, state: OPEN, title: c }
    { number: 4, state: CLOSED, title: d }
    { number: 10, state: OPEN, title: w1 }
    { number: 11, state: OPEN, title: w2 }
    { number: 12, state: CLOSED, title: w3 }
  ]
  let parsed = [[1 2] [3] [4]]
  let base = "ticket/5/big"
  assert equal (waves-to-close $parsed [10 11 12] $base $issues [2]) [{ number: 10, wave: 1 }]
  assert equal (waves-to-close $parsed [10 11 12] main $issues [2]) []
  assert equal (waves-to-close $parsed [10 11 12] $base $issues [2 3]) [{ number: 10, wave: 1 } { number: 11, wave: 2 }]
  let mismatch = try { waves-to-close $parsed [10 11] $base $issues []; "" } catch {|e| $e.msg }
  assert str contains $mismatch "3 waves but 2 wave issues"
}

def "test worktree remove keeps a branch that is not on origin/main, and --into takes the ticket branch it was merged into" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git -C $top switch -q -c ticket/1/x
  "ticket\n" | save ($top | path join ticket.txt)
  ^git -C $top add --all
  ^git -C $top commit -q -m ticket
  ^git -C $top push -q origin ticket/1/x
  ^git -C $top switch -q main
  let path = do { cd $top; add-worktree feature/2/y ($top | path join .worktrees) origin/ticket/1/x }
  "task\n" | save ($path | path join task.txt)
  ^git -C $path add --all
  ^git -C $path commit -q -m task
  ^git -C $path push -q origin feature/2/y:refs/heads/ticket/1/x
  let refused = try { do { cd $top; main worktree remove $path }; false } catch { true }
  assert $refused "a branch merged only into the ticket branch is not removed from origin/main"
  assert ($path | path exists)
  do { cd $top; main worktree remove $path --into origin/ticket/1/x }
  assert not ($path | path exists)
  assert equal (^git -C $top branch --list feature/2/y | str trim) ""
  rm --recursive --force $top $origin
}

def "test merge start opens a merge of a moved main, and settle hands back a conflict or a broken check and commits a passing merge" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  let other = ^mktemp -d -t looprail-other.XXXXXX | str trim
  let state = ^mktemp -t looprail-state.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git clone -q $origin $other
  ^git -C $other config user.email test@example.com
  ^git -C $other config user.name test
  let push_main = {|file: string, text: string|
    $text | save --force ($other | path join $file)
    ^git -C $other add $file
    ^git -C $other commit -q -m $file
    ^git -C $other push -q origin main
  }
  let in_top = {|run: closure| with-env { LOOPRAIL_STATE: $state } { do { cd $top; do $run } } | from json }
  ^git -C $top switch -q -c work

  do $push_main main.txt "main\n"
  "work\n" | save ($top | path join work.txt)
  assert equal (do $in_top { main merge start "" }) { conflicted: false, clean: [] } "an empty message merges nothing"
  let start = do $in_top { main merge start "the work" }
  assert equal $start { conflicted: false, clean: [{ worktree: (^git -C $top rev-parse --show-toplevel | str trim) }] }
  assert equal (^git -C $top log -1 --format=%s | str trim) "the work"
  assert (merging $top)

  { failures: [{ name: docs, status: failed, report: "too long" }] } | to json | save --force $state
  let broken = do $in_top { main merge settle "the work" false }
  assert equal ($broken.feedback | get title) ["Fix the checks the merge of origin/main broke"]
  assert str contains $broken.feedback.0.body "fail on it: docs."
  assert (merging $top) "a broken merge stays open"

  { failures: [] } | to json | save --force $state
  assert equal (do $in_top { main merge settle "the work" false }) { feedback: [] }
  assert not (merging $top) "a passing merge is committed"

  do $push_main file.txt "main side\n"
  "branch side\n" | save --force ($top | path join file.txt)
  assert equal (do $in_top { main merge start "more work" }) { conflicted: true, clean: [] }
  let conflict = do $in_top { main merge settle "more work" true }
  assert equal ($conflict.feedback | get title) ["Resolve the conflicts of the merge of origin/main"]
  assert str contains $conflict.feedback.0.body "conflicts in: file.txt."
  rm --recursive --force $top $origin $other $state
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
  let sources = glob ($looprail_dev | path join "*.nu") | where {|f| not ($f | path basename | str ends-with "_test.nu") }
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

def "test commit-message prefixes a ticket branch's messages once and leaves other branches' alone" [] {
  let top = repo
  let title = "Make the outputs available, in every mode (web, std)"
  ^git -C $top switch -q -c feature/473/make-the-outputs
  assert equal (commit-message $top "Sync the docs") "Sync the docs" "a branch with no ticket keeps the message"
  assert equal (commit-message $top "Sync the docs" --issue 473) "Sync the docs (#473)"
  record-ticket $top feature/473/make-the-outputs 473 $title
  assert equal (branch-ticket $top) { number: 473, title: $title }
  let prefixed = $"\(issue-473\): ($title) - Sync the docs \(#473\)"
  assert equal (commit-message $top "Sync the docs") $prefixed
  assert equal (commit-message $top "Sync the docs" --issue 9) $prefixed "the recorded ticket wins over --issue"
  assert equal (commit-message $top $title) $"\(issue-473\): ($title) \(#473\)"
  assert equal (commit-message $top $prefixed) $prefixed "a prefixed message is prefixed twice"
  ^git -C $top switch -q -c other
  assert equal (commit-message $top "Sync the docs") "Sync the docs" "another branch takes the ticket's prefix"
  rm --recursive --force $top
}

def "test worktree add records the ticket, its commits carry it once, and worktree remove drops it" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  let branch = "feature/5/fix-it"
  let root = $top | path join .worktrees
  let add = {|| do { cd $top; main worktree add $branch $root --issue 5 --title "Fix it" } | from json | get worktree }
  let path = do $add
  assert equal (do $add) $path "a resumed run keeps the worktree"
  "work\n" | save ($path | path join work.txt)
  do { cd $path; main branch commit "Fix it" } | ignore
  "docs\n" | save ($path | path join docs.txt)
  do { cd $path; main branch commit "(issue-5): Fix it - Sync the docs (#5)" } | ignore
  assert equal (^git -C $path log --format=%s origin/main..HEAD | lines) [
    "(issue-5): Fix it - Sync the docs (#5)"
    "(issue-5): Fix it (#5)"
  ]
  ^git -C $path push -q origin $"($branch):main"
  do { cd $top; main worktree remove $path }
  assert equal (^git -C $top config --get-regexp '^branch\.feature/5/' | complete | get stdout) "" "the recorded ticket outlives the branch"
  let alone = try { do { cd $top; main worktree add $branch $root --issue 5 }; false } catch { true }
  assert $alone "--issue without --title is taken"
  rm --recursive --force $top $origin
}

def "test every commit looprail-dev makes takes its message from commit-message, but the merge of origin/main" [] {
  let sources = glob ($looprail_dev | path join "*.nu") | where {|f| ($f | path basename) != "shared.nu" and not ($f | path basename | str ends-with "_test.nu") }
  let calls = $sources | each {|f|
    open --raw $f | lines | enumerate
      | where {|l| $l.item =~ '(\^git|git-locked)\b.*\scommit\s' or $l.item =~ '\^gh\s+pr\s+merge\b' }
      | each {|l| { file: ($f | path basename), line: ($l.index + 1), text: ($l.item | str trim) } }
  } | flatten
  # The commit of a merge of origin/main keeps git's default message.
  let merges = $calls | where {|c| $c.text =~ '\scommit\s.*--no-edit' }
  assert equal ($merges | get file) ["merge.nu"]
  # A pull request merged from a branch with no ticket keeps GitHub's default subject.
  let defaults = $calls | where {|c| $c.text =~ '^\^gh\s+pr\s+merge\s+\$url\s+--merge$' }
  assert equal ($defaults | get file) ["pr.nu"]
  let own = $calls | where {|c| $c.text !~ '\scommit\s.*--no-edit' and $c not-in $defaults }
  assert (($own | length) >= 4) "the scan finds the commits of branch, merge and pr"
  let plain = $own | where {|c| $c.text !~ '(-m|--subject) \(commit-message ' }
  assert equal $plain [] "a commit in looprail-dev does not take its message from commit-message"
}

def "test use-scratch-dir makes the scratch folder of the checkout when it is missing and points the temp folders at it" [] {
  hide-env --ignore-errors LOOPRAIL_CURRENT_RUN_DIR
  # Resolved, as git shows it: a run's TMPDIR can be a symlink.
  let top = repo | path expand
  let cache = ^mktemp -d -t looprail-cache.XXXXXX | str trim
  with-env { XDG_CACHE_HOME: $cache } {
    let dir = scratch-dir $top
    assert ($dir | str starts-with ($cache | path join lrt))
    assert (($dir | path basename | str length) == 8)
    assert (not ($dir | path exists)) "the scratch folder is made before it is used"
    let seen = do { cd $top; use-scratch-dir; [$env.TMPDIR $env.GOTMPDIR] }
    assert equal $seen [$dir $dir]
    assert ($dir | path exists) "use-scratch-dir did not make the scratch folder"
    "kept" | save ($dir | path join old)
    assert equal (do { cd $top; main scratch }) $dir
    assert equal (ls $dir | length) 1 "main scratch emptied the scratch folder"
  }
  rm --recursive --force $top $cache
}

def "test use-scratch-dir keeps the temp folders of a looprail run and makes no scratch folder" [] {
  let top = repo
  let cache = ^mktemp -d -t looprail-cache.XXXXXX | str trim
  let run = $cache | path join run
  let vars = { XDG_CACHE_HOME: $cache, LOOPRAIL_CURRENT_RUN_DIR: $run, TMPDIR: ($run | path join tmp), GOTMPDIR: ($run | path join gotmp) }
  with-env $vars {
    let seen = do { cd $top; use-scratch-dir; [$env.TMPDIR $env.GOTMPDIR] }
    assert equal $seen [($run | path join tmp) ($run | path join gotmp)]
    assert (not (scratch-dir $top | path exists)) "use-scratch-dir made a scratch folder inside a run"
  }
  rm --recursive --force $top $cache
}

def "test the launcher runs the scripts of the main checkout, the store or LOOPRAIL_DEV_SRC" [] {
  let dir = ^mktemp -d -t looprail-launcher.XXXXXX | str trim | path expand
  let store = $dir | path join store
  mkdir $store
  # A fake nu that prints each argument it was given on a line of its own.
  let fake_nu = $dir | path join nu
  "#!/bin/sh\nprintf '%s\\n' \"$@\"\n" | save $fake_nu
  ^chmod +x $fake_nu
  let launcher = $dir | path join looprail-dev
  open --raw ($looprail_dev | path join .. looprail-dev-launcher.sh)
    | str replace --all "@store@" $store | str replace --all "@nu@" $fake_nu | save $launcher
  let args = [check "a b" ""]
  let run = {|cwd: path, src: any|
    do {
      cd $cwd
      hide-env --ignore-errors GIT_DIR GIT_WORK_TREE LOOPRAIL_DEV_SRC
      let vars = if $src == null { {} } else { { LOOPRAIL_DEV_SRC: $src } }
      with-env ({ GIT_CEILING_DIRECTORIES: $dir } | merge $vars) { ^sh $launcher ...$args | complete }
    }
  }
  let ran = {|cwd: path, src: any|
    let r = do $run $cwd $src
    assert equal $r.exit_code 0 $r.stderr
    let printed = $r.stdout | lines
    assert equal ($printed | first 2) ["--no-config-file" "-c"]
    let line = $printed | get 2 | parse --regex "^source '(?<main>.*)'; main (?<args>.*)$"
    assert equal ($line | length) 1 ($printed | get 2)
    assert equal $line.0.args "check 'a b' ''" "each argument is one word of the command line"
    $line.0.main | path dirname
  }

  let main = repo
  let scripts = $main | path join nix dev looprail-dev
  mkdir $scripts
  "" | save ($scripts | path join main.nu)
  ^git -C $main add -A
  ^git -C $main commit -q -m scripts
  let wt = $main | path join .worktrees wt
  ^git -C $main worktree add -q -b wt $wt
  let other = repo
  let outside = $dir | path join outside
  mkdir $outside
  let bare = $dir | path join bare
  mkdir $bare

  assert equal (do $ran $wt null) ($scripts | path expand) "a worktree runs its main checkout's scripts"
  assert equal (do $ran $other null) $store "a repo with no scripts runs the store's"
  assert equal (do $ran $outside null) $store "outside any repo runs the store's"
  assert equal (do $ran $wt store) $store
  assert equal (do $ran $outside ($wt | path join nix dev looprail-dev)) ($wt | path join nix dev looprail-dev)
  let missing = do $run $wt $bare
  assert equal $missing.exit_code 2
  assert equal $missing.stdout ""
  assert str contains $missing.stderr $"LOOPRAIL_DEV_SRC=($bare) holds no main.nu"
  # -h or --help anywhere hands the line main would have run, then every
  # argument as a string, to the help.
  for help in [--help -h] {
    let helped = do { cd $outside; with-env { LOOPRAIL_DEV_SRC: store } { ^sh $launcher check "a b" $help | complete } }
    assert equal $helped.exit_code 0 $helped.stderr
    let line = $helped.stdout | lines | get 2
    assert ($line | str contains $"; looprail-dev-help r#'source '($store)/main.nu'; main check 'a b' ($help)'# ") $line
    assert ($line | str ends-with $" 'check' 'a b' '($help)'") $line
  }
  rm --recursive --force $dir $main $other
}

def "test the launcher hands main each argument whole, also one that starts with a dash" [] {
  let dir = ^mktemp -d -t looprail-launcher.XXXXXX | str trim | path expand
  let launcher = $dir | path join looprail-dev
  open --raw ($looprail_dev | path join .. looprail-dev-launcher.sh)
    | str replace --all "@store@" $dir | str replace --all "@nu@" $nu.current-exe | save $launcher
  let launch = {|src: path, args: list<string>|
    with-env { LOOPRAIL_DEV_SRC: $src } { ^sh $launcher ...$args | complete }
  }

  # A main that prints what it was given, with the real help.
  let echo = $dir | path join echo
  mkdir $echo
  $"use '($looprail_dev | path join cli.nu)' [looprail-dev-help]
# Echoes its arguments.
def \"main echo\" [first: string, ...rest: string, --title \(-t\): string, --issue: int, --force \(-f\), --base: string] {
  { first: $first, rest: $rest, title: $title, issue: $issue, force: $force, base: $base } | to json --raw
}
def main [] {}
" | save ($echo | path join main.nu)
  # A raw string fails on a text that starts with its #s, as release notes do.
  let odd = ["it's" "r#'x'#" "" "a\nb" "$x" "(echo hi)" "a;b" "#" "##x'" "## it's" "# a\nb's" "## Features\n- the run's x" "##a'#b"]
  let r = do $launch $echo [echo "--web2: a b" ...$odd --title "--a;b c" --issue "7" --force "--base=--x=1 2"]
  assert equal $r.exit_code 0 $r.stderr
  assert equal ($r.stdout | from json) { first: "--web2: a b", rest: $odd, title: "--a;b c", issue: 7, force: true, base: "--x=1 2" }
  # A plain value after = keeps its type: an int, a bool, or a string.
  let typed = do $launch $echo [echo x "--issue=7" "--force=false" "--base=a/b.c" "--title=-x"]
  assert equal $typed.exit_code 0 $typed.stderr
  assert equal ($typed.stdout | from json) { first: "x", rest: [], title: "-x", issue: 7, force: false, base: "a/b.c" }
  # -h or --help as the value of a flag is that value, not a call for help.
  for args in [[echo x --title -h] [echo x -t --help] [echo x -ft -h]] {
    let valued = do $launch $echo $args
    assert equal $valued.exit_code 0 $valued.stderr
    assert equal ($valued.stdout | from json | get title) ($args | last) $"($args) did not run main echo"
  }
  for args in [[echo x -h] [echo x --title y --help] [echo x -f -h] [echo -h --title -h]] {
    let helped = do $launch $echo $args
    assert equal $helped.exit_code 0 $helped.stderr
    assert str contains $helped.stdout "Usage:\n  looprail-dev echo " $"($args) printed no help"
  }

  # worktree add records the whole title.
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  for t in [{ n: 1, title: "--web2: render markdown" } { n: 2, title: "-x" }] {
    let branch = $"bug/($t.n)/x"
    let added = do { cd $top; do $launch $looprail_dev [worktree add $branch .worktrees --issue ($t.n | into string) --title $t.title] }
    assert equal $added.exit_code 0 $added.stderr
    let path = $top | path join ($added.stdout | from json | get worktree)
    assert equal (branch-ticket $path) { number: $t.n, title: $t.title }
  }
  rm --recursive --force $dir $top $origin
}

# Every command main.nu defines, as it is typed after `looprail-dev`.
const nested_commands = [
  "check" "check list" "hook" "hook pre-commit" "hook pre-push" "auto-fix" "lint" "test" "gen" "gen site" "run" "demo"
  "diff" "branch" "branch update-main" "branch start" "branch commit" "merge" "merge start" "merge settle"
  "worktree" "worktree add" "worktree remove" "ticket" "ticket read" "ticket pr" "pr" "pr open" "pr merge" "pr scrap"
  "scope" "scope read" "scope print" "scope issues" "scope link" "wave" "wave open" "wave report" "wave close"
  "followup" "followup list" "followup check" "followup items" "followup close" "followup report"
  "planned" "planned list" "planned checklist" "planned check-review" "planned triage" "planned check" "planned done"
  "planned scope" "planned scope list" "planned scope apply"
  "release" "release check" "release docs" "release build" "release publish"
  "fix-main" "fix-main status" "fix-main pending" "fix-main watch" "fix-main check" "fix-main push" "fix-main report" "scratch"
  "decide" "decide diff" "decide review-diff" "decide audit-slice" "decide audit" "decide cite" "decide docs"
]

# The commands looprail-dev had before it was cut down, none of which is left.
const removed_commands = [task review ci parallel atlas project issue]

def "test every command is nested under its use and no flat name is left" [] {
  let main = $looprail_dev | path join main.nu
  let names = ^nu --no-config-file -c $"source '($main)'; scope commands | where name starts-with 'main' | get name | to json --raw" | from json
  for name in $nested_commands { assert ($"main ($name)" in $names) $"looprail-dev ($name) is not defined" }
  let defined = $names | where {|n| $n != "main" } | each {|n| $n | str replace "main " "" }
  assert equal ($defined | where {|n| $n not-in $nested_commands }) [] "a command is defined that this test does not list"
  let texts = completions
  for name in $nested_commands {
    assert str contains $texts.nu $"export extern \"looprail-dev ($name)\"" $"the nu completions do not offer ($name)"
    assert str contains $texts.fish $"'($name)'" $"the fish completions do not offer ($name)"
  }
  for c in ($texts | transpose shell text) {
    for word in ($nested_commands | split row " " | uniq) {
      assert str contains $c.text $word $"the ($c.shell) completions do not complete ($word)"
    }
  }
  # What each offers right after looprail-dev.
  let bash_top = $texts.bash | parse --regex "(?m)^ *''\\) opts='([^']*)'" | get capture0.0 | split row " "
  let zsh_top = $texts.zsh | parse --regex "(?m)^ *\\(''\\) commands=\\((.*?)\\); values=" | get capture0.0
    | parse --regex "'([a-z-]+):" | get capture0
  let fish_top = $texts.fish | parse --regex "(?m)^complete -c looprail-dev -n '__looprail_dev_at '\\\\'''\\\\''' -a '([a-z-]+)'" | get capture0
  for name in ($nested_commands | where {|n| not ($n | str contains " ") }) {
    assert ($name in $bash_top) $"the bash completions do not offer ($name) first"
    assert ($name in $zsh_top) $"the zsh completions do not offer ($name) first"
    assert ($name in $fish_top) $"the fish completions do not offer ($name) first"
  }
  for name in $removed_commands {
    assert ($"main ($name)" not-in $names) $"looprail-dev ($name) is still defined"
    assert not ($texts.nu | str contains $"\"looprail-dev ($name)") $"the nu completions still offer ($name)"
    assert ($name not-in $bash_top) $"the bash completions still offer ($name)"
    assert ($name not-in $zsh_top) $"the zsh completions still offer ($name)"
    assert ($name not-in $fish_top) $"the fish completions still offer ($name)"
  }
  assert str contains $texts.nu "--base: string" "the nu completions lack worktree add --base"
  assert str contains $texts.bash "'worktree add') opts='--base --issue --title'" "the bash completions lack worktree add --base, --issue or --title"
  for flag in [base issue title] {
    assert str contains $texts.zsh $"'--($flag):" $"the zsh completions lack worktree add --($flag)"
    assert str contains $texts.fish $"-l ($flag) -r" $"the fish completions lack worktree add --($flag)"
  }
  for flag in [staged json state] {
    assert str contains $texts.fish $"__looprail_dev_at '\\''check'\\''' -l ($flag)" $"the fish completions lack check --($flag)"
  }
}

# The launcher with the real nu, running the scripts of this checkout.
def launch [...args: string] {
  let dir = ^mktemp -d -t looprail-launcher.XXXXXX | str trim | path expand
  let launcher = $dir | path join looprail-dev
  open --raw ($looprail_dev | path join .. looprail-dev-launcher.sh)
    | str replace --all "@store@" $dir | str replace --all "@nu@" $nu.current-exe | save $launcher
  let run = with-env { LOOPRAIL_DEV_SRC: $looprail_dev } { ^sh $launcher ...$args | complete }
  rm --recursive --force $dir
  $run
}

def "test an unknown command prints one line naming it and exits 2, and so does a bare looprail-dev with its help" [] {
  for args in [[nope] [nope check] [nope --json]] {
    let run = launch ...$args
    assert equal $run.exit_code 2 $run.stderr
    assert equal $run.stdout ""
    assert equal $run.stderr "looprail-dev: \"nope\" is not a command\n"
  }
  let grouped = launch hook nope
  assert equal $grouped.exit_code 2 $grouped.stderr
  assert equal $grouped.stderr "looprail-dev: \"hook nope\" is not a command\n"
  for bare in [{ args: [], usage: "looprail-dev <command> [flags]", lists: check } { args: [hook], usage: "looprail-dev hook <command>", lists: pre-commit }] {
    let run = launch ...$bare.args
    assert equal $run.exit_code 2 $run.stderr
    assert equal $run.stdout ""
    assert str contains $run.stderr $"Usage:\n  ($bare.usage)\n"
    assert str contains $run.stderr $"\n  ($bare.lists) "
    assert not ($run.stderr =~ '(?m)^\s*(> )?main\b') $"a bare looprail-dev ($bare.args) names main"
  }
}

def "test the help names looprail-dev and its commands, never main or custom" [] {
  for args in [[--help] [-h] [check --help] [check docs -h] [hook --help] [test --help] [gen site --help] [worktree add -h]] {
    let run = launch ...$args
    assert equal $run.exit_code 0 $run.stderr
    assert str contains $run.stdout $"Usage:\n  looprail-dev " $"($args) prints no usage line"
    assert not ($run.stdout =~ '(?m)^\s*(> )?main\b') $"($args) names main"
    assert not ($run.stdout | str contains "(custom)") $"($args) says custom"
  }
  let top = launch ...[--help]
  for name in [check test gen] { assert str contains $top.stdout $"\n  ($name) " $"the help does not list ($name)" }
  let check = launch ...[check --help]
  for line in ["looprail-dev check [flags] [name]" "looprail-dev check <command>" "  list " "--staged" "--json" "--state" "-h, --help"] {
    assert str contains $check.stdout $line $"check --help lacks ($line)"
  }
  let gen = launch ...[gen --help]
  assert str contains $gen.stdout "  site " "gen --help does not list gen site"
  assert str contains $gen.stdout "--check"
  let unknown = launch ...[nope --help]
  assert equal $unknown.exit_code 2
  assert equal $unknown.stderr "looprail-dev: \"nope\" is not a command\n"
}

def main [] {
  let tests = [
    { name: "named check JSON on stdout and exit status", run: { test named check JSON on stdout and exit status } }
    { name: "check list names every registered check", run: { test check list names every registered check } }
    { name: "a failure writes its file and a pass removes it", run: { test a failure writes its file and a pass removes it } }
    { name: "a check that fails once and passes its rerun is flaky, not failed", run: { test a check that fails once and passes its rerun is flaky, not failed } }
    { name: "a check that fails twice writes its failure from the rerun", run: { test a check that fails twice writes its failure from the rerun } }
    { name: "a staged export holds only the index", run: { test a staged export holds only the index } }
    { name: "each docs rule fails the docs check in any file, and a page at every limit passes", run: { test each docs rule fails the docs check in any file, and a page at every limit passes } }
    { name: "the docs check names each file, line, rule and size, outside fences", run: { test the docs check names each file, line, rule and size, outside fences } }
    { name: "the toml-lint check fails on a warning, not only on an error", run: { test the toml-lint check fails on a warning, not only on an error } }
    { name: "the looprails check loads every looprail file from the root and names each that does not load", run: { test the looprails check loads every looprail file from the root and names each that does not load } }
    { name: "the naming check holds the title of each looprail to its entry, naming the file", run: { test the naming check holds the title of each looprail to its entry, naming the file } }
    { name: "every check has one hook tier and completes", run: { test every check has one hook tier and completes } }
    { name: "a check with no tier or an unknown one stops the hooks", run: { test a check with no tier or an unknown one stops the hooks } }
    { name: "each hook runs its tier and pre-push the tests, reporting every failure", run: { test each hook runs its tier and pre-push the tests, reporting every failure } }
    { name: "the tracked hooks call looprail-dev hook in a worktree and stop on failure", run: { test the tracked hooks call looprail-dev hook in a worktree and stop on failure } }
    { name: "every fixer names a check that exists, and every fixer and group completes", run: { test every fixer names a check that exists, and every fixer and group completes } }
    { name: "auto-fix lists the groups and runs the fixers of a group in order past one that fails", run: { test auto-fix lists the groups and runs the fixers of a group in order past one that fails } }
    { name: "the packages file is read from the given checkout and names the file and key it lacks", run: { test the packages file is read from the given checkout and names the file and key it lacks } }
    { name: "every package in the packages file is in the checkout", run: { test every package in the packages file is in the checkout } }
    { name: "relevant takes a source and what is below a source folder, and nothing beside them", run: { test relevant takes a source and what is below a source folder, and nothing beside them } }
    { name: "nix-build builds the release and the site, from every file they read", run: { test nix-build builds the release and the site, from every file they read } }
    { name: "python fixers are in the go group before generated", run: { test python fixers are in the go group before generated } }
    { name: "python checks fail on a seeded violation of their own rule", run: { test python checks fail on a seeded violation of their own rule } }
    { name: "python-lint and its fixer sort looprail as first-party", run: { test python-lint and its fixer sort looprail as first-party } }
    { name: "a staged python check ignores an unstaged edit", run: { test a staged python check ignores an unstaged edit } }
    { name: "auto-fix rewrites handwritten python once and leaves the generated modules", run: { test auto-fix rewrites handwritten python once and leaves the generated modules } }
    { name: "python-tool fails when the tool is not on PATH and starts no nix", run: { test python-tool fails when the tool is not on PATH and starts no nix } }
    { name: "python-dist rejects a version mismatch and an unexpected file", run: { test python-dist rejects a version mismatch and an unexpected file } }
    { name: "the archive rules refuse a bad platform wheel", run: { test the archive rules refuse a bad platform wheel } }
    { name: "the python-dist check builds the package and fails on an unexpected file", run: { test the python-dist check builds the package and fails on an unexpected file } }
    { name: "nix-build skips a change that reaches no source and refuses an untracked source", run: { test nix-build skips a change that reaches no source and refuses an untracked source } }
    { name: "nix-files finds the files of a worktree and skips the folders inside it", run: { test nix-files finds the files of a worktree and skips the folders inside it } }
    { name: "check --state records a failed result and exits 0", run: { test check --state records a failed result and exits 0 } }
    { name: "Go test JSON includes outcomes and diagnostics", run: { test Go test JSON includes outcomes and diagnostics } }
    { name: "affected selects the package a change is in and its importers, and no other", run: { test affected selects the package a change is in and its importers, and no other } }
    { name: "affected selects what a read_by_tests file or folder names, and less without the entry", run: { test affected selects what a read_by_tests file or folder names, and less without the entry } }
    { name: "a change to the pages' lint config runs the render package's tests", run: { test a change to the pages' lint config runs the render package's tests } }
    { name: "affected selects everything for the module and flake files and with no merge base", run: { test affected selects everything for the module and flake files and with no merge base } }
    { name: "affected selects nothing for a change that reaches no package", run: { test affected selects nothing for a change that reaches no package } }
    { name: "test affected and race run go test on what the changes of the branch reach", run: { test test affected and race run go test on what the changes of the branch reach } }
    { name: "the lrp check needs a new LRP and a bump for a format change", run: { test the lrp check needs a new LRP and a bump for a format change } }
    { name: "the lrp check reads the rule ids of the rules.New calls, so a rule may be reworded or move", run: { test the lrp check reads the rule ids of the rules.New calls, so a rule may be reworded or move } }
    { name: "the lrp check takes a draft LRP that the change implements", run: { test the lrp check takes a draft LRP that the change implements } }
    { name: "the lrp check freezes the test data of a released migrator", run: { test the lrp check freezes the test data of a released migrator } }
    { name: "the lrp check fails a version bump with no LRP and points to the rule", run: { test the lrp check fails a version bump with no LRP and points to the rule } }
    { name: "every demo has its file and is completed", run: { test every demo has its file and is completed } }
    { name: "tree-state sees edited, untracked and removed files", run: { test tree-state sees edited, untracked and removed files } }
    { name: "branch update-main fast-forwards main", run: { test branch update-main fast-forwards main } }
    { name: "diff snapshots the checkout against the selected remote branch", run: { test diff snapshots the checkout against the selected remote branch } }
    { name: "branch start commits the work once, and with a base commits nothing", run: { test branch start commits the work once, and with a base commits nothing } }
    { name: "diff --base shows what changed after base and leaves out what a merge of origin/main brought, and all of it on main", run: { test diff --base shows what changed after base and leaves out what a merge of origin/main brought, and all of it on main } }
    { name: "ticket read hands the code loop origin/main as its base", run: { test ticket read hands the code loop origin/main as its base } }
    { name: "ticket read names the branch from the issue type, whatever the labels", run: { test ticket read names the branch from the issue type, whatever the labels } }
    { name: "ticket read names a ticket branch and hands a task the ticket branch as its base", run: { test ticket read names a ticket branch and hands a task the ticket branch as its base } }
    { name: "plan-issues files no parent and names the given issue when it nests the waves", run: { test plan-issues files no parent and names the given issue when it nests the waves } }
    { name: "scope link gives the task issues and the wave issues in wave order", run: { test scope link gives the task issues and the wave issues in wave order } }
    { name: "a ticket lands into main when its issue closes, and into another branch when its issue closes or its pull request merges", run: { test a ticket lands into main when its issue closes, and into another branch when its issue closes or its pull request merges } }
    { name: "wave close closes only the open wave issues whose tasks have all landed", run: { test wave close closes only the open wave issues whose tasks have all landed } }
    { name: "worktree remove keeps a branch that is not on origin/main, and --into takes the ticket branch it was merged into", run: { test worktree remove keeps a branch that is not on origin/main, and --into takes the ticket branch it was merged into } }
    { name: "merge start opens a merge of a moved main, and settle hands back a conflict or a broken check and commits a passing merge", run: { test merge start opens a merge of a moved main, and settle hands back a conflict or a broken check and commits a passing merge } }
    { name: "every commit, merge and push looprail-dev makes skips the hooks", run: { test every commit, merge and push looprail-dev makes skips the hooks } }
    { name: "commit-message prefixes a ticket branch's messages once and leaves other branches' alone", run: { test commit-message prefixes a ticket branch's messages once and leaves other branches' alone } }
    { name: "worktree add records the ticket, its commits carry it once, and worktree remove drops it", run: { test worktree add records the ticket, its commits carry it once, and worktree remove drops it } }
    { name: "every commit looprail-dev makes takes its message from commit-message, but the merge of origin/main", run: { test every commit looprail-dev makes takes its message from commit-message, but the merge of origin/main } }
    { name: "use-scratch-dir makes the scratch folder of the checkout when it is missing and points the temp folders at it", run: { test use-scratch-dir makes the scratch folder of the checkout when it is missing and points the temp folders at it } }
    { name: "use-scratch-dir keeps the temp folders of a looprail run and makes no scratch folder", run: { test use-scratch-dir keeps the temp folders of a looprail run and makes no scratch folder } }
    { name: "ticket read --reuse starts from the earlier branch and catches it up with the base first", run: { test ticket read --reuse starts from the earlier branch and catches it up with the base first } }
    { name: "ticket pr finds the pull requests of an issue by branch or body, never from a fork", run: { test ticket pr finds the pull requests of an issue by branch or body, never from a fork } }
    { name: "pr open names the issue in the body of a moved pull request the way its new base needs", run: { test pr open names the issue in the body of a moved pull request the way its new base needs } }
    { name: "pr merge closes the issue of --close unless --close-if is false", run: { test pr merge closes the issue of --close unless --close-if is false } }
    { name: "every command is nested under its use and no flat name is left", run: { test every command is nested under its use and no flat name is left } }
    { name: "the launcher runs the scripts of the main checkout, the store or LOOPRAIL_DEV_SRC", run: { test the launcher runs the scripts of the main checkout, the store or LOOPRAIL_DEV_SRC } }
    { name: "the launcher hands main each argument whole, also one that starts with a dash", run: { test the launcher hands main each argument whole, also one that starts with a dash } }
    { name: "an unknown command prints one line naming it and exits 2, and so does a bare looprail-dev with its help", run: { test an unknown command prints one line naming it and exits 2, and so does a bare looprail-dev with its help } }
    { name: "the help names looprail-dev and its commands, never main or custom", run: { test the help names looprail-dev and its commands, never main or custom } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
