# Read-only named checks. One registry backs listing and running them.
use shared.nu *
use looprail_state_handlers.nu *

# Whether FILE is one of SOURCES, the nix-build check's sources in the
# packages file, or below a folder of them. Both are relative to the checkout.
export def relevant [sources: list<string>, file: string] {
  $sources | any {|src| $file == $src or ($file | str starts-with $"($src)/") }
}

# Exports the index to DESTINATION and returns HEAD's commit time, 0 without a commit.
export def export-index [top: path, destination: path] {
  let result = ^git -C $top checkout-index --all $"--prefix=($destination)/" | complete
  if $result.exit_code != 0 { error make --unspanned { msg: $result.stderr } }
  let commit = ^git -C $top log -1 --format=%ct | complete
  if $commit.exit_code == 0 { $commit.stdout | str trim } else { "0" }
}

# Captures both streams before reporting, so diagnostics survive a failure.
def --wrapped logged [c: record, command: string, ...args: string] {
  let result = ^$command ...$args | complete
  print --stderr=$c.json --no-newline $result.stdout
  print --stderr --no-newline $result.stderr
  $result.stdout + $result.stderr | save --raw --append $c.log
  if $result.exit_code != 0 {
    error make --unspanned { msg: $"($command) ($args | str join ' '): exit status ($result.exit_code)" }
  }
  $result.stdout
}

# Compiles the pages' TypeScript in C's root, the checkout or its staged
# copy, before a check builds its Go: Git tracks no compiled script.
def go-generate-in [c: record] {
  cd ($c.root | path join looprail)
  logged $c go generate ./... | ignore
}

def --wrapped go-test [c: record, ...args: string] {
  cd ($c.root | path join looprail)
  logged $c go test -count=1 -timeout=5m ...$args | ignore
}

# The go test runs the packages file lists for the check NAME, each as its arguments.
export def go-test-runs [top: path, name: string] {
  let runs = go-packages $top checks $name
  if ($runs | describe) !~ '^(list|table)' {
    error make --unspanned { msg: $"($packages_file): checks.($name) is not a list of runs." }
  }
  mut args = []
  for r in ($runs | enumerate) {
    let key = $"checks.($name).($r.index).packages"
    let packages = if ($r.item | describe) =~ '^record' { $r.item.packages? } else { null }
    if $packages == null {
      error make --unspanned { msg: $"($packages_file) has no key ($key)." }
    }
    if ($packages | describe) !~ '^list<string>' {
      error make --unspanned { msg: $"($packages_file): ($key) is not a list of packages." }
    }
    $args ++= [[
      ...(if $r.item.run? != null { [-run $r.item.run] } else { [] })
      ...(if $r.item.skip? != null { [-skip $r.item.skip] } else { [] })
      ...$packages
    ]]
  }
  $args
}

def go-tests [c: record, name: string] {
  go-generate-in $c
  for args in (go-test-runs $c.root $name) { go-test $c ...$args }
}

# Fails while a file is unmerged or any file holds a conflict marker line.
def conflicts [c: record] {
  if not $c.staged {
    let unmerged = git-files $c.root diff --name-only --diff-filter=U
    if ($unmerged | is-not-empty) {
      error make --unspanned { msg: $"These files are still unmerged; resolve them and git add them:\n($unmerged | str join "\n")" }
    }
  }
  let scope = if $c.staged { [--no-index] } else { [--untracked] }
  let found = ^git -C $c.root grep ...$scope -nE '^(<{7}|>{7})( |$)' | complete
  if $found.exit_code == 1 { return }
  $found.stdout + $found.stderr | save --raw --append $c.log
  if $found.exit_code == 0 {
    error make --unspanned { msg: $"These lines are conflict markers:\n($found.stdout)" }
  }
  error make --unspanned { msg: $"git grep: exit status ($found.exit_code)" }
}

# The four rules of the docs check, which no Markdown file is let off: a
# file over docs_max_lines lines, a table cell over docs_max_cell
# characters, a sentence over docs_max_words words and a line that is not a
# table row over docs_max_line characters.
const docs_max_lines = 300
const docs_max_cell = 300
const docs_max_words = 50
const docs_max_line = 600

# The Markdown files of TOP, tracked or not, sorted.
def markdown-files [top: path, staged: bool] {
  let files = if $staged {
    glob ($top | path join "**/*.md") | path relative-to $top
  } else {
    git-files $top ls-files --cached --others --exclude-standard "*.md" | where {|p| $top | path join $p | path exists }
  }
  $files | uniq | sort
}

# The word count of each sentence of TEXT over docs_max_words: a sentence
# ends at ., ! or ? followed by white space.
def long-sentences [text: string] {
  $text | split row --regex '[.!?]\s+'
    | each {|s| $s | split row --regex '\s+' | where {|w| $w != "" } | length }
    | where {|n| $n > $docs_max_words }
}

# What breaks the prose rules in the Markdown TEXT, outside fenced code
# blocks, each as {line, rule, size}: a cell, a sentence or a line.
def text-rule-problems [text: string] {
  mut fence = ""
  mut found = []
  for l in ($text | lines | enumerate) {
    let trimmed = $l.item | str trim
    let marker = $trimmed | parse --regex '^(?<f>`{3,}|~{3,})' | get f.0? | default ""
    if $fence != "" {
      if $marker != "" and ($marker | str substring 0..0) == ($fence | str substring 0..0) and ($marker | str length) >= ($fence | str length) and ($trimmed | str trim --char ($marker | str substring 0..0)) == "" {
        $fence = ""
      }
      continue
    }
    if $marker != "" { $fence = $marker; continue }
    # A sentence of more than docs_max_words words is longer than this.
    if ($l.item | str length --chars) <= (2 * $docs_max_words) { continue }
    let line = $l.index + 1
    if ($trimmed | str starts-with "|") {
      let cells = $trimmed | str replace --all '\|' (char -u "1") | str trim --left --char "|"
        | str replace --regex '\|$' "" | split row "|"
        | each {|cell| $cell | str replace --all (char -u "1") '\|' | str trim }
      for cell in $cells {
        let size = $cell | str length --chars
        if $size > $docs_max_cell { $found ++= [{ line: $line, rule: cell, size: $size }] }
        for n in (long-sentences $cell) { $found ++= [{ line: $line, rule: sentence, size: $n }] }
      }
    } else {
      for n in (long-sentences $l.item) { $found ++= [{ line: $line, rule: sentence, size: $n }] }
      let size = $l.item | str length --chars
      if $size > $docs_max_line { $found ++= [{ line: $line, rule: line, size: $size }] }
    }
  }
  $found
}

# What breaks the four rules in the Markdown files of TOP, tracked or not,
# with no file let off, each as {file, line, rule, size}. A file over
# docs_max_lines lines is named at its first line past them, with its line
# count as its size.
export def doc-rule-problems [top: path, staged: bool] {
  markdown-files $top $staged | each {|p|
    let text = open --raw ($top | path join $p)
    let count = $text | lines | length
    let long = if $count > $docs_max_lines { [{ line: ($docs_max_lines + 1), rule: lines, size: $count }] } else { [] }
    $long | append (text-rule-problems $text) | each {|r| { file: $p, ...$r } }
  } | flatten
}

# How the docs check names a problem of doc-rule-problems: its file, its
# line, its rule and its size against the rule's limit.
def doc-rule-text [r: record] {
  let rule = match $r.rule {
    lines => $"file of ($r.size) lines, over ($docs_max_lines)"
    cell => $"cell of ($r.size) characters, over ($docs_max_cell)"
    sentence => $"sentence of ($r.size) words, over ($docs_max_words)"
    line => $"line of ($r.size) characters, over ($docs_max_line)"
  }
  $"($r.file):($r.line): ($rule)"
}

# Fails on any Markdown file that breaks one of the four rules, naming each
# file, line, rule and size.
def docs [c: record] {
  let rules = doc-rule-problems $c.root $c.staged
  if ($rules | is-empty) { return }
  let found = $rules | each {|r| doc-rule-text $r } | str join "\n"
  $"($found)\n" | save --raw --append $c.log
  error make --unspanned { msg: $"These Markdown files break the docs rules; split the file by subject, or the cell, sentence or line:\n($found)" }
}

# Known vulnerabilities in the Go dependencies the code reaches, and secrets in the files.
# govulncheck reads the vulnerability database over the network. gitleaks scans the
# history of a checkout, and the files of an index snapshot, which has no history.
def security [c: record] {
  go-generate-in $c
  cd ($c.root | path join looprail)
  logged $c govulncheck ./... | ignore
  cd $c.root
  if $c.staged {
    logged $c gitleaks dir --redact --no-banner . | ignore
  } else {
    logged $c gitleaks git --redact --no-banner . | ignore
  }
}

# Runs every *_test.nu of looprail-dev, each to its end, and fails naming the
# files whose tests failed.
def tooling [c: record] {
  cd $c.root
  let failed = glob nix/dev/looprail-dev/*_test.nu | sort | where {|f|
    try { logged $c nu --no-config-file $f | ignore; false } catch { true }
  }
  if ($failed | is-not-empty) {
    error make --unspanned { msg: $"tests failed in ($failed | path basename | str join ', ')" }
  }
}

# The folders whose looprail files the looprails check loads, below the root.
export const looprail_dirs = [".agents/looprails" "docs/examples"]

# Every *.toml in looprail_dirs and below, relative to TOP, sorted.
export def looprail-files [top: path] {
  $looprail_dirs | each {|d| glob ($top | path join $d "**" "*.toml") } | flatten | each {|f| $f | path relative-to $top } | sort
}

# Runs BIN, a looprail binary, as `looprail validate` on every looprail file
# in C's root, from the root, where they run and the looprails they nest
# resolve. Fails naming each file that does not load.
export def validate-looprails [c: record, bin: path] {
  cd $c.root
  let failed = looprail-files $c.root | where {|f|
    try { logged $c $bin validate $f | ignore; false } catch { true }
  }
  if ($failed | is-not-empty) {
    error make --unspanned { msg: $"These looprail files do not load; run looprail validate on each:\n($failed | str join "\n")" }
  }
}

# Builds looprail from the checkout's code, so a change to the format counts,
# and validates every looprail file with it.
def looprails [c: record] {
  let bin = $c.log | path dirname | path join looprail
  go-generate-in $c
  logged $c go build -C ($c.root | path join looprail) -o $bin (go-packages $c.root binary) | ignore
  validate-looprails $c $bin
}

# The folder whose looprails the naming check holds to looprail_titles.
export const naming_dir = ".agents/looprails"

# The title each looprail of naming_dir declares as its [metadata] name, by
# file. A readable title, such as Single Ticket for ticket-single.toml, cannot
# be derived from the file name by a rule, so each file has its entry here.
export const looprail_titles = [
  [file title];
  ["auto-fix.toml" "Auto Fix"]
  ["checks.toml" "Deterministic Checks"]
  ["ci-fix.toml" "CI Fix"]
  ["code-loop.toml" "Code Loop"]
  ["docs-sync.toml" "Docs Sync"]
  ["file-issue.toml" "File Issue"]
  ["implement.toml" "Implement"]
  ["merge-followups.toml" "Merge Follow-ups"]
  ["merge-main.toml" "Merge Main"]
  ["needs-scoping.toml" "Needs Scoping"]
  ["plan-waves.toml" "Plan Waves"]
  ["planned-next-simple.toml" "Planned Next (Simple)"]
  ["release.toml" "Release"]
  ["review.toml" "Review"]
  ["ticket-batch.toml" "Ticket Batch"]
  ["ticket-single.toml" "Single Ticket"]
  ["ticket-single-waves.toml" "Single Ticket in Waves"]
  ["ticket-waves.toml" "Ticket Waves"]
]

# What the naming check finds wrong with the looprails of naming_dir in ROOT,
# against TITLES, a table of file and title: a looprail with no entry, an
# entry that names no file, and a [metadata] name that differs from its
# entry's title. Each names the file.
export def naming-problems [root: path, titles: table = $looprail_titles] {
  let dir = $root | path join $naming_dir
  let files = glob ($dir | path join "*.toml") | path basename | sort
  let listed = $titles | get --optional file | default []
  let missing = $files | where {|f| $f not-in $listed } | each {|f|
    $"($naming_dir)/($f): no entry in looprail_titles in nix/dev/looprail-dev/check.nu; add its file and title there"
  }
  let gone = $titles | where {|t| $t.file not-in $files } | each {|t|
    $"($naming_dir)/($t.file): looprail_titles gives it the title \"($t.title)\", but there is no such file; remove its entry"
  }
  let differ = $titles | where {|t| $t.file in $files } | each {|t|
    let path = $dir | path join $t.file
    let declared = try { open --raw $path | from toml | get metadata?.name? } catch { return $"($naming_dir)/($t.file): does not parse as TOML" }
    if $declared == $t.title { return null }
    let shown = if $declared == null { "no [metadata] name" } else { $"\"($declared)\"" }
    $"($naming_dir)/($t.file): declares ($shown), expected \"($t.title)\""
  } | compact
  $missing | append $gone | append $differ
}

# Fails when a looprail of naming_dir declares a title other than its entry in
# looprail_titles, or a file and the list do not match, naming each file.
def naming [c: record] {
  let problems = naming-problems $c.root
  if ($problems | is-empty) { return }
  let text = $problems | str join "\n"
  $"($text)\n" | save --raw --append $c.log
  error make --unspanned { msg: $"These looprails' titles do not match their entries in looprail_titles:\n($text)" }
}

# The files only a change to the file format changes, as LRP-0000 defines it:
# the schema, the since table and the load rules, each compared by what
# wording alone cannot change. The load rules are compared by their ids: the
# id of each rules.New call in rule_files, read from the Go source at the
# merge-base and in the checkout, as one set, so a rule may move from one file
# to the other. An id given as a constant, such as schema.RuleTable, is read
# from its declaration in rule_const_file. TestTheLRPCheckReadsEveryLoadRule,
# in looprail/internal/spec/, fails on a rules.New call outside rule_files.
const schema_file = "looprail/looprail.schema.json"
const since_file = "looprail/internal/spec/since.go"
const rule_files = ["looprail/internal/spec/rules.go" "looprail/internal/spec/tmpl/rules.go"]
const rule_const_file = "looprail/internal/spec/schema/load.go"
const lrp_dir = "looprail/lrp/proposals/"
const version_file = "looprail/internal/spec/version.go"

# The schema without its wording: every description, comment and title that
# is text, which leaves a field of those names, whose value is a schema. It
# also drops "additionalProperties": true, which JSON Schema assumes when it
# is missing, so it accepts no other file.
def schema-shape [] {
  let v = $in
  let kind = $v | describe | str replace --regex '<.*' ''
  if $kind == "record" {
    $v | transpose key value
      | where {|e| not ($e.key in ["description" "$comment" "title"] and ($e.value | describe) == "string") }
      | where {|e| not ($e.key == "additionalProperties" and $e.value == true) }
      | reduce --fold {} {|e, acc| $acc | merge { $e.key: ($e.value | schema-shape) } }
  } else if $kind in [list table] {
    $v | each {|x| $x | schema-shape }
  } else { $v }
}

# What of FILE's TEXT the lrp check compares, or null for a missing file:
# the schema's shape and the since table without comments.
def format-part [file: string, text] {
  if $text == null { return null }
  if $file == $schema_file { return ($text | from json | schema-shape | to json --raw) }
  $text | lines | where {|l| not ($l | str trim | str starts-with "//") } | str join "\n"
}

def format-file [file: string] {
  $file in [$schema_file $since_file]
}

# Whether FILE is one the rule ids are read from.
def rule-source [file: string] {
  $file in [...$rule_files $rule_const_file]
}

# The ids of the rules.New calls of a Go file's TEXT, in order. An id that is
# a constant, such as schema.RuleTable, is the value CONSTS, the text of
# rule_const_file, declares for it, or the constant's name when it declares
# none.
export def rule-ids [text: string, consts: string] {
  $text | parse --regex 'rules\.New\(\s*rules\.\w+\s*,\s*(?:"(?<id>[^"]+)"|(?<ref>[\w.]+))' | each {|m|
    if ($m.id | is-not-empty) { return $m.id }
    let name = $m.ref | split row "." | last
    $consts | parse --regex ('\b' + $name + '\s*=\s*"(?<v>[^"]+)"') | get v.0? | default $m.ref
  }
}

# Every rule id of rule_files, each as {id, file}, with TEXT reading a file,
# which gives null for a missing one.
def rule-set [text: closure] {
  let consts = do $text $rule_const_file | default ""
  $rule_files | each {|f| rule-ids (do $text $f | default "") $consts | each {|id| { id: $id, file: $f } } } | flatten
}

# How the rule ids of rule_files changed since BASE, each as a line naming the
# id and its file: none when only a rule's wording changed or a rule moved
# from one file to the other. An id declared twice counts as added.
def rule-changes [top: path, root: path, base: string] {
  let before = rule-set {|f| at-base $top $base $f }
  let after = rule-set {|f| in-root $root $f }
  if ($before.id? | default [] | sort) == ($after.id? | default [] | sort) { return [] }
  let ids = $before | append $after | get id | uniq | sort
  $ids | each {|id|
    let was = $before | where id == $id
    let now = $after | where id == $id
    if ($was | length) == ($now | length) { return null }
    if ($now | is-empty) {
      $"($was.file | uniq | str join ', '): rule ($id) removed"
    } else if ($was | is-empty) and ($now | length) == 1 {
      $"($now.file.0): rule ($id) added"
    } else {
      $"($now.file | uniq | str join ', '): rule ($id) declared ($now | length) times, was ($was | length)"
    }
  } | compact
}

def at-base [top: path, base: string, file: string] {
  let shown = ^git -C $top show $"($base):($file)" | complete
  if $shown.exit_code == 0 { $shown.stdout } else { null }
}

def in-root [root: path, file: string] {
  let path = $root | path join $file
  if ($path | path exists) { open --raw $path } else { null }
}

def spec-version [text] {
  if $text == null { return null }
  $text | parse --regex 'const Version = "(?<v>[^"]+)"' | get v.0?
}

# The since of an LRP's TEXT, "" when it has none, or null for a missing file.
def lrp-since [text] {
  if $text == null { return null }
  $text | parse --regex '(?m)^since:[ \t]*(?<v>\S*)' | get v.0? | default ""
}

# The merge-base the lrp check compares TOP with, and the files changed since
# it: in the index with STAGED, else in the checkout with its untracked files.
# Null on main, which the check passes.
def lrp-changes [top: path, staged: bool] {
  if (^git -C $top rev-parse --abbrev-ref HEAD | str trim) == "main" { return null }
  let base = merge-base $top | default (^git -C $top rev-parse --verify HEAD | str trim)
  let changes = if $staged {
    git-files $top diff --cached --no-renames --name-only $base
  } else {
    changed-files $top $base
  }
  { base: $base, changes: $changes }
}

# What the lrp check finds wrong with ROOT, the checkout at TOP or a staged
# export of its index, against the merge-base with origin/main: none on main
# or with no format change. A format change needs a new LRP whose since is
# the bumped spec.Version, and a bumped spec.Version needs a new LRP. An LRP
# the merge-base holds with no since, a draft this change implements, counts
# as new.
export def lrp-problems [top: path, root: path, staged: bool] {
  let since = lrp-changes $top $staged
  if $since == null { return [] }
  let base = $since.base
  let changes = $since.changes
  let files = $changes | where {|f| format-file $f } | where {|f|
    (format-part $f (at-base $top $base $f)) != (format-part $f (in-root $root $f))
  }
  let rules = if ($changes | any {|f| rule-source $f }) { rule-changes $top $root $base } else { [] }
  let format = $files | append $rules
  let old = spec-version (at-base $top $base $version_file)
  let new = spec-version (in-root $root $version_file)
  let bumped = $old != $new
  if ($format | is-empty) and not $bumped { return [] }
  let lrps = $changes
    | where {|f| ($f | str starts-with $lrp_dir) and ($f | str ends-with ".md") and ($f | path basename) != "README.md" }
    | each {|f| { file: $f, before: (lrp-since (at-base $top $base $f)), since: (lrp-since (in-root $root $f)) } }
    | where {|l| $l.since != null and $l.before in [null ""] and ($l.before == null or $l.since != "") }
    | select file since
  mut missing = []
  if ($format | is-not-empty) and not $bumped { $missing ++= [$"spec.Version in ($version_file) is still ($old); bump it."] }
  if ($lrps | is-empty) {
    $missing ++= [$"No new LRP was added under ($lrp_dir), and no draft one implemented."]
  } else if $bumped and not ($lrps | any {|l| $l.since == $new }) {
    $missing ++= [$"No new LRP has since: ($new), the new spec.Version: ($lrps | each {|l| $'($l.file) has since: ($l.since)' } | str join ', ')."]
  }
  if ($missing | is-empty) { return [] }
  let changed = if ($format | is-not-empty) {
    $"These files changed the looprail file format:\n($format | each {|f| $'  ($f)' } | str join "\n")"
  } else {
    $"spec.Version in ($version_file) changed from ($old) to ($new)."
  }
  [$changed ...$missing]
}

const migrate_testdata = "looprail/internal/spec/migrate/testdata/"

# The MAJOR.MINOR.PATCH of TEXT as three numbers, or null when it is not one.
def version-parts [text] {
  if $text == null or $text !~ '^\d+\.\d+\.\d+$' { return null }
  $text | split row "." | each {|n| $n | into int }
}

# Whether the version parts A are at or below B.
def at-or-below [a: list<int>, b: list<int>] {
  for i in 0..2 {
    if ($a | get $i) != ($b | get $i) { return (($a | get $i) < ($b | get $i)) }
  }
  true
}

# What the lrp check finds wrong with the test data of the released
# migrators in ROOT, the checkout at TOP or a staged export of its index,
# against the merge-base with origin/main: none on main. A file under
# testdata/<version>/ that the merge-base holds may not change or go when
# <version> is at or below the merge-base's spec.Version. A new file, and a
# file of a later version, is free.
export def released-problems [top: path, root: path, staged: bool] {
  let since = lrp-changes $top $staged
  if $since == null { return [] }
  let released = version-parts (spec-version (at-base $top $since.base $version_file))
  if $released == null { return [] }
  let frozen = $since.changes
    | where {|f| $f | str starts-with $migrate_testdata }
    | where {|f|
      let version = version-parts ($f | str substring ($migrate_testdata | str length).. | split row "/" | first)
      $version != null and (at-or-below $version $released)
    }
    | where {|f|
      let before = at-base $top $since.base $f
      $before != null and $before != (in-root $root $f)
    }
  if ($frozen | is-empty) { return [] }
  [
    $"These files of a released migrator's test data changed or went:\n($frozen | each {|f| $'  ($f)' } | str join "\n")"
    $"A migrator whose version is at or below spec.Version ($released | str join '.') on main is released, and frozen: its test data holds the move from an older version, so a later change to the loader cannot break it. Restore these files, and add a new pair for a new case."
  ]
}

# Fails on a format change, or a spec.Version bump, that no new LRP
# specifies, and on a change to a released migrator's test data. Then runs
# the Go tests the packages file lists for it.
def lrp [c: record] {
  let problems = lrp-problems $c.top $c.root $c.staged
  let released = released-problems $c.top $c.root $c.staged
  mut found = []
  if ($problems | is-not-empty) {
    $found ++= [...$problems "A change to the file format needs a new LRP that specifies it, with since set to the bumped spec.Version: see the rule in \"Behaviour you must not break\" in AGENTS.md."]
  }
  $found ++= $released
  if ($found | is-not-empty) {
    let text = $found | str join "\n"
    $"($text)\n" | save --raw --append $c.log
    error make --unspanned { msg: $text }
  }
  go-tests $c lrp
}

# Every Python file under python/, generated module included.
def python-files [root: path] {
  glob ($root | path join "python" "**" "*.py") | where {|p| ($p | path type) == file } | sort
}

# A temp directory whose caches stay out of the checkout. Checks only read it.
def python-work [name: string] {
  let work = ^mktemp -d -t $"looprail-python-($name).XXXXXX" | str trim
  mkdir ($work | path join pycache) ($work | path join ruff) ($work | path join ty) ($work | path join xdg)
  $work
}

def python-env [work: path] {
  {
    PYTHONDONTWRITEBYTECODE: "1"
    PYTHONPYCACHEPREFIX: ($work | path join pycache)
    RUFF_CACHE_DIR: ($work | path join ruff)
    TY_CACHE_DIR: ($work | path join ty)
    XDG_CACHE_HOME: ($work | path join xdg)
    PIP_NO_CACHE_DIR: "1"
    PIP_DISABLE_PIP_VERSION_CHECK: "1"
    PYTHONNOUSERSITE: "1"
  }
}

def python-require [bin: string] {
  if (which $bin | is-empty) { error make --unspanned { msg: $"($bin) is not on PATH" } }
}

# A path the archives must not carry: Go, the site, the docs, the generator
# or the schema. ROOT is the archive's own root, so a leading name counts.
def python-path-forbidden [name: string] {
  let text = $name | str replace --all "\\" "/"
  ($text | str ends-with ".go") or ($text | str contains "schema.json") or ($text | str contains "looprail-gen") or ($text | str starts-with "site/") or ($text | str contains "/site/") or ($text | str starts-with "docs/") or ($text | str contains "/docs/") or ($text | str starts-with "docgen/") or ($text | str contains "/docgen/")
}

def python-meta-problems [root: path, rel: string, version: string, kind: string] {
  let text = open --raw ($root | path join $rel)
  mut found = []
  if not ($text | lines | any {|l| $l == $"Version: ($version)" }) {
    $found ++= [$"($kind) version does not match ($version)"]
  }
  if ($text | str contains "Requires-Dist:") {
    $found ++= [$"($kind) declares a runtime requirement"]
  }
  $found
}

def python-version-literal [root: path, rel: string, version: string, kind: string] {
  let text = open --raw ($root | path join $rel)
  if ($text | str contains $"__version__ = \"($version)\"") { [] } else { [$"($kind) _version.py is not ($version)"] }
}

def python-wheel-problems [root: path, names: list<string>, version: string] {
  let ok = ["looprail/__init__.py" "looprail/_version.py" "looprail/protocol.py" "looprail/py.typed"]
  mut found = []
  for need in ["looprail/protocol.py" "looprail/py.typed" "looprail/_version.py"] {
    if $need not-in $names { $found ++= [$"wheel is missing ($need)"] }
  }
  if not ($names | any {|n| "LICENSE" in $n }) { $found ++= ["wheel is missing the license"] }
  let unexpected = $names | where {|n| $n not-in $ok and not (".dist-info/" in $n) }
  if ($unexpected | is-not-empty) { $found ++= [$"unexpected wheel files: ($unexpected | str join ' ')"] }
  let metas = $names | where {|n| $n | str ends-with ".dist-info/METADATA" }
  if ($metas | is-empty) {
    $found ++= ["wheel is missing METADATA"]
  } else {
    $found ++= (python-meta-problems $root ($metas | first) $version "wheel")
  }
  if "looprail/_version.py" in $names {
    $found ++= (python-version-literal $root "looprail/_version.py" $version "wheel")
  }
  $found
}

def python-sdist-problems [root: path, names: list<string>, version: string] {
  let ok = [
    "PKG-INFO" "pyproject.toml" "README.md" "LICENSE"
    "src/looprail/__init__.py" "src/looprail/_version.py" "src/looprail/protocol.py" "src/looprail/py.typed"
  ]
  mut found = []
  for need in ["pyproject.toml" "README.md" "LICENSE" "src/looprail/protocol.py"] {
    if $need not-in $names { $found ++= [$"sdist is missing ($need)"] }
  }
  if not ($names | any {|n| ($n | str starts-with "tests/") and ($n | str ends-with ".py") }) {
    $found ++= ["sdist is missing the tests"]
  }
  let unexpected = $names | where {|n| $n not-in $ok and not (($n | str starts-with "tests/") and ($n | str ends-with ".py")) }
  if ($unexpected | is-not-empty) { $found ++= [$"unexpected sdist files: ($unexpected | str join ' ')"] }
  if "PKG-INFO" in $names { $found ++= (python-meta-problems $root "PKG-INFO" $version "sdist") }
  if "src/looprail/_version.py" in $names {
    $found ++= (python-version-literal $root "src/looprail/_version.py" $version "sdist")
  }
  $found
}

# Problems in an extracted wheel or sdist at ROOT for VERSION. KIND is wheel
# or sdist. Paths are relative to that root: an sdist's inner directory, not
# the looprail-VERSION prefix. Empty means the archive matches the rules.
export def python-archive-problems [kind: string, root: path, version: string] {
  let files = if ($root | path exists) {
    try { glob ($root | path join "**" "*") } catch { [] }
  } else { [] }
  let names = $files | where {|p| ($p | path type) == file } | each {|p| $p | path relative-to $root } | sort
  mut found = $names | where {|n| python-path-forbidden $n } | each {|n| $"forbidden: ($n)" }
  if $kind == "wheel" {
    $found ++= (python-wheel-problems $root $names $version)
  } else if $kind == "sdist" {
    $found ++= (python-sdist-problems $root $names $version)
  } else {
    $found ++= [$"unknown archive kind ($kind)"]
  }
  $found
}

def python-lint [c: record] {
  cd $c.root
  let files = python-files $c.root
  let work = python-work lint
  with-env (python-env $work) {
    logged $c ruff check --no-cache ...$files | ignore
  }
}

def python-format [c: record] {
  cd $c.root
  let files = python-files $c.root
  let work = python-work format
  with-env (python-env $work) {
    logged $c ruff format --check --no-cache ...$files | ignore
  }
}

def python-types [c: record] {
  let work = python-work types
  cd ($c.root | path join python)
  with-env (python-env $work) {
    logged $c ty check | ignore
  }
}

def python-unit [c: record] {
  python-require python3.11
  python-require python3
  let work = python-work unit
  let src = $c.root | path join python src | path expand
  let tests = $c.root | path join python tests | path expand
  let back = $env.PWD
  cd $work
  try {
    with-env (python-env $work | merge { PYTHONPATH: $src }) {
      for bin in [python3.11 python3] {
        logged $c $bin -P -m unittest discover -s $tests -t $tests | ignore
      }
    }
  } catch {|e|
    cd $back
    error make --unspanned { msg: $e.msg }
  }
  cd $back
}

# Builds the wheel and sdist from a stamped copy, then checks them. The
# fixture version is public, so a dev stamp left in the copy fails the check.
def python-dist [c: record] {
  python-require python3
  let version = "2026.12.17"
  let work = python-work dist
  let src = $work | path join src
  mkdir $src ($work | path join home)
  let py = $c.root | path join python
  ^cp -a $"($py)/." $src
  ^cp -a ($c.root | path join LICENSE) ($src | path join LICENSE)
  let version_file = $src | path join src looprail _version.py
  let before = open --raw $version_file
  if not ($before | str contains '__version__ = "0.dev0"') {
    error make --unspanned { msg: "_version.py has no 0.dev0 literal to stamp" }
  }
  $before | str replace '__version__ = "0.dev0"' $"__version__ = \"($version)\"" | save --force $version_file
  let extract = '
import sys, tarfile, zipfile
from pathlib import Path

dist = Path(sys.argv[1])
dest = Path(sys.argv[2])
version = sys.argv[3]
wheels = list(dist.glob("*.whl"))
sdists = list(dist.glob("*.tar.gz"))
if len(wheels) != 1 or len(sdists) != 1:
    raise SystemExit("want one wheel and one sdist, got %s %s" % (wheels, sdists))
wheel_out = dest / "wheel"
wheel_out.mkdir(parents=True)
with zipfile.ZipFile(wheels[0]) as z:
    z.extractall(wheel_out)
forms = {version, version.replace("+", "_")}
prefixes = ["looprail-%s/" % form for form in sorted(forms)]
with tarfile.open(sdists[0]) as t:
    names = [m.name for m in t.getmembers() if m.isfile()]
    prefix = None
    for item in prefixes:
        if names and all(name.startswith(item) for name in names):
            prefix = item
            break
    if prefix is None:
        raise SystemExit("sdist directory is not %s" % " or ".join(prefixes))
    sdist_out = dest / "sdist"
    sdist_out.mkdir(parents=True)
    for member in t.getmembers():
        if not member.isfile():
            continue
        rel = member.name[len(prefix):]
        if rel.startswith("/") or ".." in Path(rel).parts:
            raise SystemExit("sdist path escapes: %s" % member.name)
        target = sdist_out / rel
        target.parent.mkdir(parents=True, exist_ok=True)
        extracted = t.extractfile(member)
        if extracted is None:
            raise SystemExit("missing %s" % member.name)
        target.write_bytes(extracted.read())
'
  $extract | save ($work | path join extract.py)
  let smoke = '
import sys
import looprail
import importlib.metadata as m
reqs = m.requires("looprail")
if reqs:
    raise SystemExit("runtime requirement: %s" % reqs)
got = looprail.__version__
if got != sys.argv[1]:
    raise SystemExit("imported %s, want %s" % (got, sys.argv[1]))
'
  $smoke | save ($work | path join smoke.py)
  let back = $env.PWD
  cd $src
  try {
    with-env (python-env $work | merge { HOME: ($work | path join home) }) {
      logged $c python3 -m build --no-isolation --sdist --outdir dist . | ignore
      let tar = glob ($src | path join dist "*.tar.gz") | first
      logged $c python3 -m build --no-isolation --wheel --outdir dist $tar | ignore
      logged $c python3 -P ($work | path join extract.py) ($src | path join dist) ($work | path join out) $version | ignore
      let problems = [
        ...(python-archive-problems wheel ($work | path join out wheel) $version)
        ...(python-archive-problems sdist ($work | path join out sdist) $version)
      ]
      if ($problems | is-not-empty) {
        error make --unspanned { msg: ($problems | str join "\n") }
      }
      let site = $work | path join site
      mkdir $site
      let wheel = glob ($src | path join dist "*.whl") | first
      cd ($work | path join home)
      with-env { PYTHONPATH: $site } {
        logged $c python3 -m pip install --no-index --no-deps --target $site $wheel | ignore
        logged $c python3 -P ($work | path join smoke.py) $version | ignore
      }
    }
  } catch {|e|
    cd $back
    error make --unspanned { msg: $e.msg }
  }
  cd $back
}

# The hook tiers, in the order the hooks run: the commit tier is fast and
# static and runs at pre-commit on what is staged, the push tier runs at
# pre-push with the affected tests.
export const tiers = [commit push]

# Every check, by name: its hook tier and the closure that runs it. A check
# with no tier, or one not in tiers, fails tier-checks, so no hook runs.
export def registry [] {
  {
    conflicts: { tier: commit, run: {|c| conflicts $c } }
    docs: { tier: commit, run: {|c| docs $c } }
    lrp: { tier: commit, run: {|c| lrp $c } }
    naming: { tier: commit, run: {|c| naming $c } }
    go-format: {
      tier: commit
      run: {|c|
        cd ($c.root | path join looprail)
        let files = logged $c gofmt -l .
        if ($files | is-not-empty) { error make --unspanned { msg: $"Run looprail-dev lint go:\n($files)" } }
      }
    }
    nix-format: {
      tier: commit
      run: {|c|
        cd $c.root
        let files = nix-files $c.root
        if ($files | is-not-empty) { logged $c nixpkgs-fmt --check ...$files | ignore }
      }
    }
    toml-format: { tier: commit, run: {|c| cd $c.root; logged $c tombi format --offline --check | ignore } }
    toml-lint: { tier: commit, run: {|c| cd $c.root; logged $c tombi lint --offline --error-on-warnings | ignore } }
    vet: { tier: commit, run: {|c| go-generate-in $c; cd ($c.root | path join looprail); logged $c go vet ./... | ignore } }
    staticcheck: { tier: commit, run: {|c| go-generate-in $c; cd ($c.root | path join looprail); logged $c staticcheck ./... | ignore } }
    tidy: { tier: commit, run: {|c| cd ($c.root | path join looprail); logged $c go mod tidy -diff | ignore } }
    parity: { tier: commit, run: {|c| go-tests $c parity } }
    structure: { tier: commit, run: {|c| go-tests $c structure } }
    python-lint: { tier: commit, run: {|c| python-lint $c } }
    python-format: { tier: commit, run: {|c| python-format $c } }
    python-types: { tier: commit, run: {|c| python-types $c } }
    python-unit: { tier: commit, run: {|c| python-unit $c } }
    generated: { tier: push, run: {|c| go-tests $c generated } }
    format: { tier: push, run: {|c| go-tests $c format } }
    std: { tier: push, run: {|c| go-tests $c std } }
    mcp: { tier: push, run: {|c| go-tests $c mcp } }
    acp: { tier: push, run: {|c| go-tests $c acp } }
    shell: { tier: push, run: {|c| go-tests $c shell } }
    web: { tier: push, run: {|c| go-tests $c web } }
    structure-vocabulary: { tier: push, run: {|c| go-tests $c structure-vocabulary } }
    tooling: { tier: push, run: {|c| tooling $c } }
    looprails: { tier: push, run: {|c| looprails $c } }
    security: { tier: push, run: {|c| security $c } }
    python-dist: { tier: push, run: {|c| python-dist $c } }
    nix-build: {
      tier: push
      run: {|c|
        let sources = go-packages $c.root nix_build_sources
        if not ($c.changes | any {|p| relevant $sources $p }) {
          print --stderr=$c.json "No change reaches what the packages are built from; skipping package builds."
          return
        }
        if not $c.staged {
          let omitted = git-files $c.root ls-files --others --exclude-standard | where {|p| relevant $sources $p }
          if ($omitted | is-not-empty) {
            error make --unspanned { msg: $"Git flakes omit untracked build inputs; review and stage them yourself before this check:\n($omitted | str join "\n")" }
          }
        }
        cd $c.root
        let flake = if $c.staged { $"path:($c.root)?lastModified=($c.timestamp)" } else { "." }
        let packages = go-packages $c.root nix_build | each {|p| $"($flake)#($p)" }
        logged $c nix build --no-link --no-update-lock-file ...$packages | ignore
      }
    }
  }
}

# What is wrong with the tiers of CHECKS: each check that has no tier, or one
# that is not in tiers.
export def tier-problems [checks: record] {
  $checks | transpose name check | each {|e|
    let tier = if ($e.check | describe) =~ '^record' { $e.check.tier? } else { null }
    if $tier == null {
      $"($e.name) has no hook tier; give it one of: ($tiers | str join ', ')."
    } else if $tier not-in $tiers {
      $"($e.name) has the hook tier ($tier), which is not one of: ($tiers | str join ', ')."
    }
  } | compact
}

# The names of the checks in TIER, in registry order. Fails when any check's
# tier is missing or unknown, so a hook never leaves a check out unseen.
export def tier-checks [tier: string, --registry: record] {
  let checks = $registry | default (registry)
  let problems = tier-problems $checks
  if ($problems | is-not-empty) { error make --unspanned { msg: ($problems | str join "\n") } }
  $checks | transpose name check | where {|e| $e.check.tier == $tier } | get name
}

def changes [top: path, staged: bool] {
  if $staged { return (git-files $top diff --cached --no-renames --name-only) }
  let base = merge-base $top | default (^git -C $top rev-parse --verify HEAD | str trim)
  changed-files $top $base
}

# Where the check NAME exports TOP's index with --staged: the same folder on
# every run, in the user's cache, since go vet and staticcheck cache their
# results by path and a fresh folder would redo them at each commit. Two
# staged runs of one check in one checkout at once share it.
export def staged-dir [top: path, name: string] {
  let cache = $env.XDG_CACHE_HOME? | default ($env.HOME | path join .cache)
  $cache | path join looprail-staged ($top | hash md5 | str substring 0..7) $name
}

# Runs the check NAME against TOP and returns its error, or null when it passed.
def run-one [top: path, name: string, check: closure, staged: bool, json: bool] {
  let temp = ^mktemp -d -t looprail-check.XXXXXX | str trim
  let log = $temp | path join diagnostics
  "" | save --raw $log
  let snapshot = staged-dir $top $name
  let error = try {
    let target = if $staged { $snapshot } else { $top }
    let timestamp = if $staged {
      rm --recursive --force $snapshot
      mkdir $snapshot
      export-index $top $snapshot
    } else { "0" }
    do $check { root: $target, top: $top, log: $log, changes: (changes $top $staged), staged: $staged, json: $json, timestamp: $timestamp }
    null
  } catch {|e| { msg: $e.msg, log: (open --raw $log) } }
  if $staged { rm --recursive --force $snapshot }
  rm --recursive --force $temp
  $error
}

# Runs the named checks in order. A check that fails runs once more on its
# own, and passes if that run passes. It writes .tmp/checks/<name>.failure
# for each that fails both runs, .tmp/checks/<name>.flaky with the first
# failure for each that passed only on the rerun, and removes the file it did
# not write. Returns one result per check in execution order.
export def check-runs [top: path, names: list<string>, --staged, --json, --registry: record] {
  let checks = $registry | default (registry)
  let dir = failure-dir $top
  mkdir $dir
  $names | each {|name|
    let failure = $dir | path join $"($name).failure"
    let flaky = $dir | path join $"($name).flaky"
    print --stderr=$json $"==> ($name)"
    let first = run-one $top $name ($checks | get $name | get run) $staged $json
    if $first == null {
      rm --force $failure $flaky
      return { name: $name, status: passed, report: "" }
    }
    let report = {|e| $e.log + $"($name): ($e.msg)\n" }
    print --stderr --no-newline $"($name): ($first.msg)\n"
    print --stderr $"==> ($name) failed; running it once more"
    let second = run-one $top $name ($checks | get $name | get run) $staged $json
    if $second == null {
      rm --force $failure
      let text = do $report $first
      $text | save --raw --force $flaky
      print --stderr $"($name): flaky, it failed and then passed; the first failure is in ($flaky)"
      { name: $name, status: flaky, report: $text }
    } else {
      rm --force $flaky
      print --stderr --no-newline $"($name): ($second.msg)\n"
      let text = do $report $second
      $text | save --raw --force $failure
      { name: $name, status: failed, report: $text }
    }
  }
}

# The names of the checks check-runs finds failed.
export def run-checks [top: path, names: list<string>, --staged, --registry: record] {
  let results = if $registry == null { check-runs $top $names --staged=$staged } else { check-runs $top $names --staged=$staged --registry $registry }
  $results | where status == failed | get name
}

export def results-json [name: string, results: list<record>] {
  let output = if $name == "all" { { checks: $results } } else { $results | first }
  $output | to json --raw
}

# List registered checks as JSON.
export def "main check list" [] {
  { checks: (registry | columns | each {|name| { name: $name } }) } | to json --raw
}

# What `check` takes as its name: all, or a check's name. Its completions list
# them.
export def check-words [] { ["all" ...(registry | columns)] }

# Run a read-only named check, or all checks. See docs/contributing/checks.md for coverage.
#
# A failed check runs once more; failing again, it writes
# .tmp/checks/<name>.failure with its output, for a person, and exits 1.
# Passing only on the rerun, it writes .tmp/checks/<name>.flaky with the
# first failure instead, and passes.
export def "main check" [
  name: string@check-words = "all"
  --staged # check an isolated export of the Git index
  --json # write the check results as JSON on stdout
  --state # append the failed results to a looprail's failures state and exit 0
] {
  let names = if $name == "all" { registry | columns } else { [$name] }
  let unknown = $names | where {|n| $n not-in (registry | columns) }
  if ($unknown | is-not-empty) {
    print --stderr $"Unknown check: ($unknown | str join ', '). Use looprail-dev check list."
    exit 1
  }
  let results = check-runs (root) $names --staged=$staged --json=$json
  if $json {
    print (results-json $name $results)
  }
  let failed = $results | where status == failed
  if $state {
    for result in $failed { lr-append-state failures ($result | to json --raw) }
  }
  if ($failed | is-not-empty) {
    print --stderr $"Failed: ($failed | get name | str join ', ')"
    if not $state { exit 1 }
  }
}
