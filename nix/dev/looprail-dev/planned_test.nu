# Regression tests for the planned commands of planned-next-simple.toml and
# ticket-batch.toml, run by `looprail-dev check tooling`.
use std/assert
use planned.nu *

const looprail_dev = path self | path dirname

const tickets = [
  { issue: 3, title: "Fix A" }
  { issue: 5, title: "Add B" }
  { issue: 7, title: "Rewrite the engine" }
  { issue: 9, title: "Vague" }
]

const verdicts = [
  { issue: 3, verdict: "ready", reason: "Clear." }
  { issue: 5, verdict: "needs-scoping", reason: "No Where." }
  { issue: 7, verdict: "too-complex", reason: "A new engine." }
  { issue: 9, verdict: "needs-scoping", reason: "First look." }
  { issue: 9, verdict: "ready", reason: "Second look." }
]

const plan = [
  { number: 1, tickets: [{ issue: 3, files: ["looprail/internal/cli/"] } { issue: 9, files: ["docs/cli.md"] }] }
  { number: 2, tickets: [{ issue: 11, files: ["looprail/internal/cli/run.go"] }] }
]

def "test planned-tickets skips the tickets already marked as needing scoping" [] {
  let found = [{ issue: 2, title: "[Needs Scoping] Old" } { issue: 4, title: "New" } { issue: 6, title: "Needs Scoping later" }]
  assert equal (planned-tickets $found) [{ issue: 4, title: "New" } { issue: 6, title: "Needs Scoping later" }]
  assert equal (scoping-title "New") "[Needs Scoping] New"
  assert equal (scoping-title "[Needs Scoping] Old") "[Needs Scoping] Old" "a title is prefixed twice"
}

def "test triage-outcome sorts the tickets by their last verdict and refuses a gap" [] {
  let outcome = triage-outcome $tickets $verdicts
  assert equal $outcome.ready [{ issue: 3, title: "Fix A", reason: "Clear." } { issue: 9, title: "Vague", reason: "Second look." }]
  assert equal $outcome.scoping [{ issue: 5, title: "Add B", reason: "No Where." }]
  assert equal $outcome.complex [{ issue: 7, title: "Rewrite the engine", reason: "A new engine." }]
  assert equal (triage-outcome [] []) { ready: [], scoping: [], complex: [] }
  let broken = try { triage-outcome $tickets [{ issue: 3, verdict: ready, reason: "" } { issue: 12, verdict: ready, reason: "" }]; "" } catch {|e| $e.msg }
  for want in ["#5 has no verdict" "#7 has no verdict" "a verdict names #12"] { assert str contains $broken $want }
}

def "test review keeps one choice per ticket and preserves corrections on retry" [] {
  let options = triage-options $tickets $verdicts [] false
  assert equal ($options | length) 12
  assert equal ($options | first 3 | get group | uniq) ["#3 Fix A"]
  let defaults = $options | where selected
  assert equal $defaults.id [3-ready 5-needs-scoping 7-too-complex 9-ready]
  assert equal (triage-outcome $tickets $defaults) (triage-outcome $tickets $verdicts)
  assert str contains $defaults.3.description "Second look."

  let changed = $options | where id in [3-needs-scoping 5-too-complex 7-ready 9-ready]
  assert equal (review-problem $tickets $changed) ""
  let outcome = triage-outcome $tickets $changed
  assert equal $outcome.ready.issue [7 9]
  assert equal $outcome.scoping.issue [3]
  assert equal $outcome.complex.issue [5]
  assert str contains $outcome.complex.0.reason "reviewer overrode"
  assert equal $outcome.ready.1.reason "Second look."

  let invalid = $options | where id in [3-ready 3-too-complex 7-ready 9-ready]
  assert equal (review-problem $tickets $invalid) "#3 has multiple categories. #5 has no category."
  let retry = triage-options $tickets $verdicts $invalid true
  assert equal ($retry | where selected | get id) $invalid.id
  assert equal (triage-options [] [] [] false) []
  assert equal (review-problem [] []) ""
}

def "test the triage summary and the batch item name what was skipped, moved and kept" [] {
  let outcome = triage-outcome $tickets $verdicts
  let summary = triage-summary $outcome abc123
  for want in ["origin/main at abc123" "2 ready, 1 need scoping, 1 too complex" "- #3 Fix A: Clear." "retitled [Needs Scoping]" "- #5 Add B: No Where." "moved to Planned Next (Complex)" "- #7 Rewrite the engine: A new engine."] {
    assert str contains $summary $want
  }
  assert equal (batch-items $outcome.ready $summary .worktrees /c) [{ tickets: [3 9], triage: $summary, worktrees_root: .worktrees, checkout: /c, check_main: false }]
  assert equal (batch-items [] $summary .worktrees /c) [] "a batch runs with no ready ticket"
}

def "test the triage comments say why and the project status is read from the roadmap" [] {
  let scoping = triage-comment needs-scoping "No Where."
  assert str contains $scoping "**Why:** No Where."
  assert str contains $scoping "stays in the column"
  let complex = triage-comment too-complex "Too big."
  assert str contains $complex "Planned Next (Complex)"
  assert equal (project-status [{ title: "Other", status: { name: "Done" } } { title: "Looprails: Roadmap", status: { name: "Planned Next (Complex)" } }]) "Planned Next (Complex)"
  assert equal (project-status []) ""
}

def "test a triage comment goes with the retitle or the move, and only with it" [] {
  let roadmap = {|status| [{ title: "Looprails: Roadmap", status: { name: $status } }] }
  let first = triage-change needs-scoping "No Where." { title: "Add B", projectItems: (do $roadmap "Planned Next (Simple)") }
  assert equal $first { title: "[Needs Scoping] Add B", comment: (triage-comment needs-scoping "No Where.") } "a first retitle does not comment once"
  assert equal (triage-change needs-scoping "No Where." { title: "[Needs Scoping] Add B", projectItems: [] }) null "a rerun after the retitle comments again"
  let again = triage-change needs-scoping "Still no Where." { title: "Add B", projectItems: [] }
  assert equal $again { title: "[Needs Scoping] Add B", comment: (triage-comment needs-scoping "Still no Where.") } "a ticket whose prefix was removed is not retitled and told the new reason"
  let moved = triage-change too-complex "Too big." { title: "Rewrite", projectItems: (do $roadmap "Planned Next (Simple)") }
  assert equal $moved { status: "Planned Next (Complex)", comment: (triage-comment too-complex "Too big.") } "a first move does not comment once"
  assert equal (triage-change too-complex "Too big." { title: "Rewrite", projectItems: (do $roadmap "Planned Next (Complex)") }) null "a rerun after the move comments again"
  let back = triage-change too-complex "Still too big." { title: "Rewrite", projectItems: (do $roadmap "Planned Next (Simple)") }
  assert equal $back { status: "Planned Next (Complex)", comment: (triage-comment too-complex "Still too big.") } "a ticket moved back is not moved and told the new reason"
}

def "test wave-plan-problems passes a valid plan and names every broken rule" [] {
  let good = [
    { number: 1, tickets: [{ issue: 3, files: ["looprail/internal/cli/"] } { issue: 9, files: ["docs/cli.md"] }] }
    { number: 2, tickets: [{ issue: 5, files: ["looprail/internal/cli/run.go"] }] }
  ]
  assert equal (wave-plan-problems [3 5 9] $good) []
  assert equal (plan-waves $good) [[3 9] [5]]
  assert equal (wave-plan-problems [3] []) ["the plan has no waves"]
  let broken = [
    { number: 1, tickets: [{ issue: 3, files: ["looprail/internal/cli/"] } { issue: 5, files: ["./looprail/internal/cli/run.go"] }] }
    { number: 3, tickets: [{ issue: 3, files: ["a.go"] } { issue: 11, files: [] }] }
  ]
  let problems = wave-plan-problems [3 5 9] $broken
  for want in [
    "wave 1: #3 and #5 both touch looprail/internal/cli/"
    "wave 2 is numbered 3"
    "wave 2 names #11, which is not a ready ticket"
    "wave 2: #11 must name the files it touches"
    "#3 is named 2 times"
    "#9 is in no wave"
  ] {
    assert ($problems | any {|p| $p | str contains $want }) $"no problem says ($want): ($problems | str join '; ')"
  }
}

def "test the waves read as Markdown with the files of each ticket" [] {
  let waves = [{ number: 1, tickets: [{ issue: 3, files: ["a.go"] }] } { number: 2, tickets: [{ issue: 9, files: ["b.go" "c/"] }] }]
  assert equal (waves-markdown $waves "Split.") "## Waves: 2\n\nSplit.\n\n### Wave 1\n\n- #3: `a.go`\n\n### Wave 2\n\n- #9: `b.go`, `c/`"
}

def "test done marks only the closed tickets not Done yet" [] {
  let roadmap = {|status| [{ title: "Looprails: Roadmap", status: { name: $status } }] }
  let facts = [
    { number: 3, state: "CLOSED", projectItems: (do $roadmap "Planned Next (Simple)") }
    { number: 5, state: "OPEN", projectItems: (do $roadmap "Planned Next (Simple)") }
    { number: 7, state: "CLOSED", projectItems: (do $roadmap "Done") }
    { number: 9, state: "CLOSED", projectItems: [] }
  ]
  assert equal (done-tickets $facts) { done: [3 7 9], open: [5], mark: [3 9] }
  assert equal (done-tickets []) { done: [], open: [], mark: [] }
}

const project_items = [
  { status: "Planned Next (Simple)", content: { type: "Issue", number: 21, title: "[Needs Scoping] A", repository: "SkyG-Org/LoopRail" } }
  { status: "Planned Next (Simple)", content: { type: "Issue", number: 22, title: "B", repository: "SkyG-Org/LoopRail" } }
  { status: "Backlog", content: { type: "Issue", number: 23, title: "C", repository: "SkyG-Org/LoopRail" } }
  { status: "Community", content: { type: "Issue", number: 24, title: "D", repository: "SkyG-Org/LoopRail" } }
  { status: "Backlog", content: { type: "PullRequest", number: 25, title: "E", repository: "SkyG-Org/LoopRail" } }
  { status: "Community", content: { type: "Issue", number: 26, title: "F", repository: "Another/Repo" } }
]

def "test scope-tickets takes the prefixed Planned Next tickets and every ticket of the other columns" [] {
  let open = [21 22 23 24 25 26]
  let repo = "SkyG-Org/LoopRail"
  assert equal (scope-tickets $project_items $open $repo "planned-next") [{ issue: 21, title: "[Needs Scoping] A", column: "planned-next" }]
  assert equal (scope-tickets $project_items $open $repo "backlog") [{ issue: 23, title: "C", column: "backlog" }]
  assert equal (scope-tickets $project_items $open $repo "community") [{ issue: 24, title: "D", column: "community" }]
  assert equal (scope-tickets $project_items $open $repo "follow-up") []
  assert equal (scope-tickets $project_items [23] $repo "planned-next") [] "a closed ticket is no ticket to sweep"
  assert equal (scope-status "needs-scoping") "Needs Scoping"
  assert equal (scope-status "follow-up") "Follow Up"
}

def "test scope-title drops the prefix, and leaves a title without one alone" [] {
  assert equal (scope-title "[Needs Scoping] Foo") "Foo"
  assert equal (scope-title "  [Needs Scoping]  Foo  ") "Foo"
  assert equal (scope-title "Foo") "Foo"
  assert equal (scope-title "Needs Scoping later") "Needs Scoping later"
}

def "test the answer comment names the route and what it costs" [] {
  let comment = scope-answer-comment { id: "a-restore", label: "Restore it", description: "Answers an untagged reply, and a stale one can approve a proceed." }
  assert str contains $comment "**Settled:** Restore it"
  assert str contains $comment "`a-restore`"
  assert str contains $comment "a stale one can approve a proceed"
}

def "test planned scope refuses no column and refuses an answer that names no ticket" [] {
  let cli = $looprail_dev | path join main.nu
  let no_column = ^nu --no-config-file $cli planned scope list | complete
  assert not equal $no_column.exit_code 0
  assert str contains $no_column.stderr "at least one column"
  let bad_column = ^nu --no-config-file $cli planned scope list nowhere | complete
  assert not equal $bad_column.exit_code 0
  assert str contains $bad_column.stderr "not a column to sweep"
  let state = ^mktemp -t looprail-planned-state.XXXXXX | str trim
  { answer: { issue: 0, id: "none", label: "none" } } | to json | save --force $state
  let unanswered = with-env { LOOPRAIL_STATE: $state } { ^nu --no-config-file $cli planned scope apply --body /nonexistent | complete }
  rm --force $state
  assert not equal $unanswered.exit_code 0
  assert str contains $unanswered.stderr "names no ticket"
}

def "test planned check records the problems on stdout and fails, and prints the waves once valid" [] {
  let state = ^mktemp -t looprail-planned-state.XXXXXX | str trim
  let cli = $looprail_dev | path join main.nu
  let check = {|| with-env { LOOPRAIL_STATE: $state } { ^nu --no-config-file $cli planned check 3 9 11 --summary "Why." | complete } }
  { plan: ($plan | first 1) } | to json | save --force $state
  let rejected = do $check
  assert not equal $rejected.exit_code 0
  let out = $rejected.stdout | from json
  assert equal $out.waves []
  assert equal $out.problems ["#11 is in no wave; put every ready ticket in exactly one"]
  { plan: $plan } | to json | save --force $state
  let passed = do $check
  assert equal $passed.exit_code 0 $passed.stderr
  let out = $passed.stdout | from json
  assert equal $out.problems []
  assert equal $out.waves [[3 9] [11]]
  assert str contains $out.summary "### Wave 2"
  rm --force $state
}

def main [] {
  let tests = [
    { name: "review keeps one choice per ticket and preserves corrections on retry", run: { test review keeps one choice per ticket and preserves corrections on retry } }
    { name: "planned-tickets skips the tickets already marked as needing scoping", run: { test planned-tickets skips the tickets already marked as needing scoping } }
    { name: "triage-outcome sorts the tickets by their last verdict and refuses a gap", run: { test triage-outcome sorts the tickets by their last verdict and refuses a gap } }
    { name: "the triage summary and the batch item name what was skipped, moved and kept", run: { test the triage summary and the batch item name what was skipped, moved and kept } }
    { name: "the triage comments say why and the project status is read from the roadmap", run: { test the triage comments say why and the project status is read from the roadmap } }
    { name: "a triage comment goes with the retitle or the move, and only with it", run: { test a triage comment goes with the retitle or the move, and only with it } }
    { name: "wave-plan-problems passes a valid plan and names every broken rule", run: { test wave-plan-problems passes a valid plan and names every broken rule } }
    { name: "the waves read as Markdown with the files of each ticket", run: { test the waves read as Markdown with the files of each ticket } }
    { name: "done marks only the closed tickets not Done yet", run: { test done marks only the closed tickets not Done yet } }
    { name: "scope-tickets takes the prefixed Planned Next tickets and every ticket of the other columns", run: { test scope-tickets takes the prefixed Planned Next tickets and every ticket of the other columns } }
    { name: "scope-title drops the prefix, and leaves a title without one alone", run: { test scope-title drops the prefix, and leaves a title without one alone } }
    { name: "the answer comment names the route and what it costs", run: { test the answer comment names the route and what it costs } }
    { name: "planned scope refuses no column and refuses an answer that names no ticket", run: { test planned scope refuses no column and refuses an answer that names no ticket } }
    { name: "planned check records the problems on stdout and fails, and prints the waves once valid", run: { test planned check records the problems on stdout and fails, and prints the waves once valid } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
