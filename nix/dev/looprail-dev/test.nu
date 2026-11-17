# Go tests, including the ones a change reaches.
use common.nu *

# A change to one of these runs every test.
const changes_everything = ["looprail/go.mod" "looprail/go.sum" "flake.nix" "flake.lock"]

# Repo files that a package's tests read, besides the package that owns them.
# A key ending in / covers everything below it.
const read_by_tests = {
  ".agents/looprails/": ["looprail" "looprail/internal/spec" "looprail/internal/engine"]
  "docs/looprail-install.md": ["looprail/internal/guidedoc"]
  "assets/looprails.jpg": ["looprail/internal/guidedoc"]
}

# The Go packages whose tests the branch's changes reach, as import paths. When
# it can't be sure, it is ./... .
def affected-packages [] {
  let top = root
  let base = merge-base $top
  let files = if $base == null { null } else { changed-files $top $base }
  if $files == null or ($files | any {|f| $f in $changes_everything }) { return ["./..."] }
  cd (go-dir)
  let module = ^go list -m | str trim
  let pkgs = ^go list -f '{{.ImportPath}} {{.Dir}} {{join .Deps ","}}' ./... | lines | each {|l|
    let f = $l | split row " "
    { path: $f.0, dir: ($f.1 | path relative-to $top), deps: ($f.2? | default "" | split row "," | where {|d| $d != "" }) }
  }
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

# Run tests. MODE is unit, affected, race or all.
#
#   unit      go test ./... from looprail/
#   affected  go test of the packages the branch's changes reach
#   race      go test -race of the affected packages
#   all       go test ./... with -count=1, so nothing comes from the cache
#             (--failure-file also saves a failure's output to .tmp/tests.failure)
export def "main test" [
  mode: string = "unit"
  --run (-r): string # go test -run pattern
  --count (-n): int # go test -count
  --verbose (-v)
  --failure-file # all mode: on failure also write the output to .tmp/tests.failure, which a pass removes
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
      let race = if $mode == "race" { ["-race"] } else { [] }
      ^go test ...$race ...$extra ...$sel
    }
    "all" => {
      let sel = if ($pkgs | is-empty) { ["./..."] } else { $pkgs }
      if not $failure_file {
        ^go test -count=1 ...$extra ...$sel
        return
      }
      let file = root | path join .tmp tests.failure
      mkdir ($file | path dirname)
      let result = ^go test -count=1 ...$extra ...$sel | complete
      print --no-newline $result.stdout
      print --stderr --no-newline $result.stderr
      if $result.exit_code == 0 {
        rm --force $file
      } else {
        $"tests: go test -count=1 ($sel | str join ' ') failed\n($result.stdout)($result.stderr)" | save --raw --force $file
        exit 1
      }
    }
    _ => { error make --unspanned { msg: $"unknown test mode '($mode)': use unit, affected, race or all" } }
  }
}

