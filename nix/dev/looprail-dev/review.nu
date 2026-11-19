# The findings the review loop leaves in a checkout.
use shared.nu *

# Commands for the review's findings.
export def "main review" [] { help main review }

# The review's findings files, by category.
const categories = [
  { name: "must_fix", file: "findings.md", heading: "must_fix, left unfixed" }
  { name: "optional_fix", file: "optional-findings.md", heading: "optional_fix" }
  { name: "ignore", file: "ignored-findings.md", heading: "ignore" }
]

# Print the review's must_fix findings, from .tmp/review/findings.md.
#
# Prints nothing when the last review found none. --clear removes the file
# before a review starts. --exit-code exits 1 when there are findings, for a gate.
# --json prints only {"open": <whether there are findings>}, for a step's outputs.
export def "main review findings" [
  --clear # remove the findings of an earlier review
  --exit-code # exit 1 when there are findings
  --json # print only whether there are findings, as JSON
] {
  let file = findings-file (root)
  if $clear {
    rm --force $file
    return
  }
  if $json { return ({ open: ($file | path exists) } | to json --raw) }
  if not ($file | path exists) { return }
  print (open --raw $file)
  if $exit_code { exit 1 }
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

# File one follow-up issue with every finding the reviews left, by category.
#
# Reads .tmp/review/findings.md (must_fix left unfixed),
# optional-findings.md and ignored-findings.md. Files nothing when all are
# empty. Prints {"url": <the issue's URL, or empty>}.
export def "main review followup" [
  issue: int # the issue the reviewed change closes
  title: string # that issue's title
  pr: string # the merged pull request's URL
] {
  let found = all-findings (root)
  if ($found | is-empty) {
    print --stderr "The reviews left no findings; no follow-up issue."
    return ({ url: "" } | to json --raw)
  }
  let url = ^gh issue create --title $"Follow-ups for #($issue): ($title)" --label followup --type Task --body (followup-body $issue $pr $found) | str trim | lines | last
  print --stderr $"Filed ($url) with ($found | get name | str join ', ')."
  { url: $url } | to json --raw
}
