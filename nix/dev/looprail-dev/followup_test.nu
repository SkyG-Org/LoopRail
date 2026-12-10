# Regression tests for the followup commands of merge-followups.toml, run by
# `looprail-dev check tooling`.
use std/assert
use followup.nu *
use worktree.nu *

const looprail_dev = path self | path dirname

const findings = [
  { issue: 3, finding: "A runs twice.", evidence: "a.go:10" }
  { issue: 3, finding: "B leaks.", evidence: "b.go:20" }
  { issue: 5, finding: "A has no test.", evidence: "a_test.go:1" }
]

const dropped = [
  { issue: 5, finding: "C is slow.", reason: "C was removed." }
  { issue: 7, finding: "D is wrong.", reason: "D was fixed in #40." }
]

const groups = [
  { key: "a", title: "Fix A", summary: "They are about A.", findings: [{ issue: 3, finding: "A runs twice." } { issue: 5, finding: "A has no test." }] }
  { key: "b", title: "Fix B | leak", summary: "B alone.", findings: [{ issue: 3, finding: "B leaks." }] }
]

def repo [] {
  let dir = ^mktemp -d -t looprail-followup-test.XXXXXX | str trim
  ^git -C $dir init -q -b main
  ^git -C $dir config user.email test@example.com
  ^git -C $dir config user.name test
  "committed\n" | save ($dir | path join file.txt)
  ^git -C $dir add file.txt
  ^git -C $dir commit -q -m init
  $dir
}

def "test status-issues keeps the open issues of the repo with the status only" [] {
  let item = {|n, status, repo, type| { status: $status, content: { number: $n, title: $"T($n)", repository: $repo, type: $type } } }
  let items = [
    (do $item 9 "Follow Up" "SkyG-Org/LoopRail" Issue)
    (do $item 2 "Follow Up" "skyg-org/looprail" Issue)
    (do $item 4 "Done" "SkyG-Org/LoopRail" Issue)
    (do $item 6 "Follow Up" "SkyG-Org/Other" Issue)
    (do $item 8 "Follow Up" "SkyG-Org/LoopRail" PullRequest)
    (do $item 10 "Follow Up" "SkyG-Org/LoopRail" Issue)
    { status: null, content: { type: DraftIssue, title: "draft" } }
  ]
  assert equal (status-issues $items [2 4 6 8 9] "SkyG-Org/LoopRail" "Follow Up") [{ issue: 2, title: T2 } { issue: 9, title: T9 }]
  assert equal (status-issues $items [2 4 6 8 9] "SkyG-Org/LoopRail" "Done") [{ issue: 4, title: T4 }]
  assert equal (status-issues [] [] "SkyG-Org/LoopRail" "Follow Up") []
}

def "test group-problems passes valid groups and names every broken rule" [] {
  assert equal (group-problems $findings $groups) []
  assert equal (group-problems [] []) [] "no finding and no group is valid"
  let broken = [
    { key: "a", title: "Fix A", summary: "", findings: [{ issue: 3, finding: "A runs twice." } { issue: 9, finding: "Made up." }] }
    { key: "a", title: "Again", summary: "S.", findings: [{ issue: 3, finding: "A runs twice." }] }
  ]
  let problems = group-problems $findings $broken
  for want in [
    "group a has no summary"
    "group a lists \"#9: Made up.\", which is not in findings"
    "2 groups have the key \"a\""
    "\"#3: A runs twice.\" is in more than one group"
    "\"#3: B leaks.\" is in no group"
    "\"#5: A has no test.\" is in no group"
  ] {
    assert ($problems | any {|p| $p | str contains $want }) $"no problem says ($want): ($problems | str join '; ')"
  }
}

def "test the plan summary and the report name the groups, what they merge and the obsolete issues" [] {
  assert equal (obsolete-issues $findings $dropped) [7] "an issue with a finding left is not obsolete"
  let summary = plan-summary $findings $dropped $groups abc123
  for want in ["origin/main at abc123" "## Fix A" "Merges #3, #5." "## Fix B | leak" "Merges #3." "## Closed as obsolete" "- #7\n  - D is wrong.: D was fixed in #40."] {
    assert str contains $summary $want
  }
  assert not ($summary | str contains "C is slow") "a dropped finding of a merged issue is listed as obsolete"
  let filed = [
    { key: "a", number: 11, url: "https://x/issues/11", related: "- #3 (open) https://x/issues/3: the source\n- #20 (open) https://x/issues/20: same crash" }
    { key: "b", number: 12, url: "https://x/issues/12", related: "- #7 (open) https://x/issues/7: obsolete source" }
  ]
  let report = report-markdown $findings $dropped $groups $filed abc123
  for want in ["`abc123`" "| [#11](https://x/issues/11) | Fix A | #3, #5 |" "| Fix B \\| leak |" "- #7\n  - D is wrong.: D was fixed in #40." "- #20 (open) https://x/issues/20: same crash"] {
    assert str contains $report $want
  }
  assert not ($report | str contains "the source") "a follow-up of the run is a potential duplicate"
  assert not ($report | str contains "obsolete source") "an obsolete follow-up of the run is a potential duplicate"
  assert equal (filter-related "- https://x/issues/3 the source\nnot a line with a number\n" [3]) ["not a line with a number"]
  let swapped = try { report-markdown $findings $dropped $groups ($filed | reverse) abc123; "" } catch {|e| $e.msg }
  assert str contains $swapped "filed for the group a is the one of b"
}

def "test group-item files a needs-scoping issue with the findings linked and no question on duplicates" [] {
  let item = group-item ($groups | first) $findings abc123 "https://github.com/o/r"
  assert equal ($item | reject body) { key: "a", title: "Fix A", type: "needs-scoping", ask_on_duplicates: false }
  let body = $item.body
  for want in ["## Summary\n\nThey are about A." "## Why" "#3, #5" "abc123" "## Where\n\n- a.go:10\n- a_test.go:1" "## Findings\n\n- A runs twice. ([#3](https://github.com/o/r/issues/3))" "## Proposal\n\nNot scoped yet."] {
    assert str contains $body $want
  }
}

def "test merged-into names every new issue a source went into and refuses a group not filed" [] {
  assert equal (merged-into $groups [11 12]) [{ issue: 3, into: [11 12] } { issue: 5, into: [11] }]
  let missing = try { merged-into $groups [11]; "" } catch {|e| $e.msg }
  assert str contains $missing "2 group(s), but 1 issue(s) were filed; nothing is closed"
  assert equal (obsolete-comment $dropped 7 abc123) "Verified obsolete on main@abc123.\n\n- D is wrong.: D was fixed in #40."
}

def "test followup check records the problems on stdout and fails, and prints the summary once valid" [] {
  let state = ^mktemp -t looprail-followup-state.XXXXXX | str trim
  let cli = $looprail_dev | path join main.nu
  let check = {|| with-env { LOOPRAIL_STATE: $state } { ^nu --no-config-file $cli followup check --sha abc123 | complete } }
  { findings: $findings, dropped: $dropped, groups: ($groups | first 1) } | to json | save --force $state
  let rejected = do $check
  assert not equal $rejected.exit_code 0
  let out = $rejected.stdout | from json
  assert equal $out.summary ""
  assert equal $out.problems ["\"#3: B leaks.\" is in no group; put every finding in exactly one"]
  assert str contains $rejected.stderr "B leaks."
  { findings: $findings, dropped: $dropped, groups: $groups } | to json | save --force $state
  let passed = do $check
  assert equal $passed.exit_code 0
  let out = $passed.stdout | from json
  assert equal $out.problems []
  assert str contains $out.summary "## Fix B | leak"
  let refused = with-env { LOOPRAIL_STATE: $state } { ^nu --no-config-file $cli followup items false | complete }
  assert equal $refused.exit_code 0 $refused.stderr
  assert equal ($refused.stdout | from json) { items: [] }
  rm --force $state
}

def "test a detached checkout of origin/main is reused at the new main and removed" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-origin.XXXXXX | str trim
  ^git clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  let path = $top | path join .worktrees followups-main
  let add = {|| do { cd $top; add-detached-worktree $path } }
  assert equal (do $add) $path
  let first = ^git -C $path rev-parse HEAD | str trim
  assert equal (^git -C $path branch --show-current | str trim) "" "the checkout is on a branch"
  "more\n" | save --force ($top | path join file.txt)
  ^git -C $top commit -q --no-verify -am more
  ^git -C $top push -q --no-verify origin main
  assert equal (do $add) $path "a later run does not reuse the checkout"
  assert not equal (^git -C $path rev-parse HEAD | str trim) $first "the reused checkout is not at the new origin/main"
  ^git -C $top worktree add -q -b other ($top | path join .worktrees on-branch)
  let refused = try { do { cd $top; add-detached-worktree ($top | path join .worktrees on-branch) }; "" } catch {|e| $e.msg }
  assert str contains $refused "not a detached checkout"
  do { cd $top; main worktree remove $path }
  assert not ($path | path exists) "worktree remove keeps a detached checkout"
  rm --recursive --force $top $origin
}

def main [] {
  let tests = [
    { name: "status-issues keeps the open issues of the repo with the status only", run: { test status-issues keeps the open issues of the repo with the status only } }
    { name: "group-problems passes valid groups and names every broken rule", run: { test group-problems passes valid groups and names every broken rule } }
    { name: "the plan summary and the report name the groups, what they merge and the obsolete issues", run: { test the plan summary and the report name the groups, what they merge and the obsolete issues } }
    { name: "group-item files a needs-scoping issue with the findings linked and no question on duplicates", run: { test group-item files a needs-scoping issue with the findings linked and no question on duplicates } }
    { name: "merged-into names every new issue a source went into and refuses a group not filed", run: { test merged-into names every new issue a source went into and refuses a group not filed } }
    { name: "followup check records the problems on stdout and fails, and prints the summary once valid", run: { test followup check records the problems on stdout and fails, and prints the summary once valid } }
    { name: "a detached checkout of origin/main is reused at the new main and removed", run: { test a detached checkout of origin/main is reused at the new main and removed } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
