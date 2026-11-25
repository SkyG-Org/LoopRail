# The code atlas: code-atlas.toml maps the codebase per language in its run's
# state, and these commands list the languages to map and turn the state into
# one self-contained HTML page.
use shared.nu [root git-files]

# The page the report fills in, kept as HTML beside this file.
const template = path self | path dirname | path join atlas.html
const data_marker = "__ATLAS_DATA__"

# The language of each file extension, in lower case. Prose and data (md,
# toml, json, yaml, lock files and the like) are no language of their own.
const extensions = {
  go: go
  nu: nushell
  sh: shell, bash: shell, zsh: shell, ksh: shell
  nix: nix
  py: python, pyi: python
  js: javascript, mjs: javascript, cjs: javascript, jsx: javascript
  ts: typescript, tsx: typescript, mts: typescript, cts: typescript
  html: html, htm: html
  css: css
  rs: rust
  c: c, h: c
  cc: cpp, cpp: cpp, cxx: cpp, hh: cpp, hpp: cpp
  java: java
  kt: kotlin
  rb: ruby
  lua: lua
  star: starlark, bzl: starlark
  sql: sql
}

# The language of a script with no extension, by the interpreter its shebang
# names, with any version number taken off.
const interpreters = {
  sh: shell, bash: shell, zsh: shell, dash: shell, ksh: shell
  nu: nushell
  python: python
  node: javascript, bun: javascript
  ruby: ruby
  lua: lua
}

# Other names the languages input may give a language by.
const language_aliases = {
  golang: go, nu: nushell, bash: shell, sh: shell, zsh: shell, py: python
  js: javascript, ts: typescript, css3: css, html5: html
}

# Commands for the code atlas that code-atlas.toml builds.
export def "main atlas" [] { help main atlas }

# The language a script's first line names: its shebang's interpreter, through
# env when it runs that, or shell for a zsh completion's #compdef. Null for
# any other line.
export def shebang-language [line: string] {
  if ($line | str starts-with "#compdef") { return shell }
  if not ($line | str starts-with "#!") { return null }
  let words = $line | str substring 2.. | str trim | split row --regex '\s+' | where {|w| $w != "" }
  let program = $words | get --optional 0 | default "" | path basename
  let program = if $program == "env" {
    $words | skip 1 | where {|w| not ($w | str starts-with "-") and not ($w | str contains "=") } | get --optional 0 | default ""
  } else { $program }
  $interpreters | get --optional ($program | str replace --regex '[0-9.]+$' '')
}

# The first line of FILE, empty when it cannot be read as text.
def first-line [file: path] {
  try {
    open --raw $file | into binary | bytes at 0..255 | decode utf-8 | lines | get --optional 0 | default ""
  } catch { "" }
}

# One word the shell reads back as S.
def shell-quote [s: string] { $"'($s | str replace --all "'" "'\\''")'" }

# The folder at most two levels deep that holds FILE, `.` for the top.
def top-folder [file: string] {
  let dirs = $file | path split | drop 1
  if ($dirs | is-empty) { "." } else { $dirs | first 2 | str join "/" }
}

# The tracked files of TOP that are code, each with its language and the
# pathspec that lists it: `*.<ext>` for an extension, its own path for a
# script found by its shebang.
def classify [top: path] {
  git-files $top ls-files | each {|file|
    let ext = $file | path parse | get extension
    if ($ext | is-not-empty) {
      let language = $extensions | get --optional ($ext | str lowercase)
      if $language == null { return null }
      return { path: $file, language: $language, pathspec: $"*.($ext)" }
    }
    let full = $top | path join $file
    if ($full | path type) != "file" { return null }
    let language = shebang-language (first-line $full)
    if $language == null { null } else { { path: $file, language: $language, pathspec: $file } }
  } | compact
}

# The languages of TOP's tracked files, the most files first: each with how
# many files it has, the pathspecs, quoted for the shell, that `git ls-files`
# lists them by, and the top folders holding them, two levels deep, with their
# counts. FILTER, comma separated, keeps only the languages it names; empty
# keeps all. Fails when no language is left.
export def scan-languages [top: path, filter: string = ""] {
  let found = classify $top | group-by language --to-table | each {|group|
    let dirs = $group.items | each {|f| top-folder $f.path } | uniq --count | sort-by --custom {|a, b| $a.count > $b.count or ($a.count == $b.count and $a.value < $b.value) }
    let shown = $dirs | first 20 | each {|d| $"($d.value) \(($d.count)\)" }
    let more = if ($dirs | length) > 20 { [$"and ($dirs | length | $in - 20) more folders"] } else { [] }
    {
      name: $group.language
      files: ($group.items | length)
      pathspecs: ($group.items | get pathspec | uniq | sort | each {|p| shell-quote $p } | str join " ")
      dirs: ($shown ++ $more | str join ", ")
    }
  } | sort-by --custom {|a, b| $a.files > $b.files or ($a.files == $b.files and $a.name < $b.name) }
  let wanted = $filter | split row "," | each {|w| $w | str trim | str lowercase } | where {|w| $w != "" }
    | each {|w| $language_aliases | get --optional $w | default $w } | uniq
  if ($wanted | is-empty) {
    if ($found | is-empty) { error make --unspanned { msg: $"($top) tracks no file in a language the atlas maps." } }
    return $found
  }
  let names = $found | each {|l| $l.name }
  let missing = $wanted | where {|w| $w not-in $names }
  if ($missing | is-not-empty) {
    print --stderr $"No tracked files in: ($missing | str join ', '). Found: ($names | str join ', ')."
  }
  let kept = $found | where {|l| $l.name in $wanted }
  if ($kept | is-empty) {
    error make --unspanned { msg: $"No language is left after the filter ($filter). Found: ($names | str join ', ')." }
  }
  $kept
}

# List the languages of the checkout's tracked files, for code-atlas.toml's state.
#
# Classifies `git ls-files` by extension, and files with none by their
# shebang. Prose and data (md, toml, json, yaml, lock files) are skipped.
# Prints one line, found_languages=<JSON list of {name, files, pathspecs, dirs}>,
# for $LOOPRAIL_STATE_UPDATES. LANGUAGES, comma separated, keeps only those
# it names; empty keeps every language found. Fails when none is left.
# --outputs appends count=<how many> to that file, a step's $LOOPRAIL_OUTPUTS.
export def "main atlas scan" [
  languages: string = "" # comma-separated languages to keep; empty keeps all
  --outputs: path # a file to append count=<how many languages> to
] {
  let found = scan-languages (root) $languages
  if $outputs != null { $"count=($found | length)\n" | save --append $outputs }
  print --stderr ($found | each {|l| $"($l.name): ($l.files) files" } | str join "\n")
  $"found_languages=($found | to json --raw)"
}

const node_fields = { id: "", language: "", aspect: "", kind: "", name: "", path: "", parent: "", summary: "", details: "" }
const link_fields = { from: "", to: "", relation: "", note: "" }

# Follows ID through ALIASES to the node it was merged into, stopping before
# an id that is not in IDS and at a loop.
def resolve [aliases: list, ids: list, id: string] {
  mut current = $id
  mut seen = [$id]
  loop {
    let at = $current
    let next = $aliases | where {|a| $a.from == $at } | get --optional 0.to
    if $next == null or $next in $seen or $next not-in $ids { break }
    $seen = $seen ++ [$next]
    $current = $next
  }
  $current
}

# The page's data from the run's STATE: the aliases applied, so each node an
# aggregator merged is gone and the links and parents that named it name the
# node it was merged into, which lists it in `merged`; links whose ends do not
# exist dropped, and counted in `dropped`.
export def atlas-data [state: record] {
  let list = {|name| $state | get --optional $name | default [] }
  let nodes = do $list nodes | each {|n| $node_fields | merge $n } | where {|n| $n.id != "" } | uniq-by id
  let ids = $nodes | each {|n| $n.id }
  let aliases = do $list aliases | where {|a| ($a.from? | default "") != ($a.to? | default "") }
  let froms = $aliases | each {|a| $a.from }
  let target = {|id| if $id in $froms { resolve $aliases $ids $id } else { $id } }
  let merged = $nodes | each {|n| { node: $n, into: (do $target $n.id) } } | where {|m| $m.into != $m.node.id }
  let gone = $merged | each {|m| $m.node.id }
  let kept = $nodes | where {|n| $n.id not-in $gone } | each {|n|
    let parent = do $target $n.parent
    let parent = if $parent == $n.id or $parent not-in $ids or $parent in $gone { "" } else { $parent }
    let into = $merged | where {|m| $m.into == $n.id } | each {|m| $m.node | select id language aspect name path }
    $n | update parent $parent | insert merged $into
  }
  let kept_ids = $kept | each {|n| $n.id }
  let links = do $list links | each {|l| $link_fields | merge $l } | each {|l|
    $l | insert was_self ($l.from == $l.to) | update from (do $target $l.from) | update to (do $target $l.to)
  }
  let dangling = $links | where {|l| $l.from not-in $kept_ids or $l.to not-in $kept_ids }
  let links = $links | where {|l| $l.from in $kept_ids and $l.to in $kept_ids and ($l.was_self or $l.from != $l.to) }
    | reject was_self | uniq-by from to relation
  {
    languages: (do $list found_languages)
    nodes: $kept
    links: $links
    summaries: (do $list summaries)
    merged: ($merged | length)
    dropped: ($dangling | length)
  }
}

# DATA as JSON that can sit inside a <script> element: every < is escaped, so
# no string in it can close the element.
def embedded-json [data: record] { $data | to json --raw | str replace --all "<" "\\u003c" }

# Write the code atlas page from the state code-atlas.toml built.
#
# Reads STATE, the run's state as JSON ($LOOPRAIL_STATE), applies its aliases,
# merging each `from` node into its `to`, drops the links whose ends do not
# exist, saying how many on stderr, and writes one self-contained HTML page to
# --out, making its folder. The page holds the data as JSON and makes no
# network request. Prints file=<absolute path>, nodes=<n> and links=<n>.
export def "main atlas report" [
  state: path # the run's state as JSON
  --out: path = ".tmp/reports/code-atlas.html" # where to write the page
] {
  let data = atlas-data (open --raw $state | from json)
  if $data.dropped > 0 { print --stderr $"Dropped ($data.dropped) links whose ends do not exist." }
  if $data.merged > 0 { print --stderr $"Merged ($data.merged) nodes into the nodes they alias." }
  let top = ^git rev-parse --show-toplevel | complete
  let title = if $top.exit_code == 0 { $"Code atlas of ($top.stdout | str trim | path basename)" } else { "Code atlas" }
  let page = open --raw $template
  if ($page | split row $data_marker | length) != 2 {
    error make --unspanned { msg: $"($template) must hold ($data_marker) exactly once." }
  }
  let data = $data | insert title $title | insert generated (date now | format date "%Y-%m-%d %H:%M")
  let file = $out | path expand
  mkdir ($file | path dirname)
  $page | str replace $data_marker (embedded-json $data) | save --raw --force $file
  [$"file=($file)" $"nodes=($data.nodes | length)" $"links=($data.links | length)"] | str join "\n"
}
