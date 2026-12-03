# Regression tests for the cutoffs of decide.nu, which review.toml and
# docs-sync.toml apply to the Jev decision model's answers, run by
# `looprail-dev check tooling`.
use std/assert
use decide.nu *

def finding [n: int, audit: any, confidence: any] {
  { title: $"F($n)", body: $"Body ($n) with \"quotes\"\nand a newline.", audit: $audit, audit_confidence: $confidence }
}

def "test an ignore at the confidence cutoff stands and one below it is optional_fix" [] {
  let sorted = audit-sort [(finding 1 ignore $confidence_cutoff) (finding 2 ignore ($confidence_cutoff - 0.01))]
  assert equal ($sorted.ignore | get title) [F1]
  assert equal ($sorted.optional_fix | get title) [F2]
  assert equal $sorted.must_fix []
}

def "test must_fix and optional_fix stand whatever their confidence" [] {
  let sorted = audit-sort [(finding 1 must_fix 0.1) (finding 2 optional_fix 0.1) (finding 3 must_fix 0.99)]
  assert equal ($sorted.must_fix | get title) [F1 F3]
  assert equal ($sorted.optional_fix | get title) [F2]
  assert equal ($sorted.must_fix.0 | columns) [title body] "an item holds only title and body"
}

def "test the three lists partition the findings" [] {
  let entries = [
    (finding 1 must_fix 0.9) (finding 2 optional_fix 0.5) (finding 3 ignore 0.95)
    (finding 4 ignore 0.2) (finding 5 null null) { title: F6, body: "No answer." }
  ]
  let sorted = audit-sort $entries
  let all = $sorted.must_fix ++ $sorted.optional_fix ++ $sorted.ignore | get title | sort
  assert equal $all ($entries | get title | sort) "every finding is in exactly one list"
  assert equal ($sorted.optional_fix | get title) [F2 F4 F5 F6] "an entry with no answer is optional_fix"
  assert equal (audit-sort []) { must_fix: [], optional_fix: [], ignore: [] }
}

def "test decide audit prints one finding in must_fix, optional_fix or neither" [] {
  let item = [{ title: "--flag-like title", body: "-b \"quoted\"\nand a newline." }]
  with-env { FINDING_TITLE: $item.0.title, FINDING_BODY: $item.0.body } {
    assert equal (main decide audit --answer must_fix --confidence 0.1 | from json) { must_fix: $item, optional_fix: [] }
    assert equal (main decide audit --answer ignore --confidence 0.9 | from json) { must_fix: [], optional_fix: [] } "an ignore at or above the cutoff is in neither"
    assert equal (main decide audit --answer ignore --confidence 0.5 | from json) { must_fix: [], optional_fix: $item }
    assert equal (main decide audit | from json) { must_fix: [], optional_fix: $item } "a finding with no answer is optional_fix"
  }
  let refused = try { with-env { FINDING_TITLE: "", FINDING_BODY: "b" } { main decide audit --answer ignore }; "" } catch {|e| $e.msg }
  assert str contains $refused "FINDING_TITLE"
}

def "test a diff at the limit fits and one over it is left out of the audit" [] {
  let at = "a" | fill --width $diff_limit --character "a"
  let over = $at + "é"
  assert (diff-fits $at)
  assert not (diff-fits $over)
  assert equal (audit-diff $at) $at
  assert str contains (audit-diff $over) "left out"
  assert str contains (audit-diff $over) $"($diff_limit + 2) bytes" "the size counts bytes, not characters"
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

def "test decide diff and audit-diff read the patch file" [] {
  let dir = ^mktemp -d -t looprail-decide-test.XXXXXX | str trim
  let patch = $dir | path join diff.patch
  "diff --git a/x b/x\n+'quoted' \"line\"\n" | save --raw $patch
  assert equal (main decide diff $patch | from json) { diff: (open --raw $patch), fits: true }
  assert equal (main decide audit-diff $patch | from json) { diff: (open --raw $patch), audit_diff: (open --raw $patch) }
  "b" | fill --width ($diff_limit + 1) --character "b" | save --raw --force $patch
  let big = main decide diff $patch | from json
  assert not $big.fits
  assert str contains (main decide audit-diff $patch | from json | get audit_diff) "left out"
  rm --recursive $dir
}

def main [] {
  let tests = [
    { name: "an ignore at the confidence cutoff stands and one below it is optional_fix", run: { test an ignore at the confidence cutoff stands and one below it is optional_fix } }
    { name: "must_fix and optional_fix stand whatever their confidence", run: { test must_fix and optional_fix stand whatever their confidence } }
    { name: "the three lists partition the findings", run: { test the three lists partition the findings } }
    { name: "decide audit prints one finding in must_fix, optional_fix or neither", run: { test decide audit prints one finding in must_fix, optional_fix or neither } }
    { name: "a diff at the limit fits and one over it is left out of the audit", run: { test a diff at the limit fits and one over it is left out of the audit } }
    { name: "the docs answer at the cutoff is investigated and one below it is not", run: { test the docs answer at the cutoff is investigated and one below it is not } }
    { name: "decide docs reads stale from the run state", run: { test decide docs reads stale from the run state } }
    { name: "decide diff and audit-diff read the patch file", run: { test decide diff and audit-diff read the patch file } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
