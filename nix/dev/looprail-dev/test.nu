# Go tests, including the ones a change reaches.
use shared.nu *
use looprail_state_handlers.nu *

# A change to one of these runs every test.
const changes_everything = ["looprail/go.mod" "looprail/go.sum" "flake.nix" "flake.lock"]

# The Go packages whose tests the changed FILES reach, as import paths, or
# ./... when FILES is null (no merge base) or holds a file that changes
# everything. PKGS is [{path, dir, deps}], with dir relative to the repo root;
# READ_BY_TESTS maps a file, or a folder ending in /, to the package folders
# whose tests read it; MODULE is the Go module path.
export def affected-selection [files: any, pkgs: list, read_by_tests: record, module: string] {
  if $files == null or ($files | any {|f| $f in $changes_everything }) { return ["./..."] }
  let owners = $files | each {|f|
    let readers = $read_by_tests | transpose key dirs | where {|r|
      if ($r.key | str ends-with "/") { $f | str starts-with $r.key } else { $f == $r.key }
    } | get dirs | flatten
    let owner = $pkgs | where {|p| $f == $p.dir or ($f | str starts-with $"($p.dir)/") } | sort-by {|p| $p.dir | str length } | last
    $readers ++ (if $owner == null { [] } else { [$owner.dir] })
  } | flatten | uniq | each {|d| if $d == "looprail" { $module } else { $"($module)/($d | str replace 'looprail/' '')" } }
  if ($owners | is-empty) { return [] }
  $pkgs | where {|p| $p.path in $owners or ($p.deps | any {|d| $d in $owners }) } | get path
}

# The Go packages whose tests the branch's changes reach, as import paths. When
# it can't be sure, it is ./... .
def affected-packages [] {
  let top = root
  let base = merge-base $top
  let files = if $base == null { null } else { changed-files $top $base }
  if $files == null or ($files | any {|f| $f in $changes_everything }) { return ["./..."] }
  let read_by_tests = go-packages $top read_by_tests
  cd (go-dir)
  let module = ^go list -m | str trim
  let pkgs = ^go list -f '{{.ImportPath}} {{.Dir}} {{join .Deps ","}}' ./... | lines | each {|l|
    let f = $l | split row " "
    { path: $f.0, dir: ($f.1 | path relative-to $top), deps: ($f.2? | default "" | split row "," | where {|d| $d != "" }) }
  }
  affected-selection $files $pkgs $read_by_tests $module
}

# Go emits events for every subtest and every repetition of a test. Keep those
# diagnostics together under the top-level test that ran them.
def test-results [events: list, stderr: string, exit_code: int] {
  let builds = $events | where {|e| $e.Action == "build-output" } | group-by ImportPath
  let packages = $events | where {|e| $e.Package? != null } | group-by Package
  mut results = []
  for package in ($packages | transpose name events) {
    let tests = $package.events | where {|e| $e.Test? != null } | group-by {|e| $e.Test | split row "/" | first }
    mut test_failed = false
    for test in ($tests | transpose name events) {
      let actions = $test.events | where Test == $test.name | get Action
      let status = if "fail" in $actions { "failed" } else if "pass" in $actions { "passed" } else if "skip" in $actions { "skipped" } else { "failed" }
      let report = if $status == "passed" { "" } else { $test.events | get --optional Output | compact | str join }
      $results = ($results | append { name: $"($package.name).($test.name)", status: $status, report: $report })
      if $status == "failed" { $test_failed = true }
    }
    let package_events = $package.events | where {|e| $e.Test? == null }
    let failures = $package_events | where Action == fail
    if ($failures | is-not-empty) and not $test_failed {
      let build = $failures | first | get --optional FailedBuild
      let build_output = if $build != null { $builds | get --optional ([$build] | into cell-path) | default [] } else { [] }
      let report = $build_output ++ $package_events | get --optional Output | compact | str join
      $results = ($results | append { name: $package.name, status: failed, report: $report })
    }
  }
  if $exit_code != 0 and ($results | where status == failed | is-empty) {
    $results = ($results | append { name: "go test", status: failed, report: $stderr })
  }
  $results
}

# What go test prints, from its events: without -v, no output of a test that
# did not fail.
def plain-output [events: list, failed: list, verbose: bool] {
  $events
  | where {|e| $verbose or $e.Test? == null or $"($e.Package).($e.Test | split row '/' | first)" in $failed }
  | get --optional Output | compact | str join
}

def json-tests [args: list, filtered: bool, verbose: bool, json: bool, state: bool] {
  let run = ^go test -json ...$args | complete
  print --stderr --no-newline $run.stderr
  let events = $run.stdout | lines | each {|line| $line | from json }
  let tests = test-results $events $run.stderr $run.exit_code
  let failed = $tests | where status == failed
  if $json {
    if $verbose { print --stderr --no-newline ($events | get --optional Output | compact | str join) }
    let output = if $filtered and ($tests | length) == 1 { $tests | first } else { { tests: $tests } }
    print ($output | to json --raw)
  } else {
    print --no-newline (plain-output $events ($failed | get --optional name | default []) $verbose)
  }
  if $state {
    for result in $failed { lr-append-state failures ($result | to json --raw) }
    return
  }
  if $run.exit_code != 0 { exit $run.exit_code }
}

# Run tests. MODE is unit, affected, race or all.
#
#   unit      go test ./... from looprail/
#   affected  go test of the packages the branch's changes reach
#   race      go test -race of the affected packages
#   all       go test ./... with -count=1, so nothing comes from the cache
export def "main test" [
  mode: string@[unit affected race all] = "unit"
  --run (-r): string # go test -run pattern
  --count (-n): int # go test -count
  --verbose (-v)
  --json # write the test results as JSON on stdout
  --state # append the failed results to a looprail's failures state and exit 0
  ...pkgs: string # go packages instead of the mode's own selection
] {
  let extra = [
    ...(if $run != null { ["-run" $run] } else { [] })
    ...(if $count != null { [$"-count=($count)"] } else { [] })
    ...(if $verbose { ["-v"] } else { [] })
  ]
  cd (go-dir)
  let affected = $mode in [affected race]
  let flags = match $mode {
    "unit" | "affected" => { [] }
    "race" => { ["-race"] }
    "all" => { ["-count=1"] }
    _ => { error make --unspanned { msg: $"unknown test mode '($mode)': use unit, affected, race or all" } }
  }
  let sel = if ($pkgs | is-not-empty) { $pkgs } else if $affected { affected-packages } else { ["./..."] }
  if ($sel | is-empty) {
    print --stderr=$json "No packages to test."
    if $json { print ({ tests: [] } | to json --raw) }
    return
  }
  if $affected { print --stderr=$json ($sel | str join "\n") }
  # go test needs the pages' compiled TypeScript. Its output goes to stderr,
  # so --json keeps stdout to the results.
  let generate = ^go generate ./... | complete
  print --stderr --no-newline ($generate.stdout + $generate.stderr)
  if $generate.exit_code != 0 {
    let failed = { name: "go generate", status: failed, report: ($generate.stdout + $generate.stderr) }
    if $state { lr-append-state failures ($failed | to json --raw); return }
    if $json { print ({ tests: [$failed] } | to json --raw) }
    exit $generate.exit_code
  }
  let args = $flags ++ $extra ++ $sel
  let gorace = if $mode == "race" { [($env.GORACE? | default "") "atexit_sleep_ms=0"] | where {|o| $o != "" } | str join " " } else { $env.GORACE? | default "" }
  with-env { GORACE: $gorace } {
    if $json or $state { json-tests $args ($run != null) $verbose $json $state } else { ^go test ...$args }
  }
}
