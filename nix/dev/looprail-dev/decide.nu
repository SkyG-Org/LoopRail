# What turns the Jev decision model's answers into what
# .agents/looprails/review.toml and docs-sync.toml act on: the cutoffs, the
# table that routes each category of review's audit to must_fix, optional_fix
# or ignore, the size limit above which a state is not sent to the model, the
# slice of the diff each of review's findings is audited with, and the quotes
# of each finding's evidence that cite finds in their source.
use cli.nu [no-command]
use looprail_state_handlers.nu [lr-get-state]
use scope.nu [generated-files]
use shared.nu [root]

# Commands that apply the cutoffs to the decision model's answers.
export def --wrapped "main decide" [...words: string] { no-command decide $words }

# Provisional until calibrated against past runs: a person replays past runs
# and sets these from what they show.
#
# The confidence below which the audit's ignore counts as optional_fix.
export const confidence_cutoff = 0.8
# The policy of what goes back to the coder: the route of each category the
# audit in .agents/looprails/review.toml can answer. must_fix goes back to the
# coder, optional_fix to a follow-up issue, and ignore is dropped. This is the
# only place a category's route is written, and its keys are the audit
# question's criteria.
export const audit_routes = {
  security: must_fix
  contract_break: must_fix
  acceptance_criteria_violation: must_fix
  bug: must_fix
  parity_drift: must_fix
  ux_regression: must_fix
  duplicate_code: must_fix
  scope_creep: must_fix
  docs_drift: must_fix
  missing_test: must_fix
  unlikely_edge: optional_fix
  design: optional_fix
  nit: optional_fix
  ignore: ignore
}
# The answer to "does this change make any doc out of date?" below which
# docs-sync skips its investigator.
export const docs_cutoff = 0.1
# The size, in bytes, above which a state is not sent to the decision model.
# From run planned-next-simple-9077b16467f5: every call whose diff was at
# most 80 KB passed, and every call with a diff of 102 KB or more failed with
# max_tokens_exceeded.
export const diff_limit = 80000
# The bytes of the audit's state in review.toml outside its references, the
# text around the task, the decisions, the finding and the diff, rounded up.
export const audit_state_overhead = 1000

# The size of TEXT in bytes.
def size-of [text: string] {
  $text | encode utf-8 | bytes length
}

# Whether DIFF is small enough to send to the decision model. Docs-sync's
# state is the diff alone, so this measures all it sends.
export def diff-fits [diff: string] {
  (size-of $diff) <= $diff_limit
}

# The sections of DIFF, one per file it changes, in order: each
# {paths, text}, where text is the section from its `diff --git` line, and
# paths the file's paths before and after, from that line and the ---, +++,
# rename and copy lines before its first hunk.
export def diff-sections [diff: string] {
  $diff | str replace --all --regex '(?m)^diff --git ' "\u{0}diff --git " | split row "\u{0}"
    | where {|t| $t | str starts-with "diff --git " }
    | each {|text|
      let head = $text | lines | take until {|l| ($l | str starts-with "@@") or ($l | str starts-with "GIT binary patch") }
      let from_header = $head.0 | parse --regex '^diff --git a/(?<a>.+) b/(?<b>.+)$' | each {|p| [$p.a $p.b] } | flatten
      let from_lines = $head | skip 1 | each {|l|
        $l | parse --regex '^(?:--- a/|\+\+\+ b/|rename from |rename to |copy from |copy to )(?<p>.+?)\t?$' | get p
      } | flatten
      { paths: ($from_header ++ $from_lines | uniq), text: $text }
    }
}

# PATH without a leading ./ or a trailing /.
def clean-path [path: string] {
  $path | str trim | str replace --regex '^(\./)+' '' | str replace --regex '/+$' ''
}

# Whether PATH is FILE, or lies in the folder FILE.
def path-under [path: string, file: string] {
  let file = clean-path $file
  ($file | is-not-empty) and ($path == $file or ($path | str starts-with $"($file)/"))
}

# Whether SECTION, one of diff-sections, is of a generated file. GENERATED
# is what generated-files gives.
def generated-section [section: record, generated: list] {
  $section.paths | any {|p| $generated | any {|g| path-under $p $g.path } }
}

# The diff the audit sees for a finding. DIFF is the review's diff, FILES the
# paths the finding lists, OTHERS the bytes of the rest of the audit's state
# (the task, the decisions and the finding), and GENERATED what
# generated-files gives, whose sections are always left out.
#
# Gives {diff, form}. diff is the sections of the files the finding lists,
# when the whole state then fits the size limit; failing that, as when the
# finding lists no file the diff changes, the whole diff, when the state then
# fits; else a line saying the diff is left out. form names which: slice,
# whole or left_out.
export def audit-slice [diff: string, files: list, others: int, generated: list] {
  let sections = diff-sections $diff | where {|s| not (generated-section $s $generated) }
  let fits = {|text| $others + $audit_state_overhead + (size-of $text) <= $diff_limit }
  let listed = $sections | where {|s| $s.paths | any {|p| $files | any {|f| path-under $p $f } } } | get text | str join
  if ($listed | is-not-empty) and (do $fits $listed) {
    return { diff: $listed, form: slice }
  }
  let whole = $sections | get text | str join
  if (do $fits $whole) {
    if ($whole | is-empty) {
      return { diff: "The diff changes only generated files, which are left out.", form: whole }
    }
    return { diff: $whole, form: whole }
  }
  {
    diff: $"The diff is (size-of $whole) bytes without its generated files, too big to send with the task, the decisions and the finding within the ($diff_limit)-byte limit, so it is left out. Judge the finding from the task, the decisions and the finding alone."
    form: left_out
  }
}

# Whether docs-sync runs its investigator for STALE, the decision model's
# answer from 0 to 1.
export def docs-investigate [stale: number] {
  $stale >= $docs_cutoff
}

# Whether ANSWER, the audit's, is a category audit_routes does not hold.
export def audit-unknown [answer: string] {
  ($answer | is-not-empty) and not ($answer in $audit_routes)
}

# The route audit_routes gives ANSWER, a category of the audit, at
# CONFIDENCE. An empty answer, as when a person skipped the audit's failure,
# and one the table does not hold are must_fix, so no finding is lost, and an
# ignore below the confidence cutoff is optional_fix.
export def audit-route [answer: string, confidence: number] {
  let route = $audit_routes | get --optional $answer | default must_fix
  if $route == ignore and $confidence < $confidence_cutoff { "optional_fix" } else { $route }
}

# ENTRIES, the audit's for_each entries ({title, body, audit,
# audit_confidence, files, evidence}), sorted by audit-route into {must_fix,
# optional_fix, ignore}, each a list of {title, body, category, files,
# evidence}, where category is the audit's answer, empty when it gave none,
# and files and evidence are empty when the entry has none. Every entry goes
# in exactly one.
export def audit-sort [entries: list] {
  let sorted = $entries | each {|e|
    let answer = $e.audit? | default ""
    let kind = audit-route $answer ($e.audit_confidence? | default 0)
    let item = {
      title: $e.title, body: $e.body, category: $answer
      files: ($e.files? | default []), evidence: ($e.evidence? | default [])
    }
    { kind: $kind, item: $item }
  }
  let of = {|kind| $sorted | where kind == $kind | get item }
  { must_fix: (do $of must_fix), optional_fix: (do $of optional_fix), ignore: (do $of ignore) }
}

# The sources a review finding's evidence may name, other than a file of the
# worktree: the texts review.toml's brief shows the reviewer between those
# markers.
export const cite_texts = [task summary decisions]

# TEXT with each run of whitespace made one space, and none at either end:
# what cite compares, so a quote matches across line breaks and indents.
export def cite-norm [text: string] {
  $text | str replace --all --regex '\s+' ' ' | str trim
}

# The largest file cite reads, and the longest quote it keeps, its whitespace
# collapsed: a quote shows a finding in a line or a few, and a longer one would
# swell the follow-up's comment past what GitHub takes.
export const cite_file_max = 1MB
export const cite_quote_max = 1000

# The file a SOURCE names, a path with an optional :line or :line-line, when
# it is a regular file under ROOT, reached only through real directories, that
# HEAD holds as a regular blob, mode 100644 or 100755, at exactly that path;
# else null. No link is followed: a path any of whose components, the last or
# one before it, is a link, tracked or not, names none, nor does a path HEAD
# holds as a link. An absolute path, one with an empty, . or .. component, one
# with a .git component anywhere, a file HEAD does not hold, such as an
# ignored .env, and one over cite_file_max name none.
export def cite-file [source: string, root: path] {
  let file = $source | str replace --regex '(:\d+([-:]\d+)?)$' ''
  let parts = $file | split row "/"
  if ($file | is-empty) or ($file | str starts-with "/") or ($parts | any {|p| $p in ["" "." ".."] or ($p | str lowercase) == ".git" }) {
    return null
  }
  let root = $root | path expand
  let types = $parts | enumerate | each {|p| $root | path join ($parts | first ($p.index + 1) | str join "/") | path type }
  if ($types | drop 1 | any {|t| $t != dir }) or ($types | last) != file {
    return null
  }
  let listed = ^git --literal-pathspecs -C $root ls-tree -z --full-tree HEAD -- $file | complete
  if $listed.exit_code != 0 {
    return null
  }
  let entries = $listed.stdout | split row (char nul) | where {|e| $e | is-not-empty }
  if ($entries | length) != 1 {
    return null
  }
  let entry = $entries.0 | parse --regex '^(?<mode>\d+) (?<type>\w+) \S+\t(?<path>.*)$'
  if ($entry | is-empty) or $entry.0.path != $file or $entry.0.type != blob or $entry.0.mode not-in ["100644" "100755"] {
    return null
  }
  let full = $root | path join $file
  if (ls --directory $full | get 0.size) > $cite_file_max {
    return null
  }
  $full
}

# The text of FILE, or null when it is not text: when it holds a NUL byte, as
# a binary file does, or does not decode as UTF-8.
def cite-text [file: path] {
  let raw = open --raw $file | into binary
  if ($raw | bytes index-of 0x[00]) >= 0 {
    return null
  }
  try { $raw | decode utf-8 } catch { null }
}

# The text of each source FINDINGS' evidence names, as a record from the
# source to its text with whitespace collapsed: TEXTS's for task, summary and
# decisions, and a file's under ROOT for a path:line. A source with no text,
# as a file that is not there, is left out.
export def cite-sources [findings: list, texts: record, root: path] {
  $findings | each {|f| $f.evidence? | default [] | get --optional source } | flatten | compact | uniq
    | each {|source|
      let text = if $source in $cite_texts {
        $texts | get --optional $source
      } else {
        let file = cite-file $source $root
        if $file == null { null } else { cite-text $file }
      }
      if $text == null { null } else { { source: $source, text: (cite-norm $text) } }
    }
    | compact | reduce --fold {} {|s, acc| $acc | insert $s.source $s.text }
}

# FINDINGS, the review's, each with only the evidence whose quote, its
# whitespace collapsed, is at most cite_quote_max characters long and occurs
# in the text SOURCES gives its source, and with
# its index in the list, from 0, by which sort finds it again. A finding keeps
# its place when no quote is left: it reaches the follow-up as no evidence
# found.
export def cite-findings [findings: list, sources: record] {
  $findings | enumerate | each {|f|
    let kept = $f.item.evidence? | default [] | where {|e|
      let quote = cite-norm ($e.quote? | default "")
      let text = $sources | get --optional ($e.source? | default "")
      let fits = ($quote | str length) <= $cite_quote_max
      ($quote | is-not-empty) and $fits and $text != null and ($text | str contains $quote)
    }
    $f.item | upsert files ($f.item.files? | default []) | upsert evidence $kept | upsert index $f.index
  }
}

# The diff in the file PATCH for docs-sync.toml.
#
# Prints {"diff": <the diff>, "fits": <whether it is at most the size limit,
# so the decision model is asked about it>}. Docs-sync's state is the diff
# alone, generated files and all.
export def "main decide diff" [
  patch: path # the file that holds the diff
] {
  let diff = open --raw $patch | decode utf-8
  { diff: $diff, fits: (diff-fits $diff) } | to json --raw
}

# The diff in the file PATCH for review.toml.
#
# Copies PATCH to a new file in the run folder, $LOOPRAIL_CURRENT_RUN_DIR, for
# audit-slice to read, and prints {"diff": <the diff>, "patch": <that file's
# path>}.
export def "main decide review-diff" [
  patch: path # the file that holds the diff
] {
  let dir = $env.LOOPRAIL_CURRENT_RUN_DIR? | default ""
  if ($dir | is-empty) {
    error make --unspanned { msg: "Set LOOPRAIL_CURRENT_RUN_DIR to the run folder, as a looprail's shell step does." }
  }
  let copy = ^mktemp -p $dir review-XXXXXX.patch | str trim
  cp --force $patch $copy
  { diff: (open --raw $copy | decode utf-8), patch: $copy } | to json --raw
}

# The diff the audit sees for one of review.toml's findings.
#
# Review.toml runs this once per finding. Its title and body come in
# FINDING_TITLE and FINDING_BODY, and the task and the decisions the audit's
# state holds in AUDIT_TASK and AUDIT_DECISIONS. Prints {"audit_diff": <the
# diff>}. The diff is the sections of the FILES the finding lists, without
# generated files, when the audit's whole state then fits the size limit;
# failing that, or when it lists no file the diff changes, the whole diff
# without generated files, when the state then fits; else a line saying the
# diff is left out. The generated files are those
# nix/dev/generated-files.toml lists. Logs which it chose to stderr.
export def "main decide audit-slice" [
  patch: path # the file that holds the review's diff, from review-diff
  ...files: string # the repo-relative paths the finding lists, after --
] {
  let title = $env.FINDING_TITLE? | default ""
  let body = $env.FINDING_BODY? | default ""
  if ($title | is-empty) or ($body | is-empty) {
    error make --unspanned { msg: "Set FINDING_TITLE and FINDING_BODY to the finding's title and body." }
  }
  let others = [$title $body ($files | to json --raw) ($env.AUDIT_TASK? | default "") ($env.AUDIT_DECISIONS? | default "")]
    | each {|t| size-of $t } | math sum
  let diff = open --raw $patch | decode utf-8
  let slice = audit-slice $diff $files $others (generated-files (root))
  let what = match $slice.form {
    slice => "the sections of the files it lists"
    whole => "the whole diff without generated files"
    _ => "no diff, which is too big"
  }
  print --stderr $"Audits with ($what), (size-of $slice.diff) bytes: ($title)"
  { audit_diff: $slice.diff } | to json --raw
}

# Keep in each of review.toml's findings only the evidence found in the
# source it names.
#
# A looprail cannot hand a shell step a list of objects, so the findings come
# from the run state's findings, which the review step sets, in
# $LOOPRAIL_STATE. A source is task, summary or decisions, whose texts come in
# CITE_TASK, CITE_SUMMARY and CITE_DECISIONS, the last the JSON list of
# {question, answer} review takes, or a path:line of the worktree, the
# directory this runs in. A quote is kept when it occurs, its whitespace
# collapsed, in its source's text, whatever the line; for a file, anywhere in
# it as the worktree holds it now. A file is a source only when it is text,
# within cite_file_max, and a regular blob at exactly that path in HEAD,
# reached through no link, so never a link, .git or an untracked file such as
# .env; a quote over cite_quote_max is dropped. Prints
# {"findings"}, each finding with the evidence kept and its index, and logs
# to stderr each quote it drops.
export def "main decide cite" [] {
  let findings = lr-get-state findings | default []
  let decisions = $env.CITE_DECISIONS? | default "" | if ($in | is-empty) { [] } else { $in | from json | default [] }
  let texts = {
    task: ($env.CITE_TASK? | default "")
    summary: ($env.CITE_SUMMARY? | default "")
    decisions: ($decisions | each {|d| $"($d.question? | default '')\n($d.answer? | default '')" } | str join "\n")
  }
  let cited = cite-findings $findings (cite-sources $findings $texts $env.PWD)
  for pair in ($findings | zip $cited) {
    let dropped = ($pair.0.evidence? | default [] | length) - ($pair.1.evidence | length)
    if $dropped > 0 {
      print --stderr $"Dropped ($dropped) quotes not found in their source: ($pair.1.title)"
    }
  }
  { findings: $cited } | to json --raw
}

# Sort one finding into must_fix or optional_fix by the route audit_routes
# gives the audit's answer, its category.
#
# A looprail cannot hand a shell step a list of objects, so review.toml runs
# this once per entry of the audit, with its fields. The finding's title and
# body come in FINDING_TITLE and FINDING_BODY, and with --finding its files
# and evidence come from the finding of that index in the run state's
# findings, which cite sets, in $LOOPRAIL_STATE. With no --answer, as for a
# finding whose audit a person skipped, or with one audit_routes does not
# hold, it is must_fix. Prints {"must_fix", "optional_fix"}, each a list of
# {"title", "body", "category", "files", "evidence"} holding the finding or
# nothing, and prints an ignored, unanswered or unknown finding to stderr,
# for the step's log.
export def "main decide audit" [
  --answer: string = "" # the decision model's answer, one of the categories of audit_routes; none when it gave none
  --confidence: number = 0 # how sure it is of the answer, from 0 to 1
  --finding: int # the finding's index in the run state's findings, whose files and evidence it keeps; none keeps none
] {
  let title = $env.FINDING_TITLE? | default ""
  let body = $env.FINDING_BODY? | default ""
  if ($title | is-empty) or ($body | is-empty) {
    error make --unspanned { msg: "Set FINDING_TITLE and FINDING_BODY to the finding's title and body." }
  }
  let found = if $finding == null { {} } else {
    let findings = lr-get-state findings | default []
    if $finding < 0 or $finding >= ($findings | length) {
      error make --unspanned { msg: $"The run state's findings hold no finding ($finding)." }
    }
    $findings | get $finding
  }
  let entry = {
    title: $title, body: $body, audit: $answer, audit_confidence: $confidence
    files: ($found.files? | default []), evidence: ($found.evidence? | default [])
  }
  let sorted = audit-sort [$entry]
  for f in $sorted.ignore {
    print --stderr $"Ignored, with a confidence of ($confidence): ($f.title)\n($f.body)"
  }
  if ($answer | is-empty) {
    print --stderr $"Unanswered by the audit, so it is must_fix: ($title)"
  }
  if (audit-unknown $answer) {
    print --stderr $"The audit answered ($answer), which audit_routes does not hold, so it is must_fix: ($title)"
  }
  $sorted | reject ignore | to json --raw
}

# Whether docs-sync runs its investigator, from the run state's stale.
#
# Prints {"investigate": <whether stale is at least the docs cutoff>}. A
# skipped decision step leaves stale at its default, 1, so a diff over the
# size limit is investigated.
export def "main decide docs" [] {
  { investigate: (docs-investigate (lr-get-state stale)) } | to json --raw
}
