# The cutoffs that turn the Jev decision model's answers into what
# .agents/looprails/review.toml and docs-sync.toml act on, the size limit
# above which a state is not sent to it, and the slice of the diff each of
# review's findings is audited with.
use looprail_state_handlers.nu [lr-get-state]
use scope.nu [generated-files]
use shared.nu [root]

# Commands that apply the cutoffs to the decision model's answers.
export def "main decide" [] { help main decide }

# Provisional until calibrated against past runs: a person replays past runs
# and sets these from what they show.
#
# The confidence below which the audit's ignore counts as optional_fix.
export const confidence_cutoff = 0.8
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

# ENTRIES, the audit's for_each entries ({title, body, audit,
# audit_confidence}), sorted into {must_fix, optional_fix, ignore}, each a
# list of {title, body}. Every entry goes in exactly one. An ignore below
# the confidence cutoff goes in optional_fix, and an entry with no answer, as
# when a person skipped its failure, in must_fix, so no finding is lost.
export def audit-sort [entries: list] {
  let sorted = $entries | each {|e|
    let confidence = $e.audit_confidence? | default 0
    let kind = match ($e.audit? | default "") {
      "" => "must_fix"
      "must_fix" => "must_fix"
      "ignore" if $confidence >= $confidence_cutoff => "ignore"
      _ => "optional_fix"
    }
    { kind: $kind, item: { title: $e.title, body: $e.body } }
  }
  let of = {|kind| $sorted | where kind == $kind | get item }
  { must_fix: (do $of must_fix), optional_fix: (do $of optional_fix), ignore: (do $of ignore) }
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
# state holds in AUDIT_TASK and AUDIT_DECISIONS, since text that starts with
# a dash is read as a flag. Prints {"audit_diff": <the diff>}: the sections of
# the FILES the finding lists, without generated files, when the audit's whole
# state then fits the size limit; failing that, or when it lists no file the
# diff changes, the whole diff without generated files, when the state then
# fits; else a line saying the diff is left out. The generated files are those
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

# Sort one finding by the audit's answer into must_fix or optional_fix.
#
# A looprail cannot hand a shell step a list of objects, so review.toml runs
# this once per entry of the audit, with its fields. The finding's title and
# body come in FINDING_TITLE and FINDING_BODY, since text that starts with a
# dash is read as a flag. With no --answer, as for a finding whose audit a
# person skipped, it is must_fix. Prints {"must_fix", "optional_fix"}, each a
# list of {"title", "body"} holding the finding or nothing, and prints an
# ignored or unanswered finding to stderr, for the step's log.
export def "main decide audit" [
  --answer: string = "" # the decision model's answer: must_fix, optional_fix or ignore; none when it gave none
  --confidence: number = 0 # how sure it is of the answer, from 0 to 1
] {
  let title = $env.FINDING_TITLE? | default ""
  let body = $env.FINDING_BODY? | default ""
  if ($title | is-empty) or ($body | is-empty) {
    error make --unspanned { msg: "Set FINDING_TITLE and FINDING_BODY to the finding's title and body." }
  }
  let entry = { title: $title, body: $body, audit: $answer, audit_confidence: $confidence }
  let sorted = audit-sort [$entry]
  for f in $sorted.ignore {
    print --stderr $"Ignored, with a confidence of ($confidence): ($f.title)\n($f.body)"
  }
  if ($answer | is-empty) {
    print --stderr $"Unanswered by the audit, so it is must_fix: ($title)"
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
