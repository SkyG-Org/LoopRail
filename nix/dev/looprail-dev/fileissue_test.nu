# Tests of file-issue.toml, run by `looprail-dev check tooling`: that the four
# places that name its scoping categories agree, and that its file and comment
# steps, run by sh with gh faked, label the issue and post its comments. The
# looprail runs without looprail-dev, so its table of labels and cutoffs and its
# shell stay inline, and only this test ties them to the rest.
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

# The command of step NAME of file-issue.toml as sh runs it: each reference
# replaced by its value in VALUES as one single-quoted word, or by one word
# per element for a list, as looprail quotes it.
def step-script [name: string, values: record] {
  let quote = {|v| "'" + ($v | into string | str replace --all "'" "'\\''") + "'" }
  file-issue | get step | get $name | get 0.run.0
    | str replace --all --regex '\{\{ ([a-z_.]+) \}\}' '{{$1}}'
    | do {|text|
      $values | transpose ref value | reduce --fold $text {|r, acc|
        let words = if ($r.value | describe | str starts-with "list") { $r.value | each {|v| do $quote $v } | str join " " } else { do $quote $r.value }
        $acc | str replace --all $"{{($r.ref)}}" $words
      }
    } $in
}

# A run of step NAME with gh faked: GH_DIR holds what it answers, comments.json
# for the issue's comments and labels for the repository's labels, one per
# line, and gets calls, one line per call, and body-<n> for each body sent.
def run-step [name: string, values: record, state: record, inputs: record, comments: list, labels: list] {
  let dir = ^mktemp -d -t looprail-fileissue-test.XXXXXX | str trim
  let bin = $dir | path join bin
  mkdir $bin
  let gh = '#!/bin/sh
printf "%s\n" "$*" >> "$GH_DIR/calls"
for a in "$@"; do case "$a" in body=*) n=$(ls "$GH_DIR" | grep -c "^body-"); printf "%s" "${a#body=}" > "$GH_DIR/body-$n" ;; esac; done
case "$1 $2" in
  "api --paginate") cat "$GH_DIR/comments.json" ;;
  "api -X") ;;
  "api repos/"*) echo $((500 + $(ls "$GH_DIR" | grep -c "^body-"))) ;;
  "label list") cat "$GH_DIR/labels" ;;
  "issue create") echo https://github.com/o/r/issues/7 ;;
esac
'
  $gh | save --raw ($bin | path join gh)
  ^chmod +x ($bin | path join gh)
  $comments | to json | save --raw ($dir | path join comments.json)
  $labels | str join "\n" | save --raw ($dir | path join labels)
  "" | save --raw ($dir | path join calls)
  $state | to json | save --raw ($dir | path join state.json)
  mkdir ($dir | path join run)
  { inputs: $inputs } | to json | save --raw ($dir | path join run state.json)
  let env_vars = {
    PATH: ([$bin] ++ $env.PATH)
    GH_DIR: $dir
    LOOPRAIL_STATE: ($dir | path join state.json)
    LOOPRAIL_CURRENT_RUN_DIR: ($dir | path join run)
    LOOPRAIL_OUTPUTS: ($dir | path join outputs.json)
  }
  let out = with-env $env_vars { ^sh -c (step-script $name $values) | complete }
  let bodies = ls $dir | where {|f| ($f.name | path basename) starts-with "body-" } | get name | sort | each {|f| open --raw $f }
  let result = {
    exit: $out.exit_code, stderr: $out.stderr
    calls: (open --raw ($dir | path join calls) | lines)
    bodies: $bodies
    outputs: (if ($dir | path join outputs.json | path exists) { open --raw ($dir | path join outputs.json) } else { "" })
  }
  rm --recursive $dir
  $result
}

const comment_values = { steps.file.outputs.number: 7, steps.status.outputs.status: "Follow Up", steps.submitter.outputs.login: me }

const review_evidence = [
  { heading: "bug: cite takes @someone's #1 www.x.io link", category: bug, review: 12, commit: abc1234, evidence: [
    { quote: "let x = 1\nlet y = <b>", source: "nix/a.nu:3" }
    { quote: "Add a cite step.", source: task }
  ] }
  { heading: "docs_drift: stale page", category: docs_drift, review: 12, commit: abc1234, evidence: [] }
]

def "test the evidence comment says why, quotes each finding inertly and counts one with none" [] {
  let r = run-step comment $comment_values { scoping: [] } { evidence: $review_evidence } [] []
  assert equal $r.exit 0 $r.stderr
  assert equal ($r.outputs | from json) { id: 0, evidence_id: 501 } "only the evidence comment is posted, as no category was tagged"
  assert equal ($r.bodies | length) 1
  let z = "\u{200b}"
  let want = [
    "<!-- file-issue:evidence -->"
    "## Review evidence"
    ""
    "Filed in **Follow Up** because the review of #12 left 2 must-fix findings."
    ""
    $"### bug: cite takes @($z)someone's #($z)1 www($z).x.io link"
    "> \"let x = 1"
    "> let y = &lt;b&gt;\" (nix/a.nu:3 at abc1234)"
    "> \"Add a cite step.\" (task)"
    ""
    "### docs_drift: stale page"
    "No evidence found: the review quoted nothing found in its source. The finding still counts."
  ] | str join "\n"
  assert equal $r.bodies.0 $want
}

def "test a retry edits the evidence comment this login posted" [] {
  let comments = [
    { id: 70, user: { login: other }, body: "<!-- file-issue:evidence -->\nnot mine" }
    { id: 77, user: { login: me }, body: "<!-- file-issue:evidence -->\nold" }
    { id: 78, user: { login: me }, body: "<!-- file-issue:scoping -->\nold" }
  ]
  let r = run-step comment ($comment_values | merge { "steps.status.outputs.status": Community }) { scoping: [] } { evidence: ($review_evidence | first 1) } $comments []
  assert equal $r.exit 0 $r.stderr
  assert equal ($r.outputs | from json) { id: 0, evidence_id: 77 }
  assert ($r.calls | any {|c| $c | str starts-with "api -X PATCH repos/{owner}/{repo}/issues/comments/77 " }) "the comment is edited in place"
  assert not ($r.calls | any {|c| $c | str starts-with "api repos/" }) "no comment is posted"
  assert str contains $r.bodies.0 "Filed in **Community**; the review of #12 left 1 must-fix finding."
}

def "test the scoping comment still posts each category" [] {
  let scoping = [
    { key: open_questions, label: "Has Open Questions", confidence: 0.5, found: true, evidence: [{ quote: "or maybe", source: body }], missing: "Pick one." }
    { key: unclassified, label: Unclassified, found: false, evidence: [], missing: "" }
  ]
  let r = run-step comment ($comment_values | merge { "steps.status.outputs.status": "Needs Scoping" }) { scoping: $scoping } {} [] []
  assert equal $r.exit 0 $r.stderr
  assert equal ($r.outputs | from json) { id: 501, evidence_id: 0 }
  let want = [
    "<!-- file-issue:scoping -->" "## Needs scoping" "" "Filed in **Needs Scoping** because of 2 categories."
    "" "### Has Open Questions (0.50)" "> \"or maybe\" (body)" "" "To clear: Pick one."
    "" "### Unclassified" "No evidence found: the category was tagged, but the evidence agent quoted nothing found in its source. It still counts toward needs scoping."
  ] | str join "\n"
  assert equal $r.bodies.0 $want
}

def "test the evidence comment cuts a long quote and stays under the GitHub limit" [] {
  let long = "a" | fill --width 1500 --character "a"
  let findings = 1..70 | each {|n| { heading: $"bug: F($n)", category: bug, review: 12, commit: abc1234, evidence: [{ quote: $long, source: "nix/a.nu:1" }] } }
  let r = run-step comment $comment_values { scoping: [] } { evidence: $findings } [] []
  assert equal $r.exit 0 $r.stderr
  let body = $r.bodies.0
  let cut = "> \"" + ("a" | fill --width 1000 --character "a") + "…\" (nix/a.nu:1 at abc1234)"
  assert str contains $body $cut "a quote is cut at 1000 characters"
  assert not ($body | str contains ("a" | fill --width 1001 --character "a")) "no quote runs past 1000 characters"
  assert (($body | str length) < 65536) "the comment is under the 65536 characters GitHub takes"
  assert ($body | str ends-with "… Cut here: the comment ran past what GitHub takes.") "a cut comment says so"
}

def "test with no scoping and no evidence no comment is posted" [] {
  let r = run-step comment $comment_values { scoping: [] } {} [] []
  assert equal $r.exit 0 $r.stderr
  assert equal ($r.outputs | from json) { id: 0, evidence_id: 0 }
  assert equal $r.calls []
}

def "test file creates each missing label and puts every label on the issue" [] {
  let values = { inputs.labels: [review-finding "review:bug"], inputs.title: "T", inputs.body: "B", inputs.type: follow-up, state.related: "" }
  let r = run-step file $values {} {} [] [bug review-finding]
  assert equal $r.exit 0 $r.stderr
  let created = $r.calls | where {|c| $c | str starts-with "label create" }
  assert equal ($created | length) 1 "only the missing label is created"
  assert ($created.0 | str starts-with "label create review:bug --description") $created.0
  let issue = $r.calls | where {|c| $c | str starts-with "issue create" } | first
  assert equal $issue "issue create --label review-finding --label review:bug --title T --body B --type Task --label repo-quality"
  assert equal ($r.outputs | from json) { url: "https://github.com/o/r/issues/7", number: 7 }
  let plain = run-step file ($values | merge { "inputs.labels": [] }) {} {} [] []
  assert equal $plain.calls ["issue create --title T --body B --type Task --label repo-quality"] "no labels input reads and creates no label"
}


def main [] {
  let tests = [
    { name: "every tag question is a yes-no question", run: { test every tag question is a yes-no question } }
    { name: "the categories table holds the tag questions", run: { test the categories table holds the tag questions } }
    { name: "the state keys are the tag questions and unclassified", run: { test the state keys are the tag questions and unclassified } }
    { name: "the evidence brief defines each category and unclassified", run: { test the evidence brief defines each category and unclassified } }
    { name: "the evidence comment says why, quotes each finding inertly and counts one with none", run: { test the evidence comment says why, quotes each finding inertly and counts one with none } }
    { name: "a retry edits the evidence comment this login posted", run: { test a retry edits the evidence comment this login posted } }
    { name: "the scoping comment still posts each category", run: { test the scoping comment still posts each category } }
    { name: "the evidence comment cuts a long quote and stays under the GitHub limit", run: { test the evidence comment cuts a long quote and stays under the GitHub limit } }
    { name: "with no scoping and no evidence no comment is posted", run: { test with no scoping and no evidence no comment is posted } }
    { name: "file creates each missing label and puts every label on the issue", run: { test file creates each missing label and puts every label on the issue } }
  ]
  let failed = $tests | each {|t|
    try { do $t.run; print $"ok  ($t.name)"; null } catch {|e| print --stderr $"FAIL ($t.name): ($e.msg)"; $t.name }
  } | compact
  if ($failed | is-not-empty) { exit 1 }
}
