# The Python interpreters and checkers shell.nix provides.
# A shell entered before that file gained them has none of these names on
# PATH. The checks build the same packages from the flake, once per run.

const bundle = path self | path dirname | path join .. .. packages python-tools-bundle.nix

# Absolute path of NAME, or NAME itself when it is already on PATH.
export def python-tool [name: string] {
  if not (which $name | is-empty) { return $name }
  let bin = (python-tool-bin-dir) | path join $name
  if not ($bin | path exists) {
    error make --unspanned { msg: $"($name) is not on PATH" }
  }
  $bin
}

def cache-dir [] {
  let tmp = $env.TMPDIR? | default ""
  if ($tmp | str trim) != "" { return $tmp }
  let xdg = $env.XDG_CACHE_HOME? | default ""
  if ($xdg | str trim) != "" { return $xdg }
  $env.HOME | path join .cache
}

def python-tool-bin-dir [] {
  let file = (cache-dir) | path join looprail-python-tools-bin
  if ($file | path exists) {
    let dir = open --raw $file | str trim
    if ($dir | path join python3 | path exists) { return $dir }
  }
  mkdir (cache-dir)
  let built = ^nix build --impure --offline --no-link --print-out-paths --file $bundle | complete
  if $built.exit_code != 0 {
    error make --unspanned { msg: $"python tools: ($built.stderr | str trim)" }
  }
  let out = $built.stdout | lines | where {|l| ($l | str trim) != "" } | last | str trim
  let dir = $out | path join bin
  $dir | save --force --raw $file
  $dir
}
