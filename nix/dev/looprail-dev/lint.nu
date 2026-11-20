# Formatting, vet and staticcheck.
use shared.nu *

def go-lint-steps [] {
  [
    { name: "gofmt -w", run: { cd (go-dir); ^gofmt -w . } }
    { name: "go vet", run: { cd (go-dir); ^go vet ./... } }
    { name: "staticcheck", run: { cd (go-dir); ^staticcheck ./... } }
  ]
}

def nix-lint-steps [] {
  [
    {
      name: "nixpkgs-fmt"
      run: {
        cd (root)
        let files = nix-files (root)
        # With no file, nixpkgs-fmt formats stdin, so it never gets an empty
        # list and its stdin is always empty.
        if ($files | is-not-empty) { null | ^nixpkgs-fmt ...$files }
      }
    }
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

# Fix and check formatting, vet and staticcheck. TARGET is go, nix or all.
#
# Formatters rewrite files in place. staticcheck and go vet have no fixer, so
# they only report.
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

