# Regression tests for how `looprail-dev scope` finds the generated files a
# plan names, from nix/dev/generated-files.toml, run by `looprail-dev check
# tooling`.
use std/assert
use scope.nu [generated-files generated-problems manifest_file]

const top = path self | path dirname | path join .. .. .. | path expand

def error-of [run: closure] {
  try { do $run; "" } catch {|e| $e.msg }
}

def "test a generated file is refused, naming its source" [] {
  let generated = generated-files $top
  for f in ["looprail/looprail.schema.json" "./looprail/looprail-std.schema.json"] {
    let problems = generated-problems [$f] "task 1" $generated
    assert equal ($problems | length) 1 $"($f) is not refused"
    assert str contains $problems.0 "name the source it is generated from instead"
  }
  assert str contains (generated-problems ["looprail/looprail.schema.json"] "task 1" $generated).0 "looprail/internal/spec/"
}

def "test a path in a generated folder is refused" [] {
  let generated = [{ path: "docs/gen/", source: "the source" }]
  for f in ["docs/gen/a.md" "./docs/gen/sub/b.md"] {
    assert equal (generated-problems [$f] "task 1" $generated | length) 1 $"($f) is not refused"
  }
  assert equal (generated-problems ["docs/general.md"] "task 1" $generated) [] "a file beside the folder is not in it"
}

def "test a generated file named by its bare name is refused" [] {
  let generated = generated-files $top
  assert equal (generated-problems ["looprail.schema.json"] "task 1" $generated | length) 1
  assert equal (generated-problems ["looprail-std.schema.json"] "task 1" $generated | length) 1
}

def "test protocol.py is refused, naming the schema and the emitter" [] {
  let generated = generated-files $top
  let problems = generated-problems ["python/src/looprail/protocol.py"] "task 1" $generated
  assert equal ($problems | length) 1
  assert str contains $problems.0 "looprail/looprail-std.schema.json, read by looprail/internal/docgen/python/"
}

def "test a hand-written file is allowed" [] {
  let generated = generated-files $top
  assert equal (generated-problems ["README.md" "site/mds/running.md" "docs/examples/tidy/tidy.toml"] "task 1" $generated) []
  # The guide pages and the proposals are hand-written, and the spec and
  # reference pages are built from the code and committed nowhere.
  assert equal (generated-problems ["site/mds/" "looprail/lrp/" "looprail/lrp/proposals/0000-spec-proposals.md"] "task 1" $generated) []
}

def "test a missing or broken manifest fails, naming the file" [] {
  let dir = ^mktemp -d -t looprail-scope-test.XXXXXX | str trim
  assert str contains (error-of { generated-files $dir }) $"($manifest_file) is missing"
  mkdir ($dir | path join nix dev)
  "[[generated]]\npath = \"docs/x.md\"\n" | save ($dir | path join $manifest_file)
  assert str contains (error-of { generated-files $dir }) "each with a path and a source"
  rm --recursive --force $dir
}

def main [] {
  let tests = [
    { name: "a generated file is refused, naming its source", run: { test a generated file is refused, naming its source } }
    { name: "a path in a generated folder is refused", run: { test a path in a generated folder is refused } }
    { name: "a generated file named by its bare name is refused", run: { test a generated file named by its bare name is refused } }
    { name: "protocol.py is refused, naming the schema and the emitter", run: { test protocol.py is refused, naming the schema and the emitter } }
    { name: "a hand-written file is allowed", run: { test a hand-written file is allowed } }
    { name: "a missing or broken manifest fails, naming the file", run: { test a missing or broken manifest fails, naming the file } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
