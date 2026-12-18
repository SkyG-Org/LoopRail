# The Python interpreters and checkers shell.nix provides.
# A shell entered before that file gained them has none of these names on
# PATH. The checks then build the same packages from the flake. Nothing is
# cached outside the Nix store, so no file another user can write picks the
# binaries.

const bundle = path self | path dirname | path join .. .. packages python-tools-bundle.nix

# Absolute path of NAME, or NAME itself when it is already on PATH.
export def python-tool [name: string] {
  if not (which $name | is-empty) { return $name }
  let bin = (python-tool-bin-dir) | path join $name
  if not ($bin | path exists) {
    error make --unspanned { msg: $"($name) is not on PATH, and the Python tools bundle has none" }
  }
  $bin
}

def python-tool-bin-dir [] {
  let built = ^nix build --impure --offline --no-link --print-out-paths --file $bundle | complete
  if $built.exit_code != 0 {
    error make --unspanned { msg: $"python tools: ($built.stderr | str trim)" }
  }
  let out = $built.stdout | lines | where {|l| ($l | str trim) != "" } | last | str trim
  if not ($out | str starts-with "/nix/store/") {
    error make --unspanned { msg: $"python tools: ($out) is not in the Nix store" }
  }
  $out | path join bin
}
