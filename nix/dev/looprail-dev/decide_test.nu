# Regression tests for the cutoffs of decide.nu, which review.toml and
# docs-sync.toml apply to the Jev decision model's answers, run by
# `looprail-dev check tooling`.
use std/assert
use decide.nu *

const looprail_dev = path self | path dirname

def finding [n: int, audit: any, confidence: any] {
  { title: $"F($n)", body: $"Body ($n) with \"quotes\"\nand a newline.", audit: $audit, audit_confidence: $confidence }
}

def "test every category routes as audit_routes says" [] {
  let must = [security contract_break acceptance_criteria_violation bug parity_drift ux_regression duplicate_code scope_creep docs_drift missing_test]
  let optional = [unlikely_edge design nit]
  assert equal ($audit_routes | columns | sort) ($must ++ $optional ++ [ignore] | sort) "the table holds the 14 categories"
  for c in $must { assert equal (audit-route $c 0.99) must_fix $c }
  for c in $optional { assert equal (audit-route $c 0.99) optional_fix $c }
  let entries = $audit_routes | columns | enumerate | each {|c| finding $c.index $c.item 0.95 }
  let sorted = audit-sort $entries
  for kind in [must_fix optional_fix ignore] {
    let want = $audit_routes | transpose category route | where route == $kind | get category | sort
    assert equal ($sorted | get $kind | get category | sort) $want $kind
  }
}

def "test an ignore at the confidence cutoff stands and one below it is optional_fix" [] {
  assert equal (audit-route ignore $confidence_cutoff) ignore
  assert equal (audit-route ignore ($confidence_cutoff - 0.01)) optional_fix
  let sorted = audit-sort [(finding 1 ignore $confidence_cutoff) (finding 2 ignore ($confidence_cutoff - 0.01))]
  assert equal ($sorted.ignore | get title) [F1]
  assert equal ($sorted.optional_fix | get title) [F2]
  assert equal $sorted.must_fix []
}

def "test an empty or unknown answer is must_fix whatever its confidence" [] {
  assert equal (audit-route "" 0.99) must_fix
  assert equal (audit-route must_fix 0.1) must_fix "an answer of the old question is unknown"
  assert equal (audit-route typo 0.99) must_fix
  assert (audit-unknown typo)
  assert not (audit-unknown "") "an empty answer is unanswered, not unknown"
  assert not (audit-unknown nit)
}

def "test the three lists partition the findings and keep each category" [] {
  let entries = [
    (finding 1 bug 0.3) (finding 2 nit 0.5) (finding 3 ignore 0.95)
    (finding 4 ignore 0.2) (finding 5 null null) { title: F6, body: "No answer." } (finding 7 unknown 0.9)
  ]
  let sorted = audit-sort $entries
  let all = $sorted.must_fix ++ $sorted.optional_fix ++ $sorted.ignore | get title | sort
  assert equal $all ($entries | get title | sort) "every finding is in exactly one list"
  assert equal $sorted.optional_fix [
    { title: F2, body: (finding 2 nit 0).body, category: nit }
    { title: F4, body: (finding 4 ignore 0).body, category: ignore }
  ]
  assert equal ($sorted.must_fix | select title category) [[title category]; [F1 bug] [F5 ""] [F6 ""] [F7 unknown]] "an entry with no answer is must_fix, with an empty category"
  assert equal ($sorted.ignore | get category) [ignore]
  assert equal (audit-sort []) { must_fix: [], optional_fix: [], ignore: [] }
}

def "test the audit question and audit_routes hold the same categories" [] {
  let review = $looprail_dev | path join .. .. .. .agents looprails review.toml | path expand
  let criteria = open $review | get step.audit.0.questions.audit.criteria | columns | sort
  assert equal $criteria ($audit_routes | columns | sort) "every category of the audit question has a route, and every route a category"
}

# The engine side, that the audit's output replaces the slice's field and a
# skipped failure keeps it, is TestASkippedItemKeepsTheFieldItsOutputWouldReplace
# in looprail/internal/run/engine.
def "test the review sort and unanswered steps gate on the confidence audit-slice gives" [] {
  let review = open ($looprail_dev | path join .. .. .. .agents looprails review.toml | path expand)
  let gate = {|name| $review.step | get $name | get 0.when }
  assert equal (do $gate sort) $"{{ each.audit_confidence != ($unanswered_confidence) }}" "sort takes every finding the audit answered"
  assert equal (do $gate unanswered) $"{{ steps.review.outputs.clean == false && each.audit_confidence == ($unanswered_confidence) }}" "unanswered takes every other"
  assert ($review.step.slice.0.outputs | columns | any {|c| $c == audit_confidence }) "the slice declares the field the gates read"
  assert ($unanswered_confidence < 0) "no confidence the audit gives, from 0 to 1, is the sentinel"
}

def "test decide audit prints one finding in must_fix, optional_fix or neither" [] {
  let finding = { title: "--flag-like title", body: "-b \"quoted\"\nand a newline." }
  let item = {|category| [($finding | insert category $category)] }
  with-env { FINDING_TITLE: $finding.title, FINDING_BODY: $finding.body } {
    assert equal (main decide audit --answer bug --confidence 0.1 | from json) { must_fix: (do $item bug), optional_fix: [] }
    assert equal (main decide audit --answer design --confidence 0.99 | from json) { must_fix: [], optional_fix: (do $item design) }
    assert equal (main decide audit --answer ignore --confidence 0.9 | from json) { must_fix: [], optional_fix: [] } "an ignore at or above the cutoff is in neither"
    assert equal (main decide audit --answer ignore --confidence 0.5 | from json) { must_fix: [], optional_fix: (do $item ignore) }
    assert equal (main decide audit | from json) { must_fix: (do $item ""), optional_fix: [] } "a finding with no answer is must_fix"
    assert equal (main decide audit --answer typo --confidence 0.9 | from json) { must_fix: (do $item typo), optional_fix: [] } "an unknown answer is must_fix"
    let main = $looprail_dev | path join main.nu
    let logged = ^$nu.current-exe --no-config-file $main decide audit | complete
    assert str contains $logged.stderr "Unanswered" "an unanswered finding is logged"
    let unknown = ^$nu.current-exe --no-config-file $main decide audit --answer typo --confidence 0.9 | complete
    assert str contains $unknown.stderr "typo, which audit_routes does not hold" "an unknown answer is logged"
    let ignored = ^$nu.current-exe --no-config-file $main decide audit --answer ignore --confidence 0.9 | complete
    assert str contains $ignored.stderr "Ignored" "an ignored finding is logged"
  }
  let refused = try { with-env { FINDING_TITLE: "", FINDING_BODY: "b" } { main decide audit --answer ignore }; "" } catch {|e| $e.msg }
  assert str contains $refused "FINDING_TITLE"
}

def "test the limit is 80 KB and a diff at it fits" [] {
  assert equal $diff_limit 80000 "up to 80 KB passed in run planned-next-simple-9077b16467f5, and 102 KB and above failed"
  let at = "a" | fill --width $diff_limit --character "a"
  assert (diff-fits $at)
  assert not (diff-fits ($at | str substring 1.. | $in + "é")) "the size counts bytes, not characters"
}

# One file's section of a diff, whose added line is BODY.
def section [path: string, body: string] {
  $"diff --git a/($path) b/($path)\nindex 1111111..2222222 100644\n--- a/($path)\n+++ b/($path)\n@@ -1 +1 @@\n-old\n+($body)\n"
}

const generated = [{ path: "looprail/looprail-std.schema.json", source: "s" } { path: "looprail/looprail.schema.json", source: "s" }]

def "test the audit slice holds only the listed files and never a generated one" [] {
  let a = section "nix/a.nu" "a"
  let b = section "nix/b.nu" "b"
  let gen = section "looprail/looprail-std.schema.json" "g"
  let schema = section "looprail/looprail.schema.json" "s"
  let diff = $a + $gen + $b + $schema
  assert equal (diff-sections $diff | get paths) [[nix/a.nu] [looprail/looprail-std.schema.json] [nix/b.nu] [looprail/looprail.schema.json]]
  assert equal (audit-slice $diff [nix/b.nu] 0 $generated) { diff: $b, form: slice }
  assert equal (audit-slice $diff [./nix/b.nu nix/a.nu] 0 $generated) { diff: ($a + $b), form: slice } "sections keep the diff's order"
  assert equal (audit-slice $diff [nix/] 0 $generated) { diff: ($a + $b), form: slice } "a folder holds its files"
  assert equal (audit-slice $diff [looprail/looprail-std.schema.json nix/a.nu] 0 $generated) { diff: $a, form: slice } "a generated file is left out even when listed"
  let renamed = "diff --git a/old.go b/new.go\nsimilarity index 90%\nrename from old.go\nrename to new.go\n"
  assert equal (audit-slice ($renamed + $a) [old.go] 0 $generated | get diff) $renamed "a rename matches its old path"
}

def "test the audit falls back to the whole diff, then to leaving it out" [] {
  let a = section "nix/a.nu" "a"
  let b = section "nix/b.nu" "b"
  let gen = section "looprail/looprail-std.schema.json" "g"
  let diff = $a + $gen + $b
  let whole = $a + $b
  assert equal (audit-slice $diff [] 0 $generated) { diff: $whole, form: whole } "no files listed"
  assert equal (audit-slice $diff [other.go looprail/looprail-std.schema.json] 0 $generated) { diff: $whole, form: whole } "no listed file the diff changes, other than generated ones"


  # OTHERS, the rest of the state, leaves room for the slice of a and b but
  # not for the whole diff, which holds big too.
  let size = {|t| $t | encode utf-8 | bytes length }
  let big = section "nix/big.nu" ("x" | fill --width 4000 --character "x")
  let diff = $a + $big + $b
  let room = $diff_limit - $audit_state_overhead
  let others = $room - (do $size ($a + $b))
  assert equal (audit-slice $diff [nix/a.nu nix/b.nu] $others $generated) { diff: ($a + $b), form: slice } "a slice that fits is sent though the whole diff would not fit"
  let over = audit-slice $diff [nix/big.nu] $others $generated
  assert equal $over.form left_out "a slice over the limit falls back past a whole diff that is bigger still"
  assert equal (audit-slice $diff [] $others $generated | get form) left_out "no files listed, and the whole diff over the limit"
  assert str contains $over.diff "left out"
  assert str contains $over.diff $"(do $size $diff) bytes"
  assert equal (audit-slice $diff [] ($room - (do $size $diff)) $generated | get form) whole "a whole diff at the limit is sent"
  let only_gen = audit-slice $gen [looprail/looprail-std.schema.json] 0 $generated
  assert equal $only_gen.form whole
  assert str contains $only_gen.diff "only generated files"
}

def "test the docs answer at the cutoff is investigated and one below it is not" [] {
  assert (docs-investigate $docs_cutoff)
  assert (docs-investigate 1)
  assert not (docs-investigate ($docs_cutoff - 0.01))
  assert not (docs-investigate 0)
}

def "test decide docs reads stale from the run state" [] {
  let dir = ^mktemp -d -t looprail-decide-test.XXXXXX | str trim
  let state = $dir | path join state.json
  for c in [[stale want]; [0.05 false] [0.1 true] [1 true]] {
    { stale: $c.stale } | to json | save --force $state
    let out = with-env { LOOPRAIL_STATE: $state } { main decide docs } | from json
    assert equal $out { investigate: $c.want } $"stale ($c.stale)"
  }
  rm --recursive $dir
}

def "test decide diff, review-diff and audit-slice read the patch file" [] {
  let dir = ^mktemp -d -t looprail-decide-test.XXXXXX | str trim
  let patch = $dir | path join diff.patch
  "diff --git a/x b/x\n+'quoted' \"line\"\n" | save --raw $patch
  assert equal (main decide diff $patch | from json) { diff: (open --raw $patch), fits: true }
  let review = with-env { LOOPRAIL_CURRENT_RUN_DIR: $dir } { main decide review-diff $patch } | from json
  assert equal $review.diff (open --raw $patch)
  assert ($review.patch | str starts-with $dir) "the copy is in the run folder"
  assert equal (open --raw $review.patch) (open --raw $patch)
  assert str contains (try { with-env { LOOPRAIL_CURRENT_RUN_DIR: "" } { main decide review-diff $patch }; "" } catch {|e| $e.msg }) "LOOPRAIL_CURRENT_RUN_DIR"

  # audit-slice takes the generated files from the checkout's manifest.
  let a = section "nix/a.nu" "a"
  (section "looprail/looprail-std.schema.json" "g") + $a + (section "-dash.go" "d") | save --raw --force $patch
  with-env { FINDING_TITLE: "-t", FINDING_BODY: "-b", AUDIT_TASK: "the task", AUDIT_DECISIONS: "" } {
    assert equal (main decide audit-slice $patch nix/a.nu looprail/looprail-std.schema.json | from json) { audit_diff: $a, audit_confidence: $unanswered_confidence } "the sentinel marks the finding unanswered until the audit's confidence replaces it"
    assert equal (main decide audit-slice $patch "-dash.go" | from json | get audit_diff) (section "-dash.go" "d")
    assert equal (main decide audit-slice $patch | from json | get audit_diff) ($a + (section "-dash.go" "d")) "no files listed: the whole diff without generated files"
    let room = $diff_limit - $audit_state_overhead
    let left = with-env { AUDIT_TASK: ("t" | fill --width $room --character "t") } { main decide audit-slice $patch nix/a.nu } | from json
    assert str contains $left.audit_diff "left out" "the task counts towards the limit"
  }
  "b" | fill --width ($diff_limit + 1) --character "b" | save --raw --force $patch
  let big = main decide diff $patch | from json
  assert not $big.fits
  rm --recursive $dir
}

def main [] {
  let tests = [
    { name: "every category routes as audit_routes says", run: { test every category routes as audit_routes says } }
    { name: "an ignore at the confidence cutoff stands and one below it is optional_fix", run: { test an ignore at the confidence cutoff stands and one below it is optional_fix } }
    { name: "an empty or unknown answer is must_fix whatever its confidence", run: { test an empty or unknown answer is must_fix whatever its confidence } }
    { name: "the three lists partition the findings and keep each category", run: { test the three lists partition the findings and keep each category } }
    { name: "the audit question and audit_routes hold the same categories", run: { test the audit question and audit_routes hold the same categories } }
    { name: "the review sort and unanswered steps gate on the confidence audit-slice gives", run: { test the review sort and unanswered steps gate on the confidence audit-slice gives } }
    { name: "decide audit prints one finding in must_fix, optional_fix or neither", run: { test decide audit prints one finding in must_fix, optional_fix or neither } }
    { name: "the limit is 80 KB and a diff at it fits", run: { test the limit is 80 KB and a diff at it fits } }
    { name: "the audit slice holds only the listed files and never a generated one", run: { test the audit slice holds only the listed files and never a generated one } }
    { name: "the audit falls back to the whole diff, then to leaving it out", run: { test the audit falls back to the whole diff, then to leaving it out } }
    { name: "the docs answer at the cutoff is investigated and one below it is not", run: { test the docs answer at the cutoff is investigated and one below it is not } }
    { name: "decide docs reads stale from the run state", run: { test decide docs reads stale from the run state } }
    { name: "decide diff, review-diff and audit-slice read the patch file", run: { test decide diff, review-diff and audit-slice read the patch file } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
