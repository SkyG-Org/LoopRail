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

def "test the triage summary and the batch item name what was skipped, moved and kept" [] {
  let outcome = triage-outcome $tickets $verdicts
  let summary = triage-summary $outcome abc123
  for want in ["origin/main at abc123" "2 ready, 1 need scoping, 1 too complex" "- #3 Fix A: Clear." "retitled [Needs Scoping]" "- #5 Add B: No Where." "moved to Planned Next (Complex)" "- #7 Rewrite the engine: A new engine."] {
    assert str contains $summary $want
  }
  assert equal (batch-items $outcome.ready $summary .worktrees /c) [{ tickets: [3 9], triage: $summary, worktrees_root: .worktrees, checkout: /c }]
  assert equal (batch-items [] $summary .worktrees /c) [] "a batch runs with no ready ticket"
}

def "test the triage comments say why, once, and the project status is read from the roadmap" [] {
  let scoping = triage-comment needs-scoping "No Where."
  assert str contains $scoping "**Why:** No Where."
  assert str contains $scoping "stays in the column"
  let complex = triage-comment too-complex "Too big."
  assert str contains $complex "Planned Next (Complex)"
  assert not (has-comment [] done)
  assert (has-comment [{ body: (done-comment "https://x/pull/4" 20) }] done)
  assert str contains (done-comment "https://x/pull/4" 20) "Landed on main in https://x/pull/4, with the other tickets of #20."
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
  assert equal (plan-waves $good) "3,9;5"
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

def "test the batch issue lists the tickets and the waves, and the master body closes every ticket" [] {
  let found = [{ issue: 3, title: "Fix A", area: "cli" } { issue: 9, title: "Vague", area: "cli" }]
  let waves = [{ number: 1, tickets: [{ issue: 3, files: ["a.go"] }] } { number: 2, tickets: [{ issue: 9, files: ["b.go" "c/"] }] }]
  let item = umbrella-item $found $waves "Split by file."
  assert equal ($item | reject body) { title: "Planned Next (Simple) batch: #3, #9", area: "cli", type: "chore", ask_on_duplicates: false }
  for want in ["## Summary" "Split by file." "## Where\n\n- #3 Fix A: `a.go`\n- #9 Vague: `b.go`, `c/`" "1. Wave 1: #3.\n2. Wave 2: #9." "## Acceptance criteria"] {
    assert str contains $item.body $want
  }
  assert equal (umbrella-item ($found | update 1.area engine) $waves "").area "repo-quality"
  assert equal (closes-body "Closes #20" [3 9]) "Closes #20\n\nCloses #3\n\nCloses #9"
  assert equal (closes-body "Closes #20\n\nPart of #3\n\nfixes #9" [3 9]) "Closes #20\n\nCloses #3\n\nfixes #9"
  assert equal (waves-markdown $waves "Split.") "## Waves: 2\n\nSplit.\n\n### Wave 1\n\n- #3: `a.go`\n\n### Wave 2\n\n- #9: `b.go`, `c/`"
}

def "test planned check records the problems on stdout and fails, and prints the waves once valid" [] {
  let state = ^mktemp -t looprail-planned-state.XXXXXX | str trim
  let cli = $looprail_dev | path join main.nu
  let check = {|| with-env { LOOPRAIL_STATE: $state } { ^nu --no-config-file $cli planned check 3 9 11 --summary "Why." | complete } }
  { plan: ($plan | first 1) } | to json | save --force $state
  let rejected = do $check
  assert not equal $rejected.exit_code 0
  let out = $rejected.stdout | from json
  assert equal $out.waves ""
  assert equal $out.problems ["#11 is in no wave; put every ready ticket in exactly one"]
  { plan: $plan } | to json | save --force $state
  let passed = do $check
  assert equal $passed.exit_code 0 $passed.stderr
  let out = $passed.stdout | from json
  assert equal $out.problems []
  assert equal $out.waves "3,9;11"
  assert str contains $out.summary "### Wave 2"
  let refused = with-env { LOOPRAIL_STATE: $state } { ^nu --no-config-file $cli planned umbrella stop 3 9 11 | complete }
  assert not equal $refused.exit_code 0 "umbrella files on an answer other than run"
  assert str contains $refused.stderr "not run"
  rm --force $state
}

def main [] {
  let tests = [
    { name: "planned-tickets skips the tickets already marked as needing scoping", run: { test planned-tickets skips the tickets already marked as needing scoping } }
    { name: "triage-outcome sorts the tickets by their last verdict and refuses a gap", run: { test triage-outcome sorts the tickets by their last verdict and refuses a gap } }
    { name: "the triage summary and the batch item name what was skipped, moved and kept", run: { test the triage summary and the batch item name what was skipped, moved and kept } }
    { name: "the triage comments say why, once, and the project status is read from the roadmap", run: { test the triage comments say why, once, and the project status is read from the roadmap } }
    { name: "a triage comment goes with the retitle or the move, and only with it", run: { test a triage comment goes with the retitle or the move, and only with it } }
    { name: "wave-plan-problems passes a valid plan and names every broken rule", run: { test wave-plan-problems passes a valid plan and names every broken rule } }
    { name: "the batch issue lists the tickets and the waves, and the master body closes every ticket", run: { test the batch issue lists the tickets and the waves, and the master body closes every ticket } }
    { name: "planned check records the problems on stdout and fails, and prints the waves once valid", run: { test planned check records the problems on stdout and fails, and prints the waves once valid } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
