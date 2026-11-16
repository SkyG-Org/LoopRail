
# looprail-dev: the repo's lint, test and codegen commands in one place.
# Run it from anywhere in the repo, inside `nix develop`.

def root [] { ^git rev-parse --show-toplevel | str trim }

def go-dir [] { root | path join looprail }

# Runs each named step, keeps going after a failure and fails at the end.
def run-steps [steps: list<record<name: string, run: closure>>] {
  let failed = $steps | each {|s|
    print $"(ansi cyan_bold)==> ($s.name)(ansi reset)"
    try { do $s.run; null } catch {|e| print $"(ansi red)($s.name) failed: ($e.msg)(ansi reset)"; $s.name }
  } | compact
  if ($failed | is-not-empty) {
    error make --unspanned { msg: $"failed: ($failed | str join ', ')" }
  }
  print $"(ansi green_bold)ok(ansi reset)"
}

def go-lint-steps [] {
  [
    { name: "gofmt -w", run: { cd (go-dir); ^gofmt -w . } }
    { name: "go vet", run: { cd (go-dir); ^go vet ./... } }
    { name: "staticcheck", run: { cd (go-dir); ^staticcheck ./... } }
  ]
}

def nix-lint-steps [] {
  [
    { name: "nixpkgs-fmt", run: { cd (root); ^nixpkgs-fmt ...(glob **/*.nix | where {|p| $p !~ '/(vendor|\.git|\.direnv|\.worktrees)/' }) } }
  ]
}

def lint-steps [target: string] {
  match $target {
    "go" => (go-lint-steps)
    "nix" => (nix-lint-steps)
    "all" => ((go-lint-steps) ++ (nix-lint-steps))
    _ => (error make --unspanned { msg: $"unknown lint target '($target)': use go, nix or all" })
  }
}

def lint-pattern [target: string] {
  match $target {
    "go" => '\.go$|^looprail/go\.(mod|sum)$'
    "nix" => '\.nix$'
    _ => '\.go$|^looprail/go\.(mod|sum)$|\.nix$'
  }
}

# Dev tooling for the LoopRail repo.
def main [] {
  help main
}

# Run a read-only named check, or all checks. See docs/checks.md for coverage.
def "main check" [
  name: string = "all"
  --staged # check an isolated export of the Git index
] {
  let flags = if $staged { ["--staged"] } else { [] }
  ^python3 -B (root | path join nix dev check.py) $name ...$flags
}

# Fix and check formatting, vet and staticcheck. TARGET is go, nix or all.
#
# Formatters rewrite files in place. staticcheck and go vet have no fixer, so
# they only report.
def "main lint" [
  target: string = "all" # go, nix or all
  --watch (-w) # rerun on every change
] {
  let steps = lint-steps $target
  if not $watch {
    return (run-steps $steps)
  }
  try { run-steps $steps }
  print $"(ansi default_dimmed)watching ($target), ctrl-c to stop(ansi reset)"
  cd (root)
  let pattern = lint-pattern $target
  let top = root
  watch . --debounce 500ms {|op, path, _|
    let rel = $path | path relative-to $top
    if $op in ["Write" "Create"] and ($rel =~ $pattern) and ($rel !~ '^(\.git|\.direnv|\.worktrees|result)/|/vendor/') {
      print $"(ansi default_dimmed)changed: ($rel)(ansi reset)"
      try { run-steps $steps }
    }
  }
}

# A change to one of these runs every test.
const changes_everything = ["looprail/go.mod" "looprail/go.sum" "flake.nix" "flake.lock"]

# Repo files that a package's tests read, besides the package that owns them.
# A key ending in / covers everything below it.
const read_by_tests = {
  ".agents/looprails/": ["looprail" "looprail/internal/spec"]
  "docs/looprail-install.md": ["looprail/internal/guidedoc"]
  "assets/looprails.jpg": ["looprail/internal/guidedoc"]
}

# The files the branch changes from origin/main, with the uncommitted and
# untracked ones, relative to the repo root. Null when there is no origin/main
# to compare with.
def changed-files [] {
  let top = root
  let base = try { ^git -C $top merge-base origin/main HEAD | str trim } catch { "" }
  if ($base | is-empty) { return null }
  let committed = ^git -C $top diff --name-only $base | lines
  let untracked = ^git -C $top ls-files --others --exclude-standard | lines
  $committed ++ $untracked | uniq
}

# The Go packages whose tests the branch's changes reach, as import paths. When
# it can't be sure, it is ./... .
def affected-packages [] {
  let files = changed-files
  if $files == null or ($files | any {|f| $f in $changes_everything }) { return ["./..."] }
  cd (go-dir)
  let module = ^go list -m | str trim
  let top = root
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
def "main test" [
  mode: string = "unit"
  --run (-r): string # go test -run pattern
  --count (-n): int # go test -count
  --verbose (-v)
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
      ^go test -count=1 ...$extra ...$sel
    }
    _ => { error make --unspanned { msg: $"unknown test mode '($mode)': use unit, affected, race or all" } }
  }
}

# Regenerate generated files. WHAT is spec, pages or all.
#
#   spec   SPEC.md, looprail.schema.json, PROTOCOL.md and MCP.md in looprail/
#   pages  docs/looprail.html, the one page with the install guide and the three generated files
def "main gen" [
  what: string = "all"
  --check # fail if generating changes any file
] {
  let steps = [
    { name: "spec", run: { cd (go-dir); ^go run ./internal/spec/gen } }
    { name: "pages", run: { cd (go-dir); ^go run ./internal/spec/gen -pages } }
  ]
  let chosen = match $what {
    "all" => ($steps | where name != "pages")
    "spec" | "pages" => ($steps | where name == $what)
    _ => (error make --unspanned { msg: $"unknown generator '($what)': use spec, pages or all" })
  }
  let before = if $check { ^git -C (root) diff | hash sha256 } else { null }
  run-steps $chosen
  if $check and ((^git -C (root) diff | hash sha256) != $before) {
    error make --unspanned { msg: "generated files are out of date: run `looprail-dev gen` and commit the result" }
  }
}

# Builds looprail from the checkout into .direnv/bin. Go's build cache makes an unchanged build quick.
def lr-bin [] {
  let bin = root | path join ".direnv" "bin" "looprail"
  mkdir ($bin | path dirname)
  ^go build -C (go-dir) -o $bin .
  $bin
}

# Build looprail from the code in this checkout, then run it with ARGS.
#
# It builds every time, so it always runs the code you have. The binary is kept
# in .direnv/bin, and it runs in your current directory.
# Flags for looprail go through as they are: looprail-dev run run --std tidy.toml
def --wrapped "main run" [
  ...args: string # passed to looprail
] {
  let bin = lr-bin
  ^$bin ...$args
}

# Run a dummy looprail from looprail/testdata/demo in web mode, with looprail
# built from this checkout, to try the live page. NAME is home or parallel.
#
#   home      a smart-home pipeline: an agent gate with haiku splits "can we turn
#             the lights on in the kitchen?" into intent, action and device, a
#             shell step checks the device against the house's list, and a shell
#             step prints the Home Assistant call (1 haiku turn)
#   parallel  a haiku agent splits one request into six sub-asks, each runs
#             through two agent steps and a shell gate at once, and one gate
#             fails on purpose so a person has to answer (13 haiku turns)
#
# Both need claude-agent-acp. The run folder is a fresh temporary directory.
def "main demo" [
  name: string = "home" # home or parallel
] {
  let file = match $name {
    "home" => "demo.toml"
    "parallel" => "parallel.toml"
    _ => { error make --unspanned { msg: $"unknown demo ($name): use home or parallel" } }
  }
  let bin = lr-bin
  let dir = ^mktemp -d -t looprail-demo.XXXXXX | str trim
  cd (go-dir | path join testdata demo)
  ^$bin run --web --dir $dir $file
}
