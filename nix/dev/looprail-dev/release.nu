# Releasing looprail from main for .agents/looprails/release.toml: whether
# main changed since the last release, the release package's binaries, and the
# GitHub release.
use cli.nu [no-command]
use shared.nu [root git-locked commit-message]

# Commands for releasing looprail from main.
export def --wrapped "main release" [...words: string] { no-command release $words }

# What looprail is built or documented from. A change anywhere else needs no release.
export const release_paths = [looprail README.md docs assets site flake.nix flake.lock nix/packages]

# The workflow whose run on main's commit must have passed before a release.
const checks_workflow = "main-checks.yml"

# The tags of the releases start with this, as looprail-2026.12.2.
const tag_prefix = "looprail-"

# Semver 2.0.0's own pattern, from semver.org.
const semver_pattern = '^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$'

# VERSION's parts, {major, minor, patch, pre, build}, with pre and build empty
# when it has none. Fails unless it is semver.
export def semver [version: string] {
  let found = $version | parse --regex $semver_pattern
  if ($found | is-empty) { error make --unspanned { msg: $"($version) is not semver." } }
  let p = $found | first
  {
    major: ($p.capture0 | into int), minor: ($p.capture1 | into int), patch: ($p.capture2 | into int)
    pre: ($p.capture3? | default ""), build: ($p.capture4? | default "")
  }
}

# -1, 0 or 1 as A sorts below, with or above B by semver's precedence: the
# numbers, then a version with a pre-release below one without. Build metadata
# does not count.
export def semver-compare [a: string, b: string] {
  let x = semver $a
  let y = semver $b
  for key in [major minor patch] {
    if ($x | get $key) < ($y | get $key) { return (-1) }
    if ($x | get $key) > ($y | get $key) { return 1 }
  }
  if $x.pre == $y.pre { return 0 }
  if ($x.pre | is-empty) { return 1 }
  if ($y.pre | is-empty) { return (-1) }
  let xs = $x.pre | split row "."
  let ys = $y.pre | split row "."
  for i in 0..<([($xs | length) ($ys | length)] | math min) {
    let p = $xs | get $i
    let q = $ys | get $i
    if $p == $q { continue }
    let pn = $p =~ '^\d+$'
    let qn = $q =~ '^\d+$'
    if $pn and $qn { return (if ($p | into int) < ($q | into int) { -1 } else { 1 }) }
    if $pn { return (-1) }
    if $qn { return 1 }
    return (if $p < $q { -1 } else { 1 })
  }
  if ($xs | length) < ($ys | length) { -1 } else { 1 }
}

# The release's date of VERSION, YYYY.M.D, and fails unless VERSION is a stable
# release version of COMMIT: semver with no pre-release, -dev, and build
# metadata that is COMMIT's short sha, with no -dirty.
export def release-version-of [version: string, commit: string] {
  let parts = try { semver $version } catch { error make --unspanned { msg: $"($version) is not a release version: it is not semver." } }
  if ($parts.pre | is-not-empty) {
    error make --unspanned { msg: $"($version) is not a release version: it has the pre-release ($parts.pre)." }
  }
  if ($parts.build | is-empty) or ($parts.build | str contains "-") or not ($commit | str starts-with $parts.build) {
    error make --unspanned { msg: $"($version) is not a release version of ($commit)." }
  }
  $"($parts.major).($parts.minor).($parts.patch)"
}

# The binary's version in what `looprail version` prints: its first word, before the spec version.
export def binary-version [printed: string] {
  $printed | str trim | split row " " | first
}

# The release target this machine runs, as release-targets.json names it.
export def host-target [] {
  let os = match $nu.os-info.name { "macos" => "darwin", _ => $nu.os-info.name }
  let arch = match $nu.os-info.arch { "x86_64" => "amd64", "aarch64" => "arm64", _ => $nu.os-info.arch }
  { os: $os, arch: $arch }
}

def release-targets [top: path] { open ($top | path join nix packages release-targets.json) }

export def binary-name [target: record] { $"looprail-($target.os)-($target.arch)" }

# The tag of the release of DATE, YYYY.M.D.
export def release-tag [date: string] { $"($tag_prefix)($date)" }

# The title of the release of DATE, YYYY.M.D.
export def release-title [date: string] { $"Looprails ($date)" }

# The newest looprail release in gh's release list, or "" when there is none.
export def last-release [releases: list] {
  let found = $releases | where {|r| $r.tagName | str starts-with $tag_prefix }
  if ($found | is-empty) { return "" }
  $found | sort-by createdAt | last | get tagName
}

# The next public Python version of DAY, given TAGS already released.
# TAGS are python-v names or bare versions. The first release of a day is
# DAY. The next is DAY.postN, one higher than the highest post of that day,
# and a bare DAY counts as zero. A version of another day, or a skipped
# post, fails. 2026.1.2 is not a prefix of 2026.1.20.
export def python-release-version [version: string, day: string, tags: list<string>] {
  if not ($day =~ '^[0-9]{4}\.[1-9][0-9]?\.[1-9][0-9]?$') {
    error make --unspanned { msg: $"($day) is not a commit day." }
  }
  if not ($version =~ '^[0-9]{4}\.[1-9][0-9]?\.[1-9][0-9]?(\.post[1-9][0-9]*)?$') {
    error make --unspanned { msg: $"($version) is not YYYY.M.D or YYYY.M.D.postN." }
  }
  let date = $version | str replace --regex '\.post[1-9][0-9]*$' ''
  if $date != $day {
    error make --unspanned { msg: $"($version) is not a release of ($day)." }
  }
  let numbers = $tags | each {|tag|
    let bare = $tag | str replace --regex '^python-v' ''
    if $bare == $day { return 0 }
    let prefix = $"($day).post"
    if not ($bare | str starts-with $prefix) { return null }
    let n = $bare | str replace $prefix ''
    if ($n =~ '^[1-9][0-9]*$') and ($bare == $"($prefix)($n)") { return ($n | into int) }
    null
  } | where {|n| $n != null }
  let next = if ($numbers | is-empty) { $day } else { $"($day).post(($numbers | math max) + 1)" }
  if $version != $next {
    error make --unspanned { msg: $"($version) is not the next Python release of ($day), which is ($next)." }
  }
  $version
}

# The YYYY.M.D date of COMMIT, in UTC, as nix/packages/version.nix makes it.
export def commit-date [top: path, commit: string] {
  let seconds = ^git -C $top log -1 --format=%ct $commit | str trim | into int
  $seconds * 1_000_000_000 | into datetime | date to-timezone UTC | format date "%Y.%-m.%-d"
}

# Today's YYYY.M.D date, in UTC.
def today [] { date now | date to-timezone UTC | format date "%Y.%-m.%-d" }

def on-main [top: path] {
  let branch = ^git -C $top branch --show-current | str trim
  if $branch != "main" {
    error make --unspanned { msg: $"Release from main; ($top) is on ($branch | default --empty 'a detached HEAD')." }
  }
}

# Fails unless TOP is on main with no uncommitted or untracked change.
export def release-ready [top: path] {
  on-main $top
  let dirty = ^git -C $top status --porcelain | str trim
  if ($dirty | is-not-empty) {
    error make --unspanned { msg: $"Commit or stash these changes before releasing:\n($dirty)" }
  }
}

def commit-of [top: path, ref: string] {
  let found = ^git -C $top rev-parse --verify --quiet $"($ref)^{commit}" | complete
  if $found.exit_code != 0 { error make --unspanned { msg: $"($ref) is not a commit." } }
  $found.stdout | str trim
}

# The release's base and whether looprail changed since it. The base is SINCE,
# else the last release TAG, else the first commit.
export def release-of [top: path, since: string, tag: string] {
  let base = if ($since | is-not-empty) {
    commit-of $top $since
  } else if ($tag | is-not-empty) {
    commit-of $top $tag
  } else {
    ^git -C $top rev-list --max-parents=0 HEAD | lines | last
  }
  let changed = (^git -C $top diff --quiet $base HEAD -- ...$release_paths | complete).exit_code != 0
  {
    previous: ($tag | default --empty "none")
    base: $base
    changed: $changed
    paths: $release_paths
  }
}

# Fails unless the checks workflow's latest run on a commit passed. RUNS are
# gh's runs of it on that commit, newest first.
export def checks-green [runs: list, commit: string] {
  let run = $runs | get --optional 0
  if $run == null {
    error make --unspanned { msg: $"The github workflow ($checks_workflow) has not run on the ($commit). Please wait for them to finish or skip." }
  }
  if $run.status != "completed" or $run.conclusion != "success" {
    let state = if $run.status == "completed" { $run.conclusion } else { $run.status }
    error make --unspanned { msg: $"($checks_workflow) on ($commit) is ($state), not green: ($run.url)" }
  }
}

# Fails when a release of one of DATES is in TAGS, the tags of the releases.
export def date-free [tags: list, dates: list] {
  let taken = $dates | uniq | where {|d| (release-tag $d) in $tags }
  if ($taken | is-not-empty) {
    error make --unspanned { msg: $"Looprails ($taken | str join ', ') is released already: one stable release a day." }
  }
}

# Check that main can be released, and find what changed since the last release.
#
# Fails unless the checkout is on main with nothing uncommitted. Fetches main
# and the tags and fast-forwards main. The base is SINCE when given, else the
# last published looprail release on GitHub, else the first commit. It stops,
# failing, when nothing under paths changed since the base, when today or
# HEAD's date has a release already, or when main-checks did not pass on HEAD.
# Prints {"previous", "base", "paths", "commit"}.
export def "main release check" [
  since: string = "" # the commit to release from, overriding the last release
] {
  let top = root
  release-ready $top
  git-locked -C $top fetch --quiet --tags origin | ignore
  git-locked -C $top merge --ff-only --quiet origin/main | ignore
  let commit = ^git -C $top rev-parse HEAD | str trim
  let releases = ^gh release list --exclude-drafts --limit 100 --json tagName,createdAt | from json
  let found = release-of $top $since (last-release $releases)
  if not $found.changed {
    error make --unspanned { msg: $"Nothing looprail is built or documented from changed since ($found.previous) \(($found.base)\): there is nothing to release." }
  }
  date-free ($releases | get tagName) [(today) (commit-date $top $commit)]
  let runs = ^gh run list --workflow $checks_workflow --commit $commit --limit 1 --json status,conclusion,url | from json
  checks-green $runs $commit
  print --stderr $"Releasing main at ($commit), since ($found.previous) \(($found.base)\)."
  $found | reject changed | insert commit $commit | to json --raw
}

# Commit what docs-sync changed on main, if anything, and push main.
export def "main release docs" [] {
  let top = root
  on-main $top
  ^git -C $top add --all
  if (^git -C $top diff --cached --quiet | complete).exit_code == 0 {
    print --stderr "The docs were current: nothing to commit."
    return
  }
  ^git -C $top commit --quiet --no-verify -m (commit-message $top "Sync the docs for the looprail release")
  git-locked -C $top push --quiet --no-verify origin main:refs/heads/main | ignore
  print --stderr $"Pushed main at (^git -C $top rev-parse --short HEAD | str trim)."
}

# The binaries and SHA256SUMS in DIR, the release package's output, in the
# targets' order. Fails on one that is missing.
export def release-files [dir: path, targets: list] {
  let files = $targets | each {|t| $dir | path join (binary-name $t) } | append ($dir | path join SHA256SUMS)
  let missing = $files | where {|f| not ($f | path exists) }
  if ($missing | is-not-empty) {
    error make --unspanned { msg: $"The release package lacks ($missing | each {|f| $f | path basename } | str join ', ')." }
  }
  $files
}

# Build the release package at HEAD and read its version.
#
# Fails unless the checkout is a clean main, the version a binary of it
# prints is a stable release version of HEAD, and no release of its date
# exists. Prints {"version", "date", "tag", "title", "commit", "dir", "sums"}:
# dir is the package's output, which holds the binaries and SHA256SUMS.
export def "main release build" [] {
  let top = root
  release-ready $top
  let commit = ^git -C $top rev-parse HEAD | str trim
  let dir = ^nix build --no-link --print-out-paths $"($top)#looprail-release" | lines | last
  let files = release-files $dir (release-targets $top)
  let binary = $dir | path join (binary-name (host-target))
  let version = binary-version (^$binary version)
  let date = release-version-of $version $commit
  let tags = ^gh release list --exclude-drafts --limit 100 --json tagName | from json | get tagName
  date-free $tags [$date]
  print --stderr $"Built looprail ($version) in ($dir)."
  {
    version: $version, date: $date, tag: (release-tag $date), title: (release-title $date)
    commit: $commit, dir: $dir, sums: (open --raw ($dir | path join SHA256SUMS))
  } | to json --raw
}

# The release's text: the favicon beside the release's name, then the notes.
export def release-body [repo: string, commit: string, date: string, notes: string] {
  let icon = $"<img src=\"($repo)/raw/($commit)/assets/favicon.svg\" alt=\"\" width=\"32\" height=\"32\" align=\"absmiddle\">"
  $"<h2>($icon) (release-title $date)</h2>\n\n($notes)"
}

# Publish the GitHub release of VERSION on HEAD, with the binaries in DIR.
#
# Fails unless HEAD is VERSION's commit. Creates the release with the tag
# looprail-<YYYY.M.D> on HEAD and the title Looprails <YYYY.M.D>, marked
# latest, with the binaries and SHA256SUMS attached and NOTES under the
# favicon and the name. Prints {"url", "tag"}.
export def "main release publish" [
  version: string # the version, from release build
  dir: path # the release package's output, from release build
  notes: string # the release notes, in Markdown
] {
  let top = root
  let commit = ^git -C $top rev-parse HEAD | str trim
  let date = release-version-of $version $commit
  let files = release-files $dir (release-targets $top)
  let repo = ^gh repo view --json url --jq .url | str trim
  let tag = release-tag $date
  (^gh release create $tag --target $commit --title (release-title $date)
    --notes (release-body $repo $commit $date $notes) --latest ...$files) | print --stderr
  { url: (^gh release view $tag --json url --jq .url | str trim), tag: $tag } | to json --raw
}
