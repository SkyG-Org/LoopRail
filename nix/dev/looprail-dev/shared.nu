# Helpers the looprail-dev commands share.

export def root [] { ^git rev-parse --show-toplevel | str trim }

export def go-dir [] { root | path join looprail }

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

# The run state, the JSON object $LOOPRAIL_STATE names in a looprail shell
# step or gate, or {} outside one and for a looprail that declares none.
export def run-state [] {
  let file = $env.LOOPRAIL_STATE? | default ""
  let text = if ($file | is-not-empty) and ($file | path exists) { open --raw $file | str trim } else { "" }
  if ($text | is-empty) { {} } else { $text | from json }
}

# The run state's value NAME, or null when the state lacks it.
export def state-get [name: string] { run-state | get --optional $name }

# The run state's value NAME. Fails, saying WHAT should have set it, when the
# state lacks it, as it does outside the looprail step that needs it.
export def state-need [name: string, what: string] {
  let value = state-get $name
  if $value == null {
    error make --unspanned { msg: $"The run state has no ($name): ($what). Run this in the looprail step that needs it." }
  }
  $value
}

# Whether VALUE is a list or a table.
def list-value [value: any] { ($value | describe) =~ '^(list|table)' }

# Set the run state's value NAME to VALUE, as a NAME=<value> line in
# $LOOPRAIL_STATE_UPDATES, in a looprail shell step whose looprail declares
# it: a list as JSON, any other value as its text, which must be one line.
# The step's next run entry sees it once this one exits 0. Outside such a
# step it does nothing.
export def state-set [name: string, value: any] {
  let updates = $env.LOOPRAIL_STATE_UPDATES? | default ""
  if ($updates | is-empty) { return }
  let text = if (list-value $value) { $value | to json --raw } else { $value | into string }
  if ($text | str contains "\n") {
    error make --unspanned { msg: $"The state ($name) is set as one line of text; hold text of several lines in a list." }
  }
  $"($name)=($text)\n" | save --raw --append $updates
}

# Append ENTRIES to the run state's list NAME, as KEY+=<json> lines in
# $LOOPRAIL_STATE_UPDATES, in a looprail shell step whose looprail declares
# it. An entry the list holds already in $LOOPRAIL_STATE is left out, so a
# step run again records nothing twice. Outside such a step it does nothing.
export def state-append [name: string, entries: list] {
  let updates = $env.LOOPRAIL_STATE_UPDATES? | default ""
  if ($updates | is-empty) { return }
  let held = state-get $name | default [] | each {|h| if ($h | describe) =~ '^record' { $h | sort } else { $h } }
  # A re-run of `parallel merge` on the same open merge reports the same
  # conflict again, which must not be recorded twice.
  let lines = $entries | where {|e| (if ($e | describe) =~ '^record' { $e | sort } else { $e }) not-in $held } | each {|e| $"($name)+=($e | to json --raw)\n" } | str join
  $lines | save --raw --append $updates
}

# Fail with PROBLEMS, a list of what is wrong, under the line WHAT, when it
# is not empty. A step records the problems in the state with one run entry
# and fails with them in the next, since a failed entry's state updates are
# never applied.
export def fail-on [what: string, problems: list] {
  if ($problems | is-empty) { return }
  error make --unspanned { msg: ([$what ...($problems | each {|p| $"- ($p)" })] | str join "\n") }
}

# Whether VALUE is a record whose FIELDS are all strings.
export def record-of [value: any, fields: list<string>] {
  ($value | describe) =~ '^record' and ($fields | all {|f| ($value | get --optional $f | describe) == "string" })
}

# The text of VALUE as JSON, cut to 200 characters, to name it in an error.
export def json-cut [value: any] {
  let text = $value | to json --raw
  if ($text | str length) > 200 { $"($text | str substring 0..199)…" } else { $text }
}

# The failed checks of this round, as {name, report} entries: FOUND is the
# run state's failures, which `check <name> --state` appends to and `check
# list --state` empties. Null is none. Fails, naming the entry, when FOUND is
# not a list or an entry is not a record with a string name and report.
export def check-failures [found: any] {
  if $found == null { return [] }
  if not (list-value $found) {
    error make --unspanned { msg: $"The check failures must be a list, not ($found | describe): (json-cut $found)" }
  }
  for e in ($found | enumerate) {
    if not (record-of $e.item [name report]) {
      error make --unspanned { msg: $"The check failure ($e.index) is not a record with a string name and report: (json-cut $e.item)" }
    }
  }
  $found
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

# The tree of the checkout as it is now, untracked files included and ignored
# ones left out. It goes through a copy of the index, so the real one is untouched.
export def snapshot [top: path] {
  let index = ^mktemp -t looprail-index.XXXXXX | str trim
  let real = ^git -C $top rev-parse --path-format=absolute --git-path index | str trim
  if ($real | path exists) { cp --force $real $index } else { rm --force $index }
  let tree = with-env { GIT_INDEX_FILE: $index } {
    ^git -C $top add --all
    ^git -C $top write-tree | str trim
  }
  rm --force $index
  $tree
}

# Where `looprail-dev check` leaves each failed check's output for a person.
# No looprail step reads it: the checks looprail keeps its failures in its
# state.
export def failure-dir [top: path] { $top | path join .tmp checks }

export def findings-file [top: path] { $top | path join .tmp review findings.md }

# The checkout's own temp folder, which `task init` makes: on disk under the
# user's cache folder rather than in the /tmp tmpfs, and short enough for
# Chromium's socket path, one per checkout.
export def scratch-dir [top: path] {
  let cache = $env.XDG_CACHE_HOME? | default ($env.HOME | path join .cache)
  $cache | path join lrt ($top | hash md5 | str substring 0..7)
}

# Points TMPDIR and GOTMPDIR at the scratch folder of the checkout the command
# runs in, when `task init` made one.
export def --env use-scratch-dir [] {
  let top = ^git rev-parse --show-toplevel | complete
  if $top.exit_code != 0 { return }
  let dir = scratch-dir ($top.stdout | str trim)
  if ($dir | path exists) {
    $env.TMPDIR = $dir
    $env.GOTMPDIR = $dir
  }
}

# The branch as one folder name: every run of characters other than letters,
# digits, dots, dashes and underscores becomes a dash, with no dashes or dots
# at either end, so feature/123/live-trace becomes feature-123-live-trace.
export def sanitize-branch [branch: string] {
  let name = $branch | str replace --all --regex '[^A-Za-z0-9._-]+' '-' | str replace --all --regex '^[-.]+|[-.]+$' ''
  if ($name | is-empty) {
    error make --unspanned { msg: $"($branch) has no characters a folder name can use" }
  }
  $name
}

export def work-branch [top: path] {
  let branch = ^git -C $top branch --show-current | str trim
  if $branch in ["" "main"] {
    error make --unspanned { msg: $"($top) is not on a work branch; nothing is pushed." }
  }
  $branch
}

# Push the current branch to its own name on origin, never to main.
export def push-branch [top: path] {
  let branch = work-branch $top
  git-locked -C $top push --quiet --no-verify origin $"($branch):refs/heads/($branch)" | ignore
  print --stderr $"Pushed ($branch)."
}

# Pushes the branch and opens a draft pull request for it into main, or keeps
# the open one it already has. Returns the pull request's URL. A branch with
# no commit beyond origin/main fails, since GitHub opens no pull request for it.
export def open-draft-pr [top: path, title: string, body: string] {
  let branch = work-branch $top
  if (^git -C $top rev-list --count origin/main..HEAD | str trim) == "0" {
    error make --unspanned { msg: $"($branch) has no commit beyond origin/main, so there is nothing for a pull request." }
  }
  push-branch $top
  let existing = ^gh pr view $branch --json url,state | complete
  if $existing.exit_code == 0 and ($existing.stdout | from json | get state) == "OPEN" {
    return ($existing.stdout | from json | get url)
  }
  ^gh pr create --draft --base main --head $branch --title $title --body $body | str trim | lines | last
}

# Fetches main and brings the local main up to origin/main, fast-forward only.
export def update-main [] {
  let top = root
  git-locked -C $top fetch --quiet origin main | ignore
  let current = ^git -C $top branch --show-current | str trim
  if $current == "main" {
    git-locked -C $top merge --ff-only --quiet origin/main | ignore
  } else {
    git-locked -C $top fetch --quiet origin main:main | ignore
  }
  print --stderr $"main is at (^git -C $top rev-parse --short main | str trim)."
}

# Commits everything in the checkout with MESSAGE, when anything changed, and
# with --push pushes the branch afterwards, refusing on main before committing.
export def commit-all [message: string, --issue: int, --push] {
  let top = root
  if $push { work-branch $top | ignore }
  let message = if $issue == null { $message } else { $"($message) \(#($issue)\)" }
  ^git -C $top add --all
  if (^git -C $top diff --cached --quiet | complete).exit_code == 0 {
    print "Nothing to commit."
  } else {
    ^git -C $top commit --quiet --no-verify -m $message
    print (^git -C $top log -1 --oneline | str trim)
  }
  if $push { push-branch $top }
}
