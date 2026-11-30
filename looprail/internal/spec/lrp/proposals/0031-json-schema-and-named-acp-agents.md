---
lrp: 31
title: JSON Schema declarations and named ACP agents only
author: Ariel Sosnovsky
status: accepted
type: breaking
since: 1.0.0
supersedes:
migration: 1.0.0
---

## Motivation

Inputs, outputs and state declare their values in a vocabulary of looprail's own: six types (`string`, `enum`, `bool`, `int`, `float`, `list`) and seven fields beside them (`values`, `min`, `max`, `min_length`, `max_length`, `items`, `default`) ([LRP-0005](#lrp-0005-types)). It cannot say a string matches a pattern, a list holds strings, a list has at most three items, or an item field is optional. Every author, and every agent that writes a looprail, has to learn it, when nearly all of them already know JSON Schema, the language agents' tools, structured outputs and editors already speak.

This LRP replaces that vocabulary with JSON Schema. A declaration keeps its `description` and `default`, and states its value as a `schema`. `type` and the six types, and the bound fields, are removed.

It also removes what [LRP-0030](#lrp-0030-deprecate-inline-agents) and [LRP-0035](#lrp-0035-deprecate-the-non-acp-providers) deprecated: the inline agent, and the backends looprail calls itself. An inline agent has no llm rows to fall back on and no session for a failure to ask. The backends have no tools, no `config`, no state tools and no limit slot, and `pi` and `goose` reach the same models. An agent is then always a named agent on an ACP harness.

Both are breaking, and they land as one version so that an author moves a file once: no 0.x file loads under this version without moving, and the spec's major goes to 1.

## Specification

### Where a schema goes

- An input (`[inputs.static.<name>]`), a declared output (`[step.<name>.outputs]`, one key per output) and a state entry (`[state.<name>]`) each hold `schema`, a TOML table, or JSON object, that is a JSON Schema for the value. It is required.
- `description` stays beside `schema`, and is required where it is today. `default` stays beside `schema` on an input and a state entry, and nowhere else.
- `type`, `values`, `min`, `max`, `min_length`, `max_length` and `items` are no longer fields of a declaration. The item field, a declaration inside `items`, is gone: a list's items are the `items` keyword of an `array` schema.
- `[outputs.<name>]` of a file ([LRP-0024](#lrp-0024-outputs-of-a-looprail)) declares nothing and is unchanged. It takes the schema of what its `from` names.
- The outputs a kind sets itself (`answer`, `verdict`, a decision-model step's, `status_code`, `body`, `text`) and a step's `status`, `loops` and `accepted` keep their meaning. The spec's pages give each as a schema: `status` is `{ enum = [...] }` of the statuses, `loops` `{ type = "integer" }`, and so on.

### The schemas looprail reads

A schema is JSON Schema draft 2020-12. `$schema` may be left out; when set, it must be `https://json-schema.org/draft/2020-12/schema`. In TOML a `$` key is quoted: `"$schema" = "..."`.

| Keywords | Allowed |
| -------- | ------- |
| `type`, `enum`, `const`, `multipleOf`, `minimum`, `maximum`, `exclusiveMinimum`, `exclusiveMaximum`, `minLength`, `maxLength`, `pattern`, `minItems`, `maxItems`, `uniqueItems`, `minContains`, `maxContains`, `minProperties`, `maxProperties`, `required`, `dependentRequired` | Yes, as 2020-12 defines them |
| `properties`, `patternProperties`, `additionalProperties`, `propertyNames`, `items`, `prefixItems`, `contains`, `allOf`, `anyOf`, `oneOf`, `not`, `if`, `then`, `else`, `dependentSchemas`, `unevaluatedItems`, `unevaluatedProperties` | Yes, holding schemas that follow these same rules |
| `$comment`, `title`, `examples`, `deprecated`, `readOnly`, `writeOnly`, and `description` below the top | Yes, as annotations that check nothing. A nested `description` is shown to an agent with its property |
| `$ref`, `$defs`, `definitions`, `$id`, `$anchor`, `$dynamicRef`, `$dynamicAnchor`, `$vocabulary` | No: a schema is self-contained, and nothing is fetched or resolved |
| `default`, anywhere in the schema | No: an input's or a state entry's `default` stands beside `schema`, and nothing fills in a default inside a value |
| `description` at the top of the schema | No: it stands beside `schema` |
| `format`, `contentEncoding`, `contentMediaType`, `contentSchema` | No: they would check nothing |
| Any other key | No: it fails, so a misspelt keyword does not pass unchecked |

- The top of `schema` is a table. A boolean schema, `true` or `false`, may stand where a keyword holds a schema, as in `additionalProperties = false`.
- `type` is one of `string`, `integer`, `number`, `boolean`, `array` and `object`, or a list of them. `null` is not a type here, and `enum` and `const` hold no null: no value in a looprail is null.
- `pattern` and `patternProperties` are regular expressions in RE2 syntax: no back-references and no look-around.
- An empty schema, `schema = {}`, takes any value.

### Load rules for a schema

A schema fails to load when it breaks the 2020-12 meta-schema (`minLength = -1`, `required = "x"`), or any of these:

- a keyword this LRP does not allow, or one it does not know;
- a keyword that applies only to a type the schema's own `type` excludes, as `minLength` with `type = "integer"`, or `items` with `type = "object"`;
- a lower bound above its upper bound on the same schema: `minimum` and `maximum`, `minLength` and `maxLength`, `minItems` and `maxItems`, `minContains` and `maxContains`, `minProperties` and `maxProperties`;
- an empty `enum`;
- a `pattern` that is not RE2.

A keyword that takes a whole number takes a float such as `2.0` too, as 2020-12 counts it whole. A `default` must check out against `schema`. An error names the field down to the keyword: `inputs.static.issue.schema.minimum`, `step.review.outputs.findings.schema.items.properties.title.minLength`.

### Required values and defaults

- An input with no `default` is required, as today. A step must set every output it declares and none it does not, as today. Neither is written with `required`, which applies inside an `object`.
- A state entry starts from its `default`. With none, it starts from the empty value of its `type`: `""`, `false`, `0`, `0.0`, `[]` or `{}`. A state entry needs a `default` when its `type` is not exactly one type, or when that empty value fails its schema, as with an `enum` or a `minLength` of 1.
- An item of a list holds the properties its schema's `required` names. The migration table writes every field `items` named into `required`, which is what `items` meant.
- `additionalProperties` is left to the author. Left out, an object may hold properties its schema does not name, as an item may today.

### Checking a value

Every value looprail takes is checked against its schema before it is used: an input before any step runs, an output before the step passes, a state change before it is applied, and a default when the file loads. A value that fails changes nothing, and the error names the first rule it breaks.

- **Numbers.** JSON Schema's rules hold: a number with no fraction is an `integer` whatever its form, so `2.0` and `2e0` pass `type = "integer"`. A value that passes `integer` is handed on as a whole number, so `{{ ... }}` renders `2.0` as `2`. Whole numbers from -2^63 to 2^63-1 are held exactly; any other number is a 64-bit float. TOML's integers and floats are the same JSON numbers.
- **Text.** Some values arrive as text: a shell step's `KEY=value` line in `$LOOPRAIL_OUTPUTS` and `$LOOPRAIL_STATE_UPDATES`, and an input a caller gives as text. When `type` is `"string"`, the text is the value. When `type` names no `string`, the text is read as JSON, so a boolean is `true` or `false` and a list or an object is JSON. Otherwise, with `type` left out or naming `string` among others, the text is read as JSON when that is JSON and passes the schema, and is the text itself when it is not.
- **Inputs** may have any schema. An `array` or `object` input given as text is JSON, by the rule above.
- **Append.** `append` to a state entry ([LRP-0029](#lrp-0029-run-state)) takes a list of entries; it is allowed when the entry's `type` is `"array"`, and the list it leaves must pass the whole schema, `maxItems` and `uniqueItems` among it.

### What a reference knows of its type

Load-time checks of references ([LRP-0018](#lrp-0018-templates-and-references)) read a schema's top level only:

- Its type is its `type` when that is one type, the type of every `enum` or `const` value when they share one, and unknown otherwise. `integer` and `number` compare as numbers.
- A `when` that compares a value whose schema has `enum` or `const` with a string checks the string against them.
- `for_each` needs a reference whose type is `array`, or unknown. `each` takes the schema's `items`, and `each.<field>` is checked against that schema's `properties` when it names any.
- No reference reaches inside an `object` value. It renders as JSON, as a list does.

### An agent step

The prompt gives the agent each output with its schema and description, and the JSON object the agent ends with is checked against them. The state tools check a change against the entry's schema, and a failed check names the entry and the rule.

### Run state

`[state.<name>]` ([LRP-0029](#lrp-0029-run-state)) takes `description`, `default` and `schema`, by the rules above. Everything else LRP-0029 sets out, reading, changing, lasting across runs and looprails, holds as written. Its rule that an `enum` with no `default` fails becomes the rule that a state entry with no empty value needs one. No new use of the old declarations may land before this LRP is implemented.

### Agents by name only

An `agent` table holds `name` and nothing else, on a step, on a `looprail` step's override ([LRP-0015](#lrp-0015-looprail-steps)) and on `[operator].agent` ([LRP-0025](#lrp-0025-the-operator)).

- `agent.provider`, `agent.command` and `agent.model` are no longer fields. The inline agent they made, with its fresh session per prompt, is gone.
- `name` is required, and names an `[agents.<name>]` table as [LRP-0016](#lrp-0016-agents) sets out. What was inline moves onto one `llm` row of that agent, and `lifetime = "step"` is the session an inline agent had.
- `[agents.<name>]`, `lifetime`, the llm rows and `[harnesses]` hold as LRP-0016 wrote them, apart from the rows below.

### ACP harnesses only

An llm row runs an ACP harness: its `provider` is `claude`, `codex`, `grok`, `pi` or `goose`, or a `[harnesses.<name>]` of the file, or the row sets `command`.

- `ollama`, `openai`, `openrouter`, `openai-compatible`, `commandcode` and `goinfer` are no longer providers. A row that names one fails, unless the file has a `[harnesses]` table of that name or the row sets `command`, where `provider` is only a label.
- `endpoint` and `auth_env` are no longer fields of an llm row, whatever the row runs. An ACP harness says in its own configuration where it calls and where its key is.
- `model` is the model as the harness names it. The path to a `.gguf` file has no meaning of its own, and a harness that does not offer it fails the row as it does any model.
- The `api` step kind stays as it is, since it is no LLM provider, and so do the decision-model providers of [LRP-0011](#lrp-0011-decision-model-steps), such as `jev`.

### Version

This LRP bumps the spec to 1.0.0. `schema` on an input, an output and a state entry is since 1.0.0, from this LRP, and the removed fields of a declaration, an `agent` and an llm row leave the field tables. A file of spec 0.x fails at once, as [LRP-0001](#lrp-0001-spec-versioning) sets out for an older major, pointing to the migration guide to 1.0.0. No version reads both kinds of declaration, an inline agent or a removed provider.

1.0.0 is the next major that LRP-0030 and LRP-0035 named. Nothing is deprecated at 1.0.0, so checking a file warns of nothing.

### Rules and their messages

A load error's wording is contract. Removed rules: `type`, `values-not-enum`, `bound-type`, `min-length-negative`, `length-order`, `int-bound`, `items-not-list`, `items-empty`, `item-default`, `state-enum-default`, `agent-name-or-command`, `agent-provider`, `agent-model-with-name`, `llm-endpoint` and `llm-auth-env`. New and changed rules, each error prefixed by the field it names:

| Rule | Is | Message |
| ---- | -- | ------- |
| `schema-required` | new | `is required; declare the value as a JSON Schema, such as schema = { type = "string" }` |
| `decl-field-removed` | new | `type is no longer a field; spec 1.0.0 moved it into schema (LRP-0031), as the migration guide to 1.0.0 says`, naming the field |
| `schema-table` | new | `must be a table holding a JSON Schema, such as { type = "string" }` |
| `schema-draft` | new | `"<uri>" is not a draft looprail reads; leave $schema out, or set it to "https://json-schema.org/draft/2020-12/schema"` |
| `schema-unknown-keyword` | new | `"<key>" is not a JSON Schema keyword` |
| `schema-banned-keyword` | new | `"<key>" is not allowed in a looprail schema; <why>`, the why of the table above |
| `schema-type` | new | `"<t>" is not a JSON Schema type; use <hint>`: `integer` for `int`, `number` for `float`, `boolean` for `bool`, `array` for `list`, `enum = [...] in place of type` for `enum`, and the six types otherwise |
| `schema-null` | new | `a value is never null; leave the property out of required instead` |
| `schema-keyword-value` | new | `<keyword> must be <what the meta-schema wants>`, as `minLength must be a whole number of 0 or more` |
| `schema-keyword-type` | new | `<keyword> applies to <a type>, and this schema's type is <type>` |
| `schema-pattern` | new | `"<re>" is not a regular expression looprail reads: <why>` |
| `state-default-required` | new | `is required; this schema has no empty value for the run to start from` |
| `bound-order` | changed | `<lower> <n> exceeds <upper> <m>`, as `minimum 5 exceeds maximum 2`, for every pair above |
| `enum-values` | changed | `an enum needs at least one value`, on `schema.enum` |
| `default` | changed | the value's message below, now on a state entry's `default` too |
| `when-compare-types`, `when-operand` | changed | as today, naming the types `a string`, `a number`, `a boolean`, `an array` and `an object` |
| `for-each-not-list` | changed | `{{ <ref> }} is not an array` |
| `each-field-parts` | changed | as today, naming the type as above |
| `no-such-item-field` | changed | as today, reading the names from `items.properties` |
| `when-enum-value` | changed | as today, for `const` too |
| `agent-name-required` | new | `is required; an agent is { name = "<agent>" }`, on an `agent` with no `name` |
| `agent-field-removed` | new | `<field> is no longer a field; spec 1.0.0 removed inline agents (LRP-0031); name a named agent, as the migration guide to 1.0.0 says`, for `provider`, `command` and `model` on an `agent` |
| `llm-provider-removed` | new | `"<provider>" is no longer a provider; spec 1.0.0 runs ACP harnesses only (LRP-0031); use pi or goose, a [harnesses.<name>] of the file, or set command` |
| `llm-field-removed` | new | `<field> is no longer a field; spec 1.0.0 runs ACP harnesses only (LRP-0031), and a harness takes none`, for `endpoint` and `auth_env` |
| `llm-provider` | changed | as today, naming the ACP harnesses only |
| `operator-agent-required` | changed | `is required; the operator runs on a named agent, { name = "<agent>" }` |

A value that fails its schema fails with `<where>: <message>`. `<where>` is the place inside the value, as `[2].title`, left out at its top, and comes after what today's errors put first: `output findings: `, `state errors is an array: `, the input's name, or the default's field. Each message names the first keyword the value breaks:

| Keyword | Message |
| ------- | ------- |
| `type` | `<v> is not <a string, a whole number, a number, true or false, an array or an object>`, several joined with `or` |
| `enum`, `const` | `<v> is not one of <values>`; `<v> is not <value>` |
| `minLength`, `maxLength` | `"<s>" is <n> characters, below minLength <m>`; `above maxLength <m>` |
| `pattern` | `"<s>" does not match pattern "<re>"` |
| `minimum`, `maximum`, `exclusiveMinimum`, `exclusiveMaximum`, `multipleOf` | `<v> is below minimum <m>`; `is above maximum <m>`; `is not above <m>`; `is not below <m>`; `is not a multiple of <m>` |
| `minItems`, `maxItems`, `uniqueItems`, `contains` | `has <n> items, below minItems <m>`; `above maxItems <m>`; `items <i> and <j> are equal`; `has no item that matches contains` |
| `required`, `dependentRequired`, `additionalProperties`, `unevaluatedProperties`, `minProperties`, `maxProperties` | `has no <name>`; `has <name>, which the schema does not allow`; `has <n> properties, below minProperties <m>` or `above maxProperties <m>` |
| `allOf`, `anyOf`, `oneOf`, `not`, `if` | the message of the `allOf` or `then`/`else` schema it fails; `matches none of anyOf`; `matches none of oneOf` or `matches more than one of oneOf`; `matches not` |

`<v>` is the value as JSON, a string quoted. Text read as a value that is not JSON fails as `type` does: `"abc" is not a whole number`.

## Examples

Before, at 0.10.0:

```toml
[inputs.static]
issue = { type = "int", description = "The issue to fix.", min = 1 }
mode = { type = "enum", description = "How hard to check.", values = ["fast", "full"], default = "fast" }

[step.review.outputs]
findings = {
  type = "list",
  description = "One item per problem.",
  items = { title = { type = "string", min_length = 1 }, line = { type = "int", min = 1 } }
}
```

After, at 1.0.0:

```toml
[inputs.static]
issue = { description = "The issue to fix.", schema = { type = "integer", minimum = 1 } }
mode = { description = "How hard to check.", schema = { type = "string", enum = ["fast", "full"] }, default = "fast" }

[step.review.outputs]
findings = {
  description = "One item per problem.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["title", "line"],
      properties = { title = { type = "string", minLength = 1 }, line = { type = "integer", minimum = 1 } }
    }
  }
}
```

The same output in a JSON file, where `schema` is plain JSON Schema:

```json
{"step": {"review": {"outputs": {"findings": {
  "description": "One item per problem.",
  "schema": {"type": "array", "items": {"type": "object", "required": ["title", "line"],
    "properties": {"title": {"type": "string", "minLength": 1}, "line": {"type": "integer", "minimum": 1}}}}
}}}}}
```

What the old types could not say, at 1.0.0:

```toml
[state.labels]
description = "The labels the pull request gets, at most three."
schema = { type = "array", items = { type = "string", pattern = "^[a-z-]+$" }, maxItems = 3, uniqueItems = true }
```

At 1.0.0, `issue = { type = "int", description = "..." }` fails with `inputs.static.issue.type: type is no longer a field; ...`, and `schema = { type = "int" }` with `inputs.static.issue.schema.type: "int" is not a JSON Schema type; use integer`. The 0.10.0 file fails with `metadata.spec_version: this file is spec 0.10.0; this looprail reads 1.x`, pointing to the guide.

An inline agent and a backend looprail called itself, at 0.10.0:

```toml
[agents.local]
lifetime = "step"

[[agents.local.llm]]
provider = "ollama"
model = "gemma4"
endpoint = "http://127.0.0.1:11434/v1"

[[step.code]]
kind = "agent"
description = "An agent fixes the issue."
agent = { provider = "claude", model = "opus" }
brief = "briefs/code.md"
```

After, at 1.0.0, with the inline agent named and the model reached through `pi`:

```toml
[agents.local]
lifetime = "step"

[[agents.local.llm]]
provider = "pi"
model = "ollama/gemma4"

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"
model = "opus"

[[step.code]]
kind = "agent"
description = "An agent fixes the issue."
agent = { name = "coder" }
brief = "briefs/code.md"
```

Given `spec_version = "1.0.0"`, the first file fails with `step.code.agent.provider: provider is no longer a field; ...`, `agents.local.llm[0].provider: "ollama" is no longer a provider; ...` and `agents.local.llm[0].endpoint: endpoint is no longer a field; ...`. The JSON form of each differs only in syntax.

## Compatibility

No 0.x file loads: each fails on `spec_version`, pointing to the migration guide to 1.0.0. A file that used named agents on ACP harnesses changes only its declarations. A file moved by the guide's table means what it meant, with these differences:

- An inline agent becomes a named agent with `lifetime = "step"`, which keeps its session through the `on_fail` retries of its step, where an inline agent started afresh for every prompt.
- A model that ran on a removed backend runs through an ACP harness, with that harness's tools, limit slot and model names.

- A boolean written as text is `true` or `false`. Text such as `1`, `t` or `TRUE`, which a `bool` took before, fails.
- An input may be any type, an `array` or `object` among them.
- The value messages are reworded, as above, and name JSON Schema's keywords.

## Migration

Move each declaration's type and bounds into `schema`, by the guide's table: `int` is `integer`, `float` is `number`, `bool` is `boolean`, `list` is `array`, an `enum` is a `string` with `enum`, `min_length` is `minLength`, `min` and `max` are `minimum` and `maximum`, and `items` becomes an `object` schema whose fields are `properties` and `required`. Give each inline agent a name: an `[agents.<name>]` table with `lifetime = "step"` and one `llm` row holding its `provider`, `command` and `model`, and `agent = { name = "<name>" }` where it stood. Move each llm row of a removed provider to `pi`, `goose` or a `[harnesses]` table, and drop `endpoint` and `auth_env`. Set `spec_version` to 1.0.0. The full steps are in the [migration guide to 1.0.0](#migrating-to-100).

## Notes for the implementation

Not spec: what the implementing pull request must know. Take this section out when the LRP is implemented.

- `github.com/google/jsonschema-go` v0.4.3 is already a dependency. It validates 2020-12 and draft-07, ignores `format` and the content keywords, keeps an unknown keyword in `Schema.Extra` and ignores it, and fails on a remote `$ref` with no loader. That is why those keywords are banned and unknown ones fail here, by looprail's own walk over the schema.
- Its `type` check reads a `json.Number` as a string, so values decoded with `UseNumber` must go through `spec.Normalize` before `Validate`. It counts a whole float as an integer, as above.
- `Validate` stops at the first error and words it itself (`validating /properties/x: minimum: 0 is less than 1.000000`). The messages above are looprail's, so the code that reports them finds the keyword and the place in the value itself.
- `spec.Decl` (`internal/spec/value.go`), `FromText`, `Check`, `InputTypes`/`OutputTypes` and the rules of `internal/spec/rules.go`'s types group give way to a schema type. Its other users move too: `refs.go` and `state.go`, `decisionmodels.go`'s built-in outputs, `run/kinds` (`shell.go`'s outputs parser, `local.go`'s hand-mapped `declSchema`, which becomes the schema as written, `agent.go`'s `describeDecl`), and the terminal and web forms that rebuild a `Decl` from the protocol's field.
- The generator's `typeRules` and `typeFields` and the `item` definition of `looprail.schema.json` give way to one recursive `$defs/schema`, a restricted meta-schema of the keywords above, which `schemacheck_test.go`'s checker reads. The schema's `$id` becomes `looprail-1.schema.json`. `SinceTable` drops `decl.*`, `item.*` and the removed fields, and adds `input.schema`, `output.schema` and `state-value.schema` at 1.0.0. The Types page and Rules for types are rewritten from the new rules.
- Every example that declares a 0.x version stops loading: the base file of the rule examples, `sectionExamples`, and the LRP example tests of LRP-0024, LRP-0025, LRP-0026, LRP-0029, LRP-0030 and LRP-0035, whose texts never change. Those tests move each example to 1.0.0 before loading it, or expect the removal's error.
- The repo's looprails in `.agents/looprails/`, the two in `docs/examples/`, and the test data under `looprail/` move in the same pull request.
- LRP-0005, LRP-0030 and LRP-0035 are set `superseded`, with `supersedes: 5, 30, 35` here. LRP-0004, LRP-0015, LRP-0016, LRP-0017, LRP-0025 and LRP-0029 stay implemented and are amended by this LRP, since an LRP's text never changes and their other rules hold.
- The backends go with their code: the HTTP and local agents, their run kinds and the `goinfer` dependency. The entries of LRP-0030 and LRP-0035 leave the table of deprecated fields, and the warning itself stays for the next deprecation.
- The whole of 1.0.0 merges as one pull request, tracked in #495, so that no build reads half of it.
