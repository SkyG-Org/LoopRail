# Regression tests for how `looprail-dev scope` finds the generated files a
# plan names, from nix/dev/generated-files.toml, run by `looprail-dev check
# tooling`.
use std/assert
use scope.nu [generated-files generated-problems manifest_file]

const top = path self | path dirname | path join .. .. .. | path expand

def error-of [run: closure] {
  try { do $run; "" } catch {|e| $e.msg }
}

def "test a path in a generated folder is refused, naming its source" [] {
  let generated = generated-files $top
  for f in ["docs/reference/mcp/README.md" "./docs/LRPS/file.md"] {
    let problems = generated-problems [$f] "task 1" $generated
    assert equal ($problems | length) 1 $"($f) is not refused"
    assert str contains $problems.0 "name the source it is generated from instead"
  }
  assert str contains (generated-problems ["docs/LRPS/file.md"] "task 1" $generated).0 "looprail/internal/spec/"
}

def "test a generated file named by its bare name is refused" [] {
  let generated = generated-files $top
  assert equal (generated-problems ["looprail.schema.json"] "task 1" $generated | length) 1
  assert equal (generated-problems ["looprail.html"] "task 1" $generated | length) 1
}

def "test a hand-written file holding a marked copy is allowed" [] {
  let generated = generated-files $top
  let marked = open ($top | path join $manifest_file) | get marked | get path
  assert ("README.md" in $marked) "README.md is not listed as a marked file"
  assert equal (generated-problems [...$marked "docs/guide/running.md"] "task 1" $generated) []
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
    { name: "a path in a generated folder is refused, naming its source", run: { test a path in a generated folder is refused, naming its source } }
    { name: "a generated file named by its bare name is refused", run: { test a generated file named by its bare name is refused } }
    { name: "a hand-written file holding a marked copy is allowed", run: { test a hand-written file holding a marked copy is allowed } }
    { name: "a missing or broken manifest fails, naming the file", run: { test a missing or broken manifest fails, naming the file } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
