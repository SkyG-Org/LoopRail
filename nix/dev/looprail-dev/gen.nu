# Generated contracts and pages.
use shared.nu *

# What a generator can change in the checkout at TOP: the edits of tracked
# files, every file added, removed or untracked, and what the untracked ones
# hold, so --check sees a page it writes or removes that Git does not track.
export def tree-state [top: path] {
  let untracked = git-files $top ls-files --others --exclude-standard
    | each {|f| $"($f) (open --raw ($top | path join $f) | hash sha256)" }
  [(^git -C $top diff) (^git -C $top status --porcelain --untracked-files=all) ...$untracked]
    | str join "\n" | hash sha256
}

def watch-pages [steps: list] {
  let top = root
  let sources = go-packages $top page_sources
  print "Watching page sources. Press Ctrl-C to stop."
  # Subscribe before the first build so edits made during it are queued.
  watch $top --debounce 500ms
  | where {|event|
    [$event.path $event.new_path] | compact | any {|path|
      if $path == "" { return false }
      let rel = $path | path relative-to $top
      $sources | any {|src| $rel == $src or ($rel | str starts-with $"($src)/") }
    }
  }
  | prepend {operation: "Initial"}
  | each { try { run-steps $steps } }
  | ignore
}

# The steps that run the generator with FLAGS, after go generate, which
# writes the compiled TypeScript of the pages it builds.
def generator-steps [name: string, ...flags: string] {
  let generator = go-packages (root) generator
  [
    { name: "go generate", run: { go-generate (root) } }
    { name: $name, run: { cd (go-dir); ^go run $generator ...$flags } }
  ]
}

# Runs STEPS, and with CHECK fails when they changed the checkout.
def run-generate [steps: list, check: bool] {
  let before = if $check { tree-state (root) } else { null }
  run-steps $steps
  if $check and ((tree-state (root)) != $before) {
    error make --unspanned { msg: "generated files are out of date: run `looprail-dev gen` and commit the result" }
  }
}

# Regenerate every file of nix/dev/generated-files.toml, which lists each with
# its source. `gen pages` writes only docs/looprail.html.
export def "main gen" [
  --check # fail if generating changes any file
] {
  run-generate (generator-steps "generate") $check
}

# Build the website from site/ into site/out/, which Git ignores.
export def "main gen site" [
  --version: string # a release's YYYY.M.D; with none, a dev build
] {
  let sitegen = go-packages (root) site_generator
  let flags = if $version == null { [] } else { [--version $version] }
  run-steps [
    { name: "go generate", run: { go-generate (root) } }
    { name: "site", run: { cd (go-dir); ^go run $sitegen ...$flags } }
  ]
}

# Regenerate only docs/looprail.html, which Git ignores.
export def "main gen pages" [
  --watch (-w) # regenerate the page when a source changes
  --check # fail if generating changes any file
] {
  let steps = generator-steps "pages" "--pages"
  if $watch {
    if $check {
      error make --unspanned { msg: "--watch cannot be combined with --check" }
    }
    return (watch-pages $steps)
  }
  run-generate $steps $check
}
