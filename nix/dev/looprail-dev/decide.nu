# The cutoffs that turn the Jev decision model's answers into what
# .agents/looprails/review.toml and docs-sync.toml act on, and the diff
# size limit above which a diff is not sent to it.
use looprail_state_handlers.nu [lr-get-state]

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
# The size, in bytes, above which a diff is not sent to the decision model.
export const diff_limit = 200000

# Whether DIFF is small enough to send to the decision model.
export def diff-fits [diff: string] {
  ($diff | encode utf-8 | bytes length) <= $diff_limit
}

# DIFF when it fits, else a line saying it is left out.
export def audit-diff [diff: string] {
  if (diff-fits $diff) { return $diff }
  let size = $diff | encode utf-8 | bytes length
  $"The diff is ($size) bytes, over the ($diff_limit)-byte limit, so it is left out. Judge the finding from the task, the decisions and the finding alone."
}

# Whether docs-sync runs its investigator for STALE, the decision model's
# answer from 0 to 1.
export def docs-investigate [stale: number] {
  $stale >= $docs_cutoff
}

# ENTRIES, the audit's for_each entries ({title, body, audit,
# audit_confidence}), sorted into {must_fix, optional_fix, ignore}, each a
# list of {title, body}. Every entry goes in exactly one. An ignore below
# the confidence cutoff, and an entry with no answer, as when a person
# skipped its failure, go in optional_fix.
export def audit-sort [entries: list] {
  let sorted = $entries | each {|e|
    let confidence = $e.audit_confidence? | default 0
    let kind = match ($e.audit? | default "") {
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
# Prints {"diff": <the diff>, "fits": <whether it is at most the diff size
# limit, so the decision model is asked about it>}.
export def "main decide diff" [
  patch: path # the file that holds the diff
] {
  let diff = open --raw $patch | decode utf-8
  { diff: $diff, fits: (diff-fits $diff) } | to json --raw
}

# The diff in the file PATCH for review.toml.
#
# Prints {"diff": <the diff>, "audit_diff": <the diff, or a line saying it is
# over the diff size limit and left out>}, the audit's copy made once for
# every finding.
export def "main decide audit-diff" [
  patch: path # the file that holds the diff
] {
  let diff = open --raw $patch | decode utf-8
  { diff: $diff, audit_diff: (audit-diff $diff) } | to json --raw
}

# Sort one finding by the audit's answer into must_fix or optional_fix.
#
# A looprail cannot hand a shell step a list of objects, so review.toml runs
# this once per entry of the audit, with its fields. The finding's title and
# body come in FINDING_TITLE and FINDING_BODY, since text that starts with a
# dash is read as a flag. With no --answer, as for a finding whose audit a
# person skipped, it is optional_fix. Prints {"must_fix", "optional_fix"},
# each a list of {"title", "body"} holding the finding or nothing, and prints
# an ignored finding to stderr, for the step's log.
export def "main decide audit" [
  --answer: string = "" # the decision model's answer: must_fix, optional_fix or ignore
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
