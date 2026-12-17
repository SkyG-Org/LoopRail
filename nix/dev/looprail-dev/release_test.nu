# Regression tests for the release commands of release.toml and the version
# forms of nix/packages/version.nix, run by `looprail-dev check tooling`.
use std/assert
use release.nu *

const looprail_dev = path self | path dirname

def repo [] {
  let dir = ^mktemp -d -t looprail-release-test.XXXXXX | str trim
  ^git -C $dir init -q -b main
  ^git -C $dir config user.email test@example.com
  ^git -C $dir config user.name test
  "committed\n" | save ($dir | path join file.txt)
  ^git -C $dir add file.txt
  ^git -C $dir commit -q -m init
  $dir
}

# The versions version.nix gives a flake of DATE, its lastModifiedDate, and the
# rev fields of REV, such as shortRev or dirtyShortRev. An empty REV is no rev.
def versions-with [date: string, rev: record] {
  let file = $looprail_dev | path join .. .. packages version.nix | path expand
  let body = $rev | columns | each {|key| $"($key) = \"($rev | get $key)\";" } | str join " "
  let expr = $"builtins.toJSON \(import ($file) { lastModifiedDate = \"($date)\"; ($body) }\)"
  ^nix eval --impure --raw --expr $expr | from json
}

def versions-of [date: string, rev: string] {
  versions-with $date { shortRev: $rev }
}

def "test both version forms are semver with no leading zeros, and dev sorts below stable" [] {
  let v = versions-of "20260102030405" "e67c989"
  assert equal $v.stable "2026.1.2+e67c989"
  assert equal $v.dev "2026.1.2-dev+e67c989"
  let late = versions-of "20261211235959" "e67c989"
  assert equal $late.stable "2026.12.11+e67c989"
  for version in [$v.stable $v.dev $late.stable $late.dev] { semver $version | ignore }
  assert equal (semver-compare $v.dev $v.stable) (-1) "the dev form of a date sorts below its stable form"
  assert equal (semver-compare $v.stable $late.dev) (-1) "a later date sorts above, dev or not"
  assert equal (semver-compare "2026.1.2+aaaaaaa" "2026.1.2+bbbbbbb") 0 "the commit does not count"
  assert error { semver "2026.01.02+e67c989" }
  assert error { semver "2026.11.24-145529-e0fc31b+" }
  assert equal $v.python "2026.1.2.dev0+ge67c989"
  let dirty = versions-with "20260102030405" { dirtyShortRev: "e67c989-dirty" }
  assert equal $dirty.stable "2026.1.2+e67c989-dirty"
  assert equal $dirty.python "2026.1.2.dev0+ge67c989.dirty"
  let none = versions-with "20260102030405" {}
  assert equal $none.stable "2026.1.2+dirty"
  assert equal $none.python "2026.1.2.dev0+dirty"
}

def "test a python release is the next post of the commit day" [] {
  let top = repo
  with-env { GIT_AUTHOR_DATE: "2026-01-02T03:04:05Z", GIT_COMMITTER_DATE: "2026-01-02T03:04:05Z" } {
    ^git -C $top commit --allow-empty -q -m dated
  }
  let day = commit-date $top HEAD
  assert equal $day "2026.1.2"
  assert equal (python-release-version "2026.1.2" $day []) "2026.1.2"
  assert equal (python-release-version "2026.1.2.post1" $day ["python-v2026.1.2"]) "2026.1.2.post1"
  assert equal (python-release-version "2026.1.2.post2" $day ["2026.1.2" "python-v2026.1.2.post1"]) "2026.1.2.post2"
  assert equal (python-release-version "2026.1.20" "2026.1.20" ["python-v2026.1.2" "python-v2026.1.2.post1"]) "2026.1.20"
  assert error { python-release-version "2026.1.2.post5" $day ["2026.1.2"] }
  assert error { python-release-version "2026.1.3" $day [] }
  assert error { python-release-version "2026.1.2.post1" $day [] }
  assert error { python-release-version "2026.1.20" $day [] }
  assert error { python-release-version "2026.01.02" $day [] }
  rm --recursive --force $top
}

def "test only a stable version of HEAD is a release version" [] {
  let commit = "e67c989aaaabbbbccccddddeeeeffff000011112"
  assert equal (release-version-of "2026.12.2+e67c989" $commit) "2026.12.2"
  assert error { release-version-of "2026.12.2-dev+e67c989" $commit }
  assert error { release-version-of "2026.12.2+e67c989-dirty" $commit }
  assert error { release-version-of "2026.12.2+0000000" $commit }
  assert error { release-version-of "2026.12.2" $commit }
  assert error { release-version-of "dev" $commit }
  assert equal (binary-version "2026.12.2+e67c989 (spec 1.0.0)\n") "2026.12.2+e67c989"
  assert equal (release-tag "2026.12.2") "looprail-2026.12.2"
  assert equal (release-title "2026.12.2") "Looprails 2026.12.2"
}

def "test check finds the last release, what changed since it, and stops on a released date or red checks" [] {
  let releases = [
    { tagName: "looprail-2026.12.1", createdAt: "2026-12-01T10:00:00Z" }
    { tagName: "other-1", createdAt: "2026-12-02T10:00:00Z" }
    { tagName: "looprail-2026.11.24-145529-e0fc31b", createdAt: "2026-11-24T10:00:00Z" }
  ]
  assert equal (last-release $releases) "looprail-2026.12.1"
  assert equal (last-release []) ""

  let top = repo
  release-ready $top
  ^git -C $top tag looprail-1
  let first = ^git -C $top rev-parse HEAD | str trim
  assert equal (release-of $top "" looprail-1).changed false
  "outside\n" | save ($top | path join notes.txt)
  ^git -C $top add notes.txt
  ^git -C $top commit -q -m outside
  assert equal (release-of $top "" looprail-1).changed false "a change outside the release paths needs no release"
  mkdir ($top | path join docs)
  "doc\n" | save ($top | path join docs page.md)
  ^git -C $top add docs
  ^git -C $top commit -q -m docs
  let found = release-of $top "" looprail-1
  assert equal $found.changed true
  assert equal $found.base $first
  assert equal $found.previous looprail-1
  assert equal ($found | columns | sort) [base changed paths previous]
  assert equal (release-of $top "" "").previous none
  assert equal (release-of $top HEAD looprail-1).changed false
  assert error { release-of $top nope "" }
  "dirty\n" | save --force ($top | path join file.txt)
  assert error { release-ready $top }
  ^git -C $top checkout -q -- file.txt
  ^git -C $top switch -q -c work
  assert error { release-ready $top }
  rm --recursive --force $top

  date-free ["looprail-2026.12.1"] ["2026.12.2" "2026.12.2"]
  assert error { date-free ["looprail-2026.12.1"] ["2026.12.2" "2026.12.1"] }
  checks-green [{ status: completed, conclusion: success, url: u }] abc
  assert error { checks-green [] abc }
  assert error { checks-green [{ status: in_progress, conclusion: "", url: u }] abc }
  assert error { checks-green [{ status: completed, conclusion: failure, url: u }] abc }
  assert error { checks-green [{ status: completed, conclusion: cancelled, url: u }] abc }
}

def "test release docs commits and pushes main only when the docs changed" [] {
  let top = repo
  let origin = ^mktemp -d -t looprail-release-origin.XXXXXX | str trim
  ^git -C $top clone -q --bare $top $origin
  ^git -C $top remote add origin $origin
  ^git -C $top fetch -q origin
  let before = ^git -C $top rev-parse HEAD | str trim
  do { cd $top; main release docs }
  assert equal (^git -C $top rev-parse HEAD | str trim) $before "current docs make no commit"
  "synced\n" | save --force ($top | path join file.txt)
  do { cd $top; main release docs }
  assert equal (^git -C $top log -1 --format=%s | str trim) "Sync the docs for the looprail release"
  assert equal (^git -C $origin rev-parse main | str trim) (^git -C $top rev-parse HEAD | str trim)
  ^git -C $top switch -q -c work
  assert error { do { cd $top; main release docs } }
  rm --recursive --force $top $origin
}

def "test publishing needs every binary and SHA256SUMS, and the body opens with the favicon" [] {
  let dir = ^mktemp -d -t looprail-release-dist.XXXXXX | str trim
  let targets = [{ os: linux, arch: amd64 } { os: darwin, arch: arm64 }]
  "bin\n" | save ($dir | path join looprail-linux-amd64)
  assert error { release-files $dir $targets }
  "bin\n" | save ($dir | path join looprail-darwin-arm64)
  assert error { release-files $dir $targets }
  "sums\n" | save ($dir | path join SHA256SUMS)
  assert equal (release-files $dir $targets | each {|f| $f | path basename }) [looprail-linux-amd64 looprail-darwin-arm64 SHA256SUMS]
  rm --recursive --force $dir
  let targets_file = $looprail_dev | path join .. .. packages release-targets.json
  assert ((host-target) in (open $targets_file)) "this machine's target is not a release target"
  let body = release-body "https://github.com/o/r" abc "2026.12.2" "## Features"
  assert ($body | str starts-with "<h2><img src=\"https://github.com/o/r/raw/abc/assets/favicon.svg\"") "the body does not open with the favicon"
  assert str contains ($body | lines | first) "Looprails 2026.12.2"
  assert ($body | str ends-with "\n\n## Features")
}

def main [] {
  let tests = [
    { name: "both version forms are semver with no leading zeros, and dev sorts below stable", run: { test both version forms are semver with no leading zeros, and dev sorts below stable } }
    { name: "a python release is the next post of the commit day", run: { test a python release is the next post of the commit day } }
    { name: "only a stable version of HEAD is a release version", run: { test only a stable version of HEAD is a release version } }
    { name: "check finds the last release, what changed since it, and stops on a released date or red checks", run: { test check finds the last release, what changed since it, and stops on a released date or red checks } }
    { name: "release docs commits and pushes main only when the docs changed", run: { test release docs commits and pushes main only when the docs changed } }
    { name: "publishing needs every binary and SHA256SUMS, and the body opens with the favicon", run: { test publishing needs every binary and SHA256SUMS, and the body opens with the favicon } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
