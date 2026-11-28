# Go tests, including the ones a change reaches.
use shared.nu *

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

# Run tests. MODE is unit, affected, race or all.
#
#   unit      go test ./... from looprail/
#   affected  go test of the packages the branch's changes reach
#   race      go test -race of the affected packages
#   all       go test ./... with -count=1, so nothing comes from the cache
#             (--state, in a step of the implement or verify looprail, sets
#             the run state's test_failure to [{"name": "tests", "report":
#             <the output>}] when go test fails, and to [] when it passes,
#             and exits 0, since a step that fails applies no change to the
#             state)
export def "main test" [
  mode: string = "unit"
  --run (-r): string # go test -run pattern
  --count (-n): int # go test -count
  --verbose (-v)
  --state # all mode: record a failure in the run state's test_failure and exit 0
  ...pkgs: string # go packages instead of the mode's own selection
] {
  let extra = [
    ...(if $run != null { ["-run" $run] } else { [] })
    ...(if $count != null { [$"-count=($count)"] } else { [] })
    ...(if $verbose { ["-v"] } else { [] })
  ]
  cd (go-dir)
  match $mode {
    "unit" => {
      let sel = if ($pkgs | is-empty) { ["./..."] } else { $pkgs }
      ^go test ...$extra ...$sel
    }
    "affected" | "race" => {
      let sel = if ($pkgs | is-empty) { affected-packages } else { $pkgs }
      if ($sel | is-empty) { print "No packages to test."; return }
      print ($sel | str join "\n")
      if $mode == "race" {
        let gorace = [($env.GORACE? | default "") "atexit_sleep_ms=0"] | where {|o| $o != "" } | str join " "
        with-env { GORACE: $gorace } { ^go test -race ...$extra ...$sel }
      } else {
        ^go test ...$extra ...$sel
      }
    }
    "all" => {
      let sel = if ($pkgs | is-empty) { ["./..."] } else { $pkgs }
      if not $state {
        ^go test -count=1 ...$extra ...$sel
        return
      }
      let result = ^go test -count=1 ...$extra ...$sel | complete
      print --no-newline $result.stdout
      print --stderr --no-newline $result.stderr
      let failure = if $result.exit_code == 0 { [] } else {
        [{ name: tests, report: $"tests: go test -count=1 ($sel | str join ' ') failed\n($result.stdout)($result.stderr)" }]
      }
      state-set test_failure $failure
    }
    _ => { error make --unspanned { msg: $"unknown test mode '($mode)': use unit, affected, race or all" } }
  }
}

