# The findings the review loop leaves in a checkout.
use shared.nu *
use issue.nu [areas]

# Commands for the review's findings.
export def "main review" [] { help main review }

# The review's findings files, by category.
const categories = [
  { name: "must_fix", file: "findings.md", heading: "must_fix, left unfixed" }
  { name: "optional_fix", file: "optional-findings.md", heading: "optional_fix" }
  { name: "ignore", file: "ignored-findings.md", heading: "ignore" }
]

# Print the review's must_fix findings, from .tmp/review/findings.md, for a
# person.
#
# Prints nothing when the last review found none. --clear removes the file
# before a review starts. No looprail step reads it: code.toml and
# wave-implement hand the findings on through their run state's
# review_feedback, which `review feedback` sets.
export def "main review findings" [
  --clear # remove the findings of an earlier review
] {
  let file = findings-file (root)
  if $clear {
    rm --force $file
    return
  }
  if not ($file | path exists) { return }
  print (open --raw $file)
}

# FINDINGS, each a JSON {"title", "body"}, as records. Fails, naming the
# finding, on any other shape.
export def parsed-findings [findings: list<string>] {
  mut found = []
  for e in ($findings | enumerate) {
    let parsed = try { $e.item | from json --strict } catch {|err|
      error make --unspanned { msg: $"The finding ($e.index) is not valid JSON: ($err.msg)" }
    }
    if not (record-of $parsed [title body]) {
      error make --unspanned { msg: $"The finding ($e.index) is not a record with a string title and body: (json-cut $parsed)" }
    }
    $found = $found | append { title: $parsed.title, body: $parsed.body }
  }
  $found
}

# Set the run state's must_fix to the audit's must_fix findings, for
# review.toml to hand back.
#
# FINDINGS are the audit's must_fix output, one word per finding, each a JSON
# {"title", "body"}. Prints how many it set.
export def "main review must-fix" [
  ...findings: string # the must_fix findings, each as JSON
] {
  let found = parsed-findings $findings
  state-set must_fix $found
  $"The audit kept ($found | length) must_fix findings."
}

# Set the run state's review_feedback to the review's must_fix findings.
#
# FINDINGS are review.toml's must_fix output, one word per finding, each a
# JSON {"title", "body"}. Each becomes one {"from": "review", "text"} entry,
# its text the title as a `##` heading and then its body, and none empties
# the list. `task feedback review_feedback` then fails the gate while it holds
# any, and `task round` hands them to implement.toml. Prints how many it set.
export def "main review feedback" [
  ...findings: string # the must_fix findings, each as JSON
] {
  let notes = parsed-findings $findings | each {|f| { from: review, text: $"## ($f.title)\n\n($f.body)" } }
  state-set review_feedback $notes
  $"The review left ($notes | length) must_fix findings."
}

# Every category's findings the reviews left in TOP, empty ones left out.
export def all-findings [top: path] {
  $categories | each {|c|
    let file = $top | path join .tmp review $c.file
    let text = if ($file | path exists) { open --raw $file | str trim } else { "" }
    $c | insert text $text
  } | where {|c| $c.text | is-not-empty }
}

# The follow-up issue's body: a summary, then each category's findings, with
# their `##` headings moved under the category's.
export def followup-body [issue: int, pr: string, found: list] {
  let sections = $found | each {|c|
    [$"### ($c.heading)" ($c.text | str replace --all --regex '(?m)^## ' '#### ')] | str join "\n\n"
  }
  [
    "## Summary"
    $"The findings the reviews of #($issue) left, by category. The change merged in ($pr)."
    "## Findings"
    ...$sections
    "## Acceptance criteria"
    "Each must_fix and optional_fix finding is fixed or closed with a reason; the ignore findings are listed for the record."
  ] | str join "\n\n"
}

# The area of the follow-up of an issue with LABELS: the area its own
# `area: <name>` label names, else repo-quality.
export def followup-area [labels: list] {
  let named = $labels | where {|l| $l | str starts-with "area: " } | each {|l| $l | str replace "area: " "" } | where {|a| $a in ($areas | columns) }
  $named | append "repo-quality" | first
}

# List the one follow-up issue to file with every finding the reviews left,
# by category, for file-issue.toml.
#
# Reads .tmp/review/findings.md (must_fix left unfixed),
# optional-findings.md and ignored-findings.md. Prints {"items": [...]}: one
# item holding the follow-up's title, body, area (the reviewed issue's own,
# else repo-quality) and type follow-up, or none when all are empty.
export def "main review followup" [
  issue: int # the issue the reviewed change closes
  title: string # that issue's title
  pr: string # the merged pull request's URL
] {
  let found = all-findings (root)
  if ($found | is-empty) {
    print --stderr "The reviews left no findings; no follow-up issue."
    return ({ items: [] } | to json --raw)
  }
  let labels = ^gh issue view $issue --json labels | from json | get labels | each {|l| $l.name }
  print --stderr $"A follow-up issue with ($found | get name | str join ', ')."
  let item = {
    title: $"Follow-ups for #($issue): ($title)"
    body: (followup-body $issue $pr $found)
    area: (followup-area $labels)
    type: "follow-up"
  }
  { items: [$item] } | to json --raw
}
