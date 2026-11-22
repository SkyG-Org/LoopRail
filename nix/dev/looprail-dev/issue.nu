# GitHub issues filed the way file-issue.toml files them: the type and area
# labels, the issue type, and the Priority and Effort issue fields.
use shared.nu *

# Commands for filing GitHub issues.
export def "main issue" [] { help main issue }

# Each type file-issue.toml takes: the labels it puts on the issue and its
# GitHub issue type.
export const issue_types = {
  bug: { labels: [bug], type: "Bug" }
  feature: { labels: [feature], type: "Feature" }
  chore: { labels: [chore], type: "Task" }
  "follow-up": { labels: [chore followup], type: "Task" }
  "needs-scoping": { labels: [chore "needs: scoping"], type: "Task" }
}

# Each area, labelled `area: <name>`, and what it covers, the description of a
# label made for it.
export const areas = {
  engine: "The run engine and flow"
  spec: "The file format, load rules and LRPs"
  cli: "The looprail command line"
  web: "Render and the web pages"
  mcp: "The MCP server"
  agents: "Harnesses and providers"
  install: "looprail install and its targets"
  telemetry: "Telemetry"
  docs: "Docs only"
  "repo-quality": "This repo's dev tooling, CI, checks and looprails"
}

# The repository's issue fields and their options, by name, with their ids.
const fields = {
  Priority: {
    id: "IFSS_kgDOAvK2_Q"
    options: { Urgent: "IFSSO_kgDOBSlXVQ", High: "IFSSO_kgDOBSlXVg", Medium: "IFSSO_kgDOBSlXWA", Low: "IFSSO_kgDOBSlXWw" }
  }
  Effort: {
    id: "IFSS_kgDOAvK3BQ"
    options: { High: "IFSSO_kgDOBSlXYA", Medium: "IFSSO_kgDOBSlXYQ", Low: "IFSSO_kgDOBSlXZQ" }
  }
}

def fail [msg: string] { error make --unspanned { msg: $msg } }

# The labels and issue type of TYPE, with AREA's label.
export def issue-labels [type: string, area: string] {
  if $type not-in ($issue_types | columns) {
    fail $"The type \"($type)\" is not one of ($issue_types | columns | str join ', ')."
  }
  if $area not-in ($areas | columns) {
    fail $"The area \"($area)\" is not one of ($areas | columns | str join ', ')."
  }
  let t = $issue_types | get $type
  { labels: ($t.labels | append $"area: ($area)"), type: $t.type }
}

# BODY with RELATED, the related issues, under `## Related issues`, when
# there are any.
export def issue-body [body: string, related: string] {
  let related = $related | str trim
  if ($related | is-empty) { return ($body | str trim) }
  [($body | str trim) "## Related issues" $related] | str join "\n\n"
}

def label-names [] { ^gh label list --limit 500 --json name | from json | get name }

# Make AREA's label when the repository does not have it yet. A label made
# meanwhile by another run counts as there.
def ensure-area-label [area: string] {
  let name = $"area: ($area)"
  if $name in (label-names) { return }
  let made = ^gh label create $name --description ($areas | get $area) --color "1d76db" | complete
  if $made.exit_code != 0 and $name not-in (label-names) {
    fail $"Could not create the label \"($name)\": ($made.stderr | str trim)"
  }
  print --stderr $"Created the label \"($name)\"."
}

# File a GitHub issue with TYPE's labels and issue type and AREA's label.
#
# --related, the related issues as a Markdown list, goes under `## Related
# issues` at the end of the body when given. The area's label is created
# when the repository does not have it yet. Prints {"url", "number"}.
export def "main issue create" [
  title: string # the issue's title, one line
  body: string # the issue's body
  --area: string = "repo-quality" # the area, labelled `area: <area>`
  --type: string = "chore" # bug, feature, chore, follow-up or needs-scoping
  --related: string = "" # the related issues, as a Markdown list
] {
  if ($title | str trim | is-empty) or ($title | str contains "\n") { fail "The title must be one line, not empty." }
  let tags = issue-labels $type $area
  ensure-area-label $area
  let labels = $tags.labels | each {|l| [--label $l] } | flatten
  let url = ^gh issue create --title ($title | str trim) --body (issue-body $body $related) ...$labels --type $tags.type | str trim | lines | last
  print --stderr $"Filed ($url) as ($tags.labels | str join ', '), type ($tags.type)."
  { url: $url, number: ($url | path basename | into int) } | to json --raw
}

def graphql [query: string] {
  ^gh api graphql -H "GraphQL-Features: issue_fields" -f $"query=($query)" | from json
}

# The single-select issue fields an issue holds, as {<field>: <option>}, from
# the answer to the read-back query.
export def field-values [answer: record] {
  $answer.data.node.issueFieldValues.nodes
  | where {|v| ($v | get --optional field.name) != null }
  | reduce --fold {} {|v, all| $all | insert $v.field.name $v.name }
}

def option-id [field: string, value: string] {
  let options = $fields | get $field | get options
  if $value not-in ($options | columns) {
    fail $"($field) \"($value)\" is not one of ($options | columns | str join ', ')."
  }
  $options | get $value
}

# Set an issue's Priority and Effort issue fields, then read them back.
#
# The fields live on the repository's issues, which gh has no command for,
# so it sets them through GraphQL, with the field and option ids. It fails
# when the values read back differ from those set. Prints {"priority",
# "effort"}.
export def "main issue fields" [
  number: int # the issue's number
  --priority: string # Urgent, High, Medium or Low
  --effort: string # High, Medium or Low
] {
  if $priority == null or $effort == null { fail "Give both --priority and --effort." }
  let want = { Priority: $priority, Effort: $effort }
  let set = $want | transpose field value | each {|f|
    $"{ fieldId: \"($fields | get $f.field | get id)\", singleSelectOptionId: \"(option-id $f.field $f.value)\" }"
  } | str join ", "
  let node = ^gh issue view $number --json id | from json | get id
  graphql $"mutation { setIssueFieldValue\(input: { issueId: \"($node)\", issueFields: [($set)] }\) { issue { number } } }" | ignore
  let read = graphql $"{ node\(id: \"($node)\"\) { ... on Issue { issueFieldValues\(first: 20\) { nodes { ... on IssueFieldSingleSelectValue { name field { ... on IssueFieldSingleSelect { name } } } } } } } }"
  let got = field-values $read
  let wrong = $want | transpose field value | where {|f| ($got | get --optional $f.field) != $f.value }
  if ($wrong | is-not-empty) {
    fail ($wrong | each {|f| $"#($number) shows ($f.field) \"($got | get --optional $f.field | default 'unset')\", not \"($f.value)\"." } | str join "\n")
  }
  print --stderr $"Set #($number)'s Priority to ($priority) and Effort to ($effort)."
  { priority: $priority, effort: $effort } | to json --raw
}
