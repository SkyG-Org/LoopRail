# The Python interpreters and checkers shell.nix provides: python3,
# python3.11, ruff and ty. The checks and fixers find them on PATH only, so
# a shell that lacks one fails with a message that says to enter nix develop.

# NAME, when it is on PATH. Fails otherwise.
export def python-tool [name: string] {
  if (which $name | is-empty) {
    error make --unspanned { msg: $"($name) is not on PATH: run this inside nix develop" }
  }
  $name
}
