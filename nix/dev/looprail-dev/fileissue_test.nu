# Tests that the four places of file-issue.toml that name its scoping
# categories agree, run by `looprail-dev check tooling`. The looprail runs
# without looprail-dev, so its table of labels and cutoffs stays inline in the
# categories step, and only this test ties it to the rest.
use std/assert

const looprails = path self | path dirname | path join .. .. .. .agents looprails

def file-issue [] { open ($looprails | path join file-issue.toml | path expand) }

# The tag step's questions: one yes-no question per category.
def tagged [] {
  file-issue | get step.tag.0.questions | columns | sort
}

def "test every tag question is a yes-no question" [] {
  let types = file-issue | get step.tag.0.questions | values | get type | uniq
  assert equal $types [yes-no]
}

def "test the categories table holds the tag questions" [] {
  let run = file-issue | get step.categories.0.run | str join "\n"
  let keys = $run | parse --regex '\{key: "(?<key>[a-z_]+)", label: "[^"]+", cutoff: [0-9.]+\}' | get key | sort
  assert equal $keys (tagged) "every tag question has a label and a cutoff in categories, and every row a question"
}

def "test the state keys are the tag questions and unclassified" [] {
  let keys = file-issue | get state.scoping.schema.items.properties.key.enum | sort
  assert equal $keys (tagged | append unclassified | sort)
}

def "test the evidence brief defines each category and unclassified" [] {
  let brief = open --raw ($looprails | path join briefs file-issue-evidence.md | path expand)
  let keys = $brief | parse --regex '(?m)^### `(?<key>[a-z_]+)`$' | get key | sort
  assert equal $keys (tagged | append unclassified | sort)
}

def main [] {
  let tests = [
    { name: "every tag question is a yes-no question", run: { test every tag question is a yes-no question } }
    { name: "the categories table holds the tag questions", run: { test the categories table holds the tag questions } }
    { name: "the state keys are the tag questions and unclassified", run: { test the state keys are the tag questions and unclassified } }
    { name: "the evidence brief defines each category and unclassified", run: { test the evidence brief defines each category and unclassified } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
