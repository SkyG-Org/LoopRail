# Generated contracts and pages.
use common.nu *

# Regenerate generated files. WHAT is spec, pages or all.
#
#   spec   SPEC.md, looprail.schema.json, PROTOCOL.md and MCP.md in looprail/
#   pages  docs/looprail.html, the one page with the install guide and the three generated files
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
  let before = if $check { ^git -C (root) diff | hash sha256 } else { null }
  run-steps $chosen
  if $check and ((^git -C (root) diff | hash sha256) != $before) {
    error make --unspanned { msg: "generated files are out of date: run `looprail-dev gen` and commit the result" }
  }
}

