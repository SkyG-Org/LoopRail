# Releasing looprail from main: what changed since the last release, the
# static binaries, and the GitHub release.
use shared.nu *

# Commands for releasing looprail from main.
export def "main release" [] { help main release }

# What looprail is built or documented from. A change anywhere else needs no release.
export const release_paths = [looprail docs/looprail-install.md flake.nix flake.lock nix]

def release-targets [] { open ((root) | path join nix packages release-targets.json) }

export def dist-dir [top: path] { $top | path join .tmp release dist }

export def binary-name [target: record] { $"looprail-($target.os)-($target.arch)" }

# The newest published looprail release in gh's release list, or "" when there is none.
export def last-release [releases: list] {
  let found = $releases | where {|r| $r.tagName | str starts-with "looprail-" }
  if ($found | is-empty) { return "" }
  $found | sort-by createdAt | last | get tagName
}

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
    paths: ($release_paths | str join " ")
    docs: (if $changed { [{ against: $base }] } else { [] })
  }
}

# Find the last looprail release and say whether looprail changed on main since it.
#
# Fails unless the checkout is on main with nothing uncommitted. Fetches main
# and the tags and fast-forwards main. The base is SINCE when given, else the
# last published looprail release on GitHub, else the first commit. Prints
# {"previous", "base", "changed", "paths", "docs"}: docs holds one docs-sync
# item against the base when anything under paths changed, and is empty otherwise.
export def "main release check" [
  since: string = "" # the commit to release from, overriding the last release
] {
  let top = root
  release-ready $top
  git-locked -C $top fetch --quiet --tags origin | ignore
  update-main
  let releases = ^gh release list --exclude-drafts --limit 100 --json tagName,createdAt | from json
  let found = release-of $top $since (last-release $releases)
  print --stderr $"Last release: ($found.previous), base ($found.base), looprail changed: ($found.changed)."
  $found | to json --raw
}

# Commit what docs-sync changed on main, if anything, and push main.
export def "main release docs" [] {
  let top = root
  on-main $top
  commit-all "Sync the docs for the looprail release"
  git-locked -C $top push --quiet --no-verify origin main:refs/heads/main | ignore
  print --stderr "Pushed main."
}

# Fails unless VERSION is a release version of COMMIT: from a clean tree, ending in its short sha.
export def release-version-of [version: string, commit: string] {
  let parts = $version | split row "-"
  if ($parts | length) != 3 or not ($commit | str starts-with ($parts | last)) {
    error make --unspanned { msg: $"($version) is not a release version of ($commit)." }
  }
  $version
}

# The binary's version in what `looprail version` prints: its first word, before the spec version.
export def binary-version [printed: string] {
  $printed | str trim | split row " " | first
}

# Build looprail with Nix at HEAD and read its version.
#
# The version is the binary's version that `looprail version` prints, as
# nix/packages/version.nix makes it. Prints {"version", "targets"}:
# the targets as {"os", "arch"} items for release build.
export def "main release version" [] {
  let top = root
  let out = ^nix build --no-link --print-out-paths $"($top)#looprail" | lines | last
  let commit = ^git -C $top rev-parse HEAD | str trim
  let version = release-version-of (binary-version (^$"($out)/bin/looprail" version)) $commit
  print --stderr $"looprail ($version)"
  { version: $version, targets: (release-targets) } | to json --raw
}

# Build the static looprail binary for OS and ARCH.
#
# Writes .tmp/release/dist/looprail-<os>-<arch>, built with VERSION as its version.
export def "main release build" [
  os: string # GOOS, such as linux or darwin
  arch: string # GOARCH, such as amd64 or arm64
  version: string # the version, from release version
] {
  let top = root
  let target = go-packages $top binary
  let dir = dist-dir $top
  mkdir $dir
  let out = $dir | path join (binary-name { os: $os, arch: $arch })
  with-env { CGO_ENABLED: "0", GOOS: $os, GOARCH: $arch } {
    ^go -C (go-dir) build -trimpath -ldflags $"-s -w -X main.version=($version)" -o $out $target
  }
  print --stderr $"Built ($out)."
}

# Write DIR/SHA256SUMS for the target binaries, as sha256sum prints them. Returns the files to upload.
export def write-sums [dir: path] {
  let files = (release-targets) | each {|t| $dir | path join (binary-name $t) }
  let missing = $files | where {|f| not ($f | path exists) }
  if ($missing | is-not-empty) {
    error make --unspanned { msg: $"Not built: ($missing | str join ', ')" }
  }
  let sums = $dir | path join SHA256SUMS
  $files | each {|f| $"(open --raw $f | hash sha256)  ($f | path basename)\n" } | str join | save --raw --force $sums
  $files | append $sums
}

# The release's text: the LoopRails picture at COMMIT, then the notes.
export def release-body [repo: string, commit: string, notes: string] {
  $"![LoopRails]\(($repo)/raw/($commit)/assets/looprails.svg\)\n\n($notes)"
}

# Publish the GitHub release looprail-<version> on HEAD, with the binaries.
#
# Fails unless HEAD is VERSION's commit. Writes SHA256SUMS next to the
# binaries release build wrote, and creates the release, marked latest, with
# NOTES under the LoopRails picture. Prints {"url": <the release's URL>}.
export def "main release publish" [
  version: string # the version, from release version
  notes: string # the release notes, in Markdown
] {
  let top = root
  let commit = ^git -C $top rev-parse HEAD | str trim
  release-version-of $version $commit | ignore
  let files = write-sums (dist-dir $top)
  let repo = ^gh repo view --json url --jq .url | str trim
  let tag = $"looprail-($version)"
  (^gh release create $tag --target $commit --title $"looprail ($version)"
    --notes (release-body $repo $commit $notes) --latest ...$files) | print --stderr
  { url: (^gh release view $tag --json url --jq .url | str trim) } | to json --raw
}
