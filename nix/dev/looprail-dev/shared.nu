# Helpers the looprail-dev commands share.

export def root [] { ^git rev-parse --show-toplevel | str trim }

export def go-dir [] { root | path join looprail }

# Compiles the pages' TypeScript in TOP's Go module, which every go build,
# vet, staticcheck and test of it needs first: Git tracks no compiled script.
export def go-generate [top: path] {
  cd ($top | path join looprail)
  ^go generate ./...
}

# The checkout's own temp folder: on disk under the user's cache folder rather
# than in the /tmp tmpfs, and short enough for Chromium's socket path, one per
# checkout.
export def scratch-dir [top: path] {
  let cache = $env.XDG_CACHE_HOME? | default ($env.HOME | path join .cache)
  $cache | path join lrt ($top | hash md5 | str substring 0..7)
}

# Makes the scratch folder of the checkout the command runs in, when it is not
# there yet, and points TMPDIR and GOTMPDIR at it, so go builds and Chromium keep
# their temp files there. Inside a looprail run, which sets
# LOOPRAIL_CURRENT_RUN_DIR for its steps, the run owns the temp folders: it
# leaves TMPDIR and GOTMPDIR as they are and makes no scratch folder. Outside a
# checkout it does nothing.
export def --env use-scratch-dir [] {
  if ($env.LOOPRAIL_CURRENT_RUN_DIR? | is-not-empty) { return }
  let top = ^git rev-parse --show-toplevel | complete
  if $top.exit_code != 0 { return }
  let dir = scratch-dir ($top.stdout | str trim)
  mkdir $dir
  $env.TMPDIR = $dir
  $env.GOTMPDIR = $dir
}

# The Nix files of the checkout at TOP, relative to it and sorted. Folders
# inside the checkout that hold no source of its own are skipped; TOP's own
# location never counts, so a worktree under .worktrees/ finds its files.
export def nix-files [top: path] {
  cd $top
  glob **/*.nix | path relative-to $top
  | where {|p| $p !~ '(^|/)(\.git|\.direnv|\.worktrees|\.tmp|vendor|result)/' }
  | sort
}

export const packages_file = "nix/dev/go-packages.toml"

# The value at KEY in TOP's packages file. It is read from the checkout every
# time, never from beside these sources, which in the store date from when the
# shell was built.
export def go-packages [top: path, ...key: string] {
  let file = $top | path join $packages_file
  if not ($file | path exists) {
    error make --unspanned { msg: $"($packages_file) is missing from ($top)." }
  }
  let data = try { open --raw $file | from toml } catch {|e|
    error make --unspanned { msg: $"($packages_file) is not valid TOML: ($e.msg)" }
  }
  let value = $data | get --optional ($key | into cell-path)
  if $value == null {
    error make --unspanned { msg: $"($packages_file) has no key ($key | str join '.')." }
  }
  $value
}

# Runs each named step, keeps going after a failure and fails at the end.
export def run-steps [steps: list<record<name: string, run: closure>>] {
  let failed = $steps | each {|s|
    print $"(ansi cyan_bold)==> ($s.name)(ansi reset)"
    try { do $s.run; null } catch {|e| print $"(ansi red)($s.name) failed: ($e.msg)(ansi reset)"; $s.name }
  } | compact
  if ($failed | is-not-empty) {
    error make --unspanned { msg: $"failed: ($failed | str join ', ')" }
  }
  print $"(ansi green_bold)ok(ansi reset)"
}

export def --wrapped git-files [top: path, ...args: string] {
  let result = ^git -C $top ...$args -z | complete
  if $result.exit_code != 0 { error make --unspanned { msg: $result.stderr } }
  $result.stdout | split row (char nul) | where {|p| $p != "" }
}

export def sanitize-branch [branch: string] {
  let name = $branch | str replace --all --regex '[^A-Za-z0-9._-]+' '-' | str replace --all --regex '^[-.]+|[-.]+$' ''
  if ($name | is-empty) {
    error make --unspanned { msg: $"($branch) has no characters a folder name can use" }
  }
  $name
}

export def merging [top: path] {
  (^git -C $top rev-parse -q --verify MERGE_HEAD | complete).exit_code == 0
}

# The merge-base with origin/main, or null when there is no origin/main. During
# an open merge it is taken with the merge's result, so merging origin/main
# makes it origin/main itself.
export def merge-base [top: path] {
  let heads = if (merging $top) { [HEAD MERGE_HEAD] } else { [HEAD] }
  let result = ^git -C $top merge-base origin/main ...$heads | complete
  if $result.exit_code == 0 { $result.stdout | str trim } else { null }
}

# The files changed since BASE, with the uncommitted and untracked ones.
export def changed-files [top: path, base: string] {
  (git-files $top diff --no-renames --name-only $base) ++ (git-files $top ls-files --others --exclude-standard) | uniq
}

# Runs git, and runs it again when another git process holds one of its locks,
# as tickets running at once in one repository do. Returns git's stdout.
export def --wrapped git-locked [...args: string] {
  for attempt in 1..6 {
    let result = ^git ...$args | complete
    print --stderr --no-newline $result.stderr
    if $result.exit_code == 0 { return $result.stdout }
    let locked = $result.stderr =~ '(?i)cannot lock|\.lock\b|another git process'
    if not $locked or $attempt == 6 {
      error make --unspanned { msg: $"git ($args | str join ' '): exit status ($result.exit_code)" }
    }
    sleep (random int 200..2000 | into duration --unit ms)
  }
}

export def failure-dir [top: path] { $top | path join .tmp checks }

def ticket-key [branch: string, name: string] { $"branch.($branch).($name)" }

# Records the ticket, issue NUMBER and its TITLE, that BRANCH is for, in the
# local git config, where commit-message finds it. It is kept with the branch's
# other settings, so a resumed run finds it, and goes when the branch does.
export def record-ticket [top: path, branch: string, number: int, title: string] {
  if ($title | str trim | is-empty) {
    error make --unspanned { msg: $"Issue #($number) needs a title to record on ($branch)." }
  }
  git-locked -C $top config --local (ticket-key $branch issueNumber) ($number | into string) | ignore
  git-locked -C $top config --local (ticket-key $branch issueTitle) $title | ignore
}

# Drops BRANCH's settings from the local git config, its recorded ticket with
# them, as `git branch -d` does; a branch with none is left alone.
export def drop-branch-config [top: path, branch: string] {
  let section = $"branch.($branch)"
  let keys = ^git -C $top config --local --name-only --get-regexp $"^($section | str replace --all --regex '[.^$*+?()\[\]{}|\\]' '\$0')\\." | complete
  if $keys.exit_code == 0 and ($keys.stdout | str trim | is-not-empty) {
    git-locked -C $top config --local --remove-section $section | ignore
  }
}

# The ticket record-ticket recorded for the branch TOP is on, as
# {number, title}, or null when there is none.
export def branch-ticket [top: path] {
  let branch = ^git -C $top branch --show-current | str trim
  if ($branch | is-empty) { return null }
  let number = ^git -C $top config --get (ticket-key $branch issueNumber) | complete
  let title = ^git -C $top config --get (ticket-key $branch issueTitle) | complete
  if $number.exit_code != 0 or $title.exit_code != 0 { return null }
  let number = $number.stdout | str trim
  let title = $title.stdout | str trim
  if $number !~ '^[0-9]+$' or ($title | is-empty) { return null }
  { number: ($number | into int), title: $title }
}

# The message of a commit looprail-dev makes in TOP with MESSAGE.
#
# On a branch with a recorded ticket it is `(issue-N): <title> - MESSAGE (#N)`,
# or `(issue-N): <title> (#N)` when MESSAGE is the title, and a MESSAGE that
# already starts with `(issue-N): ` is kept as it is, so nothing is prefixed
# twice. With no ticket recorded it is MESSAGE, ending with ` (#<issue>)` when
# --issue is given.
export def commit-message [
  top: path
  message: string
  --issue: int # the issue to name when the branch has no recorded ticket
] {
  let ticket = branch-ticket $top
  if $ticket == null {
    return (if $issue == null { $message } else { $"($message) \(#($issue)\)" })
  }
  let prefix = $"\(issue-($ticket.number)\): "
  if ($message | str starts-with $prefix) { return $message }
  let rest = if ($message | str trim) in ["" $ticket.title] { "" } else { $" - ($message)" }
  $"($prefix)($ticket.title)($rest) \(#($ticket.number)\)"
}

export def work-branch [top: path] {
  let branch = ^git -C $top branch --show-current | str trim
  if $branch in ["" "main"] {
    error make --unspanned { msg: $"($top) is not on a work branch; nothing is pushed." }
  }
  $branch
}

# Pushes the current branch to its own name on origin, never to main.
export def push-branch [top: path] {
  let branch = work-branch $top
  git-locked -C $top push --quiet --no-verify origin $"($branch):refs/heads/($branch)" | ignore
  print --stderr $"Pushed ($branch)."
}
