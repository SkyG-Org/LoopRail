# Formatting, vet and staticcheck, for people at work in the checkout.
use shared.nu *
use autofix.nu [fixers]

# The auto-fix registry's formatter of NAME as a lint step.
def formatter [name: string] {
  let fixer = fixers | get $name
  { name: $name, run: { do $fixer.run (root) } }
}

def go-lint-steps [] {
  [
    (formatter go-format)
    { name: "go vet", run: { cd (go-dir); ^go vet ./... } }
    { name: "staticcheck", run: { cd (go-dir); ^staticcheck ./... } }
  ]
}

def nix-lint-steps [] { [(formatter nix-format)] }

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

# Fix and check formatting, vet and staticcheck. TARGET is go, nix or all.
#
# The formatters are the auto-fix registry's go-format and nix-format, which
# rewrite files in place. go vet and staticcheck have no fixer, so they only
# report. The looprails run `looprail-dev auto-fix` instead, and the vet and
# staticcheck checks.
export def "main lint" [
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
