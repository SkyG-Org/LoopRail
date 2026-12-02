# Read-only named checks. One registry backs listing and running them.
use shared.nu *
use looprail_state_handlers.nu *

export def relevant [file: string] {
  $file in [flake.nix flake.lock looprail/go.mod looprail/go.sum] or ($file | str starts-with "nix/")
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

const docs_max_lines = 300

# Generated reference pages that may run past docs_max_lines: a path, or a folder ending in /.
const docs_long = [docs/spec/rules/ looprail/PROTOCOL.md looprail/MCP.md]

# The Markdown files of TOP, tracked or not, that are longer than docs_max_lines
# and not let off, each as {file, lines}.
export def long-docs [top: path, staged: bool] {
  let files = if $staged {
    glob ($top | path join "**/*.md") | path relative-to $top
  } else {
    git-files $top ls-files --cached --others --exclude-standard "*.md" | where {|p| $top | path join $p | path exists }
  }
  $files | uniq | sort
    | where {|p| not ($docs_long | any {|long| $p == $long or (($long | str ends-with "/") and ($p | str starts-with $long)) }) }
    | each {|p| { file: $p, lines: (open --raw ($top | path join $p) | lines | length) } }
    | where lines > $docs_max_lines
}

# Fails while a Markdown file is too long.
def docs [c: record] {
  let long = long-docs $c.root $c.staged
  if ($long | is-empty) { return }
  let found = $long | each {|d| $"($d.file): ($d.lines) lines" } | str join "\n"
  $"($found)\n" | save --raw --append $c.log
  error make --unspanned { msg: $"These Markdown files are over ($docs_max_lines) lines; split each by subject:\n($found)" }
}

# Known vulnerabilities in the Go dependencies the code reaches, and secrets in the files.
# govulncheck reads the vulnerability database over the network. gitleaks scans the
# history of a checkout, and the files of an index snapshot, which has no history.
def security [c: record] {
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

# The files only a change to the file format changes, as LRP-0000 defines it:
# the schema, the since table and the pages of the load-rule groups, each
# compared by what wording alone cannot change.
const schema_file = "looprail/looprail.schema.json"
const since_file = "looprail/internal/spec/since.go"
const rule_pages = "docs/spec/rules/"
const lrp_dir = "looprail/internal/spec/lrp/proposals/"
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
# the schema's shape, the since table without comments, and the ids of a rule
# group page's rules.
def format-part [file: string, text] {
  if $text == null { return null }
  if $file == $schema_file { return ($text | from json | schema-shape | to json --raw) }
  if $file == $since_file { return ($text | lines | where {|l| not ($l | str trim | str starts-with "//") } | str join "\n") }
  $text | parse --regex '<a id="(?<id>[^"]+)"></a>\*\*`' | get id | sort | str join "\n"
}

def format-file [file: string] {
  $file in [$schema_file $since_file] or (($file | str starts-with $rule_pages) and ($file | str ends-with ".md") and ($file | path basename) != "README.md")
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
  let format = $changes | where {|f| format-file $f } | where {|f|
    (format-part $f (at-base $top $base $f)) != (format-part $f (in-root $root $f))
  }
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
    vet: { tier: commit, run: {|c| cd ($c.root | path join looprail); logged $c go vet ./... | ignore } }
    staticcheck: { tier: commit, run: {|c| cd ($c.root | path join looprail); logged $c staticcheck ./... | ignore } }
    tidy: { tier: commit, run: {|c| cd ($c.root | path join looprail); logged $c go mod tidy -diff | ignore } }
    parity: { tier: commit, run: {|c| go-tests $c parity } }
    generated: { tier: push, run: {|c| go-tests $c generated } }
    format: { tier: push, run: {|c| go-tests $c format } }
    std: { tier: push, run: {|c| go-tests $c std } }
    mcp: { tier: push, run: {|c| go-tests $c mcp } }
    acp: { tier: push, run: {|c| go-tests $c acp } }
    shell: { tier: push, run: {|c| go-tests $c shell } }
    web: { tier: push, run: {|c| go-tests $c web } }
    tooling: { tier: push, run: {|c| tooling $c } }
    security: { tier: push, run: {|c| security $c } }
    nix-build: {
      tier: push
      run: {|c|
        if not ($c.changes | any {|p| relevant $p }) {
          print --stderr=$c.json "No Nix or dependency changes; skipping package build."
          return
        }
        if not $c.staged {
          let omitted = git-files $c.root ls-files --others --exclude-standard | where {|p| (relevant $p) or ($p | str starts-with "looprail/") }
          if ($omitted | is-not-empty) {
            error make --unspanned { msg: $"Git flakes omit untracked build inputs; review and stage them yourself before this check:\n($omitted | str join "\n")" }
          }
        }
        cd $c.root
        let flake = if $c.staged { $"path:($c.root)?lastModified=($c.timestamp)" } else { "." }
        logged $c nix build --no-link --no-update-lock-file $"($flake)#looprail" | ignore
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

# Run a read-only named check, or all checks. See docs/contributing/checks.md for coverage.
#
# A failed check runs once more; failing again, it writes
# .tmp/checks/<name>.failure with its output, for a person, and exits 1.
# Passing only on the rerun, it writes .tmp/checks/<name>.flaky with the
# first failure instead, and passes.
export def "main check" [
  name: string = "all"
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
