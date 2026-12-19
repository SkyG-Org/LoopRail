# Auto-fixes: commands that rewrite files so a check passes, with no agent.
# One registry backs listing and running them, as check.nu's does for checks.
use shared.nu *
use gen.nu ["main gen"]
use python-tools.nu [python-tool]

# Every fixer, in the order its group runs them. Each holds what it runs, in
# the checkout at the path it is given; the group it belongs to; and the check
# that verifies it, which fails next when the fixer could not fix. A group is
# the fixers that read or write the same files: the groups run at the same
# time, the fixers of one group one after another. In the go group, tidy and
# generated read the Go files go-format rewrites, and generated the go.mod
# tidy rewrites. Tombi can rewrite pyproject.toml, so it runs before the
# Python fixers. Those run before generated, which writes protocol.py and
# looprail_model.py. Only what rewrites files belongs here, never what only
# reports.
const python_generated = [python/src/looprail/protocol.py python/src/looprail/looprail_model.py]

def python-handwritten [top: path] {
  [python nix/dev]
  | each {|d| glob ($top | path join $d "**" "*.py") }
  | flatten
  | where {|p| ($p | path type) == file and not ($python_generated | any {|g| $p | str ends-with $g }) }
  | sort
}

export def fixers [] {
  {
    go-format: { group: go, check: go-format, run: {|top| cd ($top | path join looprail); ^gofmt -w . } }
    tidy: { group: go, check: tidy, run: {|top| cd ($top | path join looprail); ^go mod tidy } }
    toml-format: { group: go, check: toml-format, run: {|top| cd $top; ^tombi format --offline } }
    python-lint: {
      group: go
      check: python-lint
      run: {|top|
        cd ($top | path join python)
        let files = python-handwritten $top
        let bin = python-tool ruff
        # With no file, ruff reads stdin. The generated module is not here.
        # Inside python/, the config's src keeps looprail first-party.
        if ($files | is-not-empty) { ^$bin check --fix --no-cache --config pyproject.toml ...$files }
      }
    }
    python-format: {
      group: go
      check: python-format
      run: {|top|
        cd ($top | path join python)
        let files = python-handwritten $top
        let bin = python-tool ruff
        if ($files | is-not-empty) { ^$bin format --no-cache --config pyproject.toml ...$files }
      }
    }
    generated: { group: go, check: generated, run: {|top| cd $top; main gen } }
    nix-format: {
      group: nix
      check: nix-format
      run: {|top|
        cd $top
        let files = nix-files $top
        # With no file, nixpkgs-fmt formats stdin, so it never gets an empty
        # list and its stdin is always empty.
        if ($files | is-not-empty) { null | ^nixpkgs-fmt ...$files }
      }
    }
  }
}

# The groups, in the order their first fixer is registered.
export def fixer-groups [registry: record] {
  $registry | values | get group | uniq
}

# The names of the fixers TARGET names: every fixer for all, a group's in
# registry order, or the one fixer of that name.
export def fixers-of [registry: record, target: string] {
  if $target == "all" { return ($registry | columns) }
  if $target in (fixer-groups $registry) {
    return ($registry | transpose name fixer | where {|f| $f.fixer.group == $target } | get name)
  }
  if $target in ($registry | columns) { return [$target] }
  let known = [all ...(fixer-groups $registry) ...($registry | columns)] | str join ", "
  error make --unspanned { msg: $"unknown auto-fix '($target)': use list, ($known)" }
}

# Runs the fixers NAMES in order in TOP. A fixer that fails prints its error
# and the next one still runs: the check that verifies it fails next. Returns
# the names of the fixers that failed.
export def run-fixers [top: path, names: list<string>, --registry: record] {
  let registry = $registry | default (fixers)
  $names | each {|name|
    let fixer = $registry | get $name
    print $"(ansi cyan_bold)==> ($name)(ansi reset)"
    try { do $fixer.run $top; null } catch {|e|
      print --stderr $"(ansi red)($name) failed: ($e.msg); the ($fixer.check) check will report it(ansi reset)"
      $name
    }
  } | compact
}

# What `auto-fix` takes as its target: list, all, a group or a fixer's name.
# Its completions list them.
export def fix-words [] {
  let registry = fixers
  [list all ...(fixer-groups $registry) ...($registry | columns)]
}

# Run the auto-fixes: list, a group, one fixer, or all.
#
# list prints {"groups": [{"name": ...}]}, for a looprail's for_each. A group
# runs its fixers one after another, in registry order; all runs every group
# in turn. A fixer only rewrites files, and one that fails, such as gofmt on Go
# that does not parse, prints its error without stopping the others or
# failing the command: the check that verifies it fails next.
export def "main auto-fix" [
  target: string@fix-words = "all" # list, all, a group (go, nix) or a fixer's name
] {
  let registry = fixers
  if $target == "list" {
    return ({ groups: (fixer-groups $registry | each {|g| { name: $g } }) } | to json --raw)
  }
  let names = fixers-of $registry $target
  let failed = run-fixers (root) $names --registry $registry
  if ($failed | is-not-empty) {
    print --stderr $"(ansi yellow)Could not fix: ($failed | str join ', ')(ansi reset)"
  }
}
