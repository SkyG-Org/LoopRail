# The must_fix findings the review loop leaves in a checkout.
use common.nu *

export def findings-file [top: path] { $top | path join .tmp review findings.md }

# Print the review's must_fix findings, from .tmp/review/findings.md.
#
# Prints nothing when the last review found none. --clear removes the file
# before a review starts. --exit-code exits 1 when there are findings, for a gate.
export def "main review-findings" [
  --clear # remove the findings of an earlier review
  --exit-code # exit 1 when there are findings
] {
  let file = findings-file (root)
  if $clear {
    rm --force $file
    return
  }
  if not ($file | path exists) { return }
  print (open --raw $file)
  if $exit_code { exit 1 }
}
