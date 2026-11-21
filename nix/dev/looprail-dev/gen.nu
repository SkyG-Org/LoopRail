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

# Regenerate generated files. WHAT is spec, pages or all.
#
#   spec   the pages of docs/spec, looprail.schema.json, PROTOCOL.md and MCP.md in looprail/, the tables of docs/telemetry.md, and docs/looprail.html
#   pages  only docs/looprail.html, the one page with the install guide, the spec and the other generated files
export def "main gen" [
  what: string = "all"
  --check # fail if generating changes any file
] {
  let generator = go-packages (root) generator
  let steps = [
    { name: "spec", run: { cd (go-dir); ^go run $generator } }
    { name: "pages", run: { cd (go-dir); ^go run $generator -pages } }
  ]
  let chosen = match $what {
    "all" => ($steps | where name != "pages")
    "spec" | "pages" => ($steps | where name == $what)
    _ => (error make --unspanned { msg: $"unknown generator '($what)': use spec, pages or all" })
  }
  let before = if $check { tree-state (root) } else { null }
  run-steps $chosen
  if $check and ((tree-state (root)) != $before) {
    error make --unspanned { msg: "generated files are out of date: run `looprail-dev gen` and commit the result" }
  }
}

