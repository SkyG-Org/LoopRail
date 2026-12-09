---
lrp: 40
title: Rich input for human steps
author: Ariel Sosnovsky
status: implemented
type: feature
since: 1.2.1
supersedes:
migration:
---

## Motivation

A `human` step ([LRP-0012](#lrp-0012-human-steps)) asks one question and gets one string back. It can offer `choices`, but a person may still answer with any text, and the answer is a string whatever was asked. A file cannot ask a yes or no and get a boolean, ask for several picks and get a list, or ask for three fields at once.

An agent step can. Its `ask_human` tool asks a question of one of five kinds, `text`, `confirm`, `choice`, `multi_choice` and `form`, with options that have an id, a label and a description, a default, and files shown beside it. The answer is a value of the kind, checked before the agent gets it.

The file's author needs the same most where a person decides between what steps produced. A looprail fetches tickets, an agent sorts them into worth doing and not, and a person picks the final list, which runs a child looprail per ticket. Today that takes a text question that pastes the list as JSON, an answer typed as ids, and a shell step that parses the answer and joins it back to the tickets.

This LRP gives the `human` step one new field, `input`, that holds the question's kind and what goes with it, under the rules of `ask_human`. The options may be a list a step produced, and the answer is the options the person picked, whole, so a `for_each` can go over it.

It is a `feature`: it adds a field and outputs no file used before. A human step without `input` loads and means the same, so by the table of [LRP-0000](#lrp-0000-spec-proposals) it bumps the PATCH. It deprecates nothing: `choices` stays, and differs from a `choice` question in that it still takes any text.

## Specification

### The field

A `human` step may set `input`, a table. `ask` stays on the step, and is what the person is asked: a template rendered as plain text.

| Field of `input` | Holds |
| ---------------- | ----- |
| `kind` | The kind of the answer: `text`, `confirm`, `choice`, `multi_choice` or `form`. Required. |
| `options` | The options of a `choice` or `multi_choice` question. See [Options](#options-lrp-0040). |
| `schema` | A `form` question's JSON Schema, in [the form subset](#forms-lrp-0040). |
| `default` | The answer an empty reply takes, for `text`, `confirm` and `form`: a whole answer of the kind, written as a value, with no references. |
| `attachments` | Files shown with the question: a list of tables, each a `path` and, when it helps, a `label`. See [Attachments](#attachments-lrp-0040). |

- A step with no `input` is the step of [LRP-0012](#lrp-0012-human-steps), unchanged.
- `choices` and `input` on one step fail at load.
- The kinds, their rules and the way an answer is checked are those of the `ask_human` tool, so a person answers a step's question and an agent's the same way. This LRP adds two fields to an option, `group` and `selected`, and lets an option carry other fields.

### The kinds

| `kind` | Needs | `answer` is |
| ------ | ----- | ----------- |
| `text` | | The reply, a string |
| `confirm` | | Whether the person said yes, a boolean |
| `choice` | `options` | The option picked, as `options` gives it: a string, or the whole object |
| `multi_choice` | `options` | The list of the options picked, each as `options` gives it, in the order of the options whatever order they were picked in |
| `form` | `schema` | An object the schema accepts |

- **Answering.** A person answers a `choice` with an option's id and a `multi_choice` with ids, and the step turns them into the options. An answer may also be given as text, read as `ask_human` reads it: `yes` or `no` for a `confirm`, one id for a `choice`, ids separated by commas or a JSON list for a `multi_choice`, and a JSON object for a `form`.
- **An answer that does not fit** is refused, naming what is wrong, and the question goes on waiting. The step ends only with an answer that fits, or with `stop`.
- **An empty reply** takes the default. With no default it is refused. A `multi_choice` answer that is an empty list is an answer that picks none, not an empty reply.
- **No declining.** `ask_human` lets a person leave a question to the agent. A human step has no agent to leave it to.
- **A value alone.** A person gives no text and no files beside a value. Text beside a value, or a file, is refused, and the question goes on waiting. Files a person gives stay a feature of an agent's `ask_human` question.
- **`stop`.** The reply `stop`, in any case, given as text with no value, ends the run at once with no failover, for every kind. A `confirm`, `choice`, `multi_choice` or `form` question offers no stop control of its own.

### Options

`options` is a list of options. It is one of:

- **a list written in the file**, taken as written, with no references;
- **one reference to a list**, by the rules of a `for_each` reference ([LRP-0020](#lrp-0020-for-each)): an `array` output of a step, a for_each step's `steps.<name>.outputs`, or an `array` entry of the state, `{{ state.<name> }}` ([LRP-0029](#lrp-0029-run-state)). Nothing else may stand in the string.

An option is one of:

- **a string**, which is its own id and its own label;
- **an object** with these fields, and any others:

| Field | Holds |
| ----- | ----- |
| `id` | What a person answers with to pick the option: a string. Required. |
| `label` | The text shown for it, a string. Unset, the id is shown. |
| `description` | A line of detail shown under the label, a string. |
| `group` | The heading the option is shown under with the others that name it, a string. Groups come in the order each first appears, and options with none come first, under no heading. A group is for the person only, and does not limit what may be picked together. |
| `selected` | Whether the option starts picked, a boolean. Unset, it is false. See [Defaults](#defaults-lrp-0040). |

- **One shape per list.** A list is all strings or all objects.
- **Other fields** of an object are shown to nobody and checked by nothing. They are carried through to `answer` untouched, so an option can hold the data a later step needs, such as a ticket's number.
- **Ids** are distinct. None is blank, has spaces around it, or is `stop` in any case.
- **String options** are there so that `answer` is a string a `when` can compare, since no reference reaches inside an object ([LRP-0018](#lrp-0018-templates-and-references)).

**A referenced list** is checked twice:

- **At load**, against the `items` of the source's schema, when it has one. Items of type `string` are string options. Items of type `object` whose `properties` are known must name `id`, and each of the five fields the properties name must have its type. Items of another type fail. Where the shape is not known, nothing is checked at load.
- **When the step runs**, before anyone is asked, each item is checked by the rules above. The step fails, and its failover applies, when the list mixes strings and objects, an item is neither, or an object has no `id`. It fails the same way when an id is blank, has spaces around it, is `stop` or is given twice, when one of the five fields has the wrong type, or when a `choice` has more than one option with `selected`.

**An empty referenced list** has nothing to ask:

- a `multi_choice` asks nobody, and the step passes with `answer = []`;
- a `choice` fails the step, and its failover applies.

### Defaults

- **`text`, `confirm` and `form`** take `default`, checked at load: a string, `true` or `false`, or an object the schema accepts with every required field.
- **`choice` and `multi_choice`** take no `default`. Their default is the options with `selected = true`: at most one for a `choice`, any number for a `multi_choice`. With no option selected there is no default.
- A default is what an empty reply takes, and what the person is shown as already filled in or picked, to change before answering. An agent that produces the options sets it by setting `selected` on them.

### Forms

`schema` is a table holding the JSON Schema of a flat object, in the form subset of `ask_human`:

- The top has `type = "object"` and `properties`, with at least one, and may hold `required`, `title`, `description` and `additionalProperties = false`.
- Each property has one `type` of `string`, `number`, `integer`, `boolean` or `array`, and may hold `title`, `description`, `default`, and `enum`, `minimum`, `maximum`, `exclusiveMinimum`, `exclusiveMaximum`, `minLength`, `maxLength`, `pattern`, `items`, `minItems`, `maxItems` and `uniqueItems` as its type allows. An `enum` is a list of strings.
- An `array`'s `items` is one of `string`, `number`, `integer` or `boolean`, with `title`, `description` and the keywords its type allows, or an enum of strings. Or it is an `object`, shown as a grid, whose `properties` each have one of those four types, and which may hold `title`, `description`, `required` and `additionalProperties`: `false`, `true` or the schema of one of the four types.
- This is the subset of `ask_human`, so a step's form and an agent's take the same schemas.
- Inside the subset the load rules of a schema hold ([LRP-0031](#lrp-0031-json-schema-declarations-and-named-acp-agents-only)). Where the two differ, the subset wins for this field: a property may hold `default` and `description`, and no property is an object.
- A property's `default` is what its field shows at first, and puts no value into an answer that leaves the field out. A field left blank is left out of the answer, and a blank required field is refused.

### Outputs

A human step still declares no outputs. It sets these, and the schema of each is derived from the step:

| Output | Set when | Holds |
| ------ | -------- | ----- |
| `answer` | Always | The answer, by [the kinds](#the-kinds-lrp-0040) |
| `<property>` | `kind` is `form` | One output per property of the schema, holding that field of the answer. A field left out of the answer has no value. Its schema is the property's, without `title`, `description` and `default`. |

The schema of `answer` is derived too:

- **`text`, or no `input`:** a string. **`confirm`:** a boolean. **`form`:** the form's schema.
- **`choice`:** an enum of the strings for written strings, and `{ type = "object" }` for written objects. For a reference it is the `items` of the source's schema, or `{}` when it has none.
- **`multi_choice`:** an array whose `items` is the schema a `choice` over the same options has.

- **Whole options.** An object in `answer` holds every field the option had, `selected` among them as it was given, whether or not the person kept it picked.
- **`for_each`.** `for_each = "{{ steps.<name>.outputs.answer }}"` over a `multi_choice` runs once per option picked. `{{ each.<field> }}` is checked against the same shape as the source list's. A `looprail` step takes the fields named as the child's static inputs, and leaves the others out ([LRP-0015](#lrp-0015-looprail-steps)).
- **`when`.** A `confirm` answer is a boolean, so `when = "{{ steps.<name>.outputs.answer }}"` needs no comparison. A `choice` over string options is an enum, so comparing it with a string that is no option fails at load ([LRP-0019](#lrp-0019-conditional-steps)). A `choice` over objects is an object, which a `when` cannot compare with a string.
- **Elsewhere** a list or an object is written as JSON ([LRP-0018](#lrp-0018-templates-and-references)). In a shell command a list of strings is one quoted word per element ([LRP-0021](#lrp-0021-shell-quoting)), and an object, or a list of them, cannot stand there: a `for_each` reads its fields.
- **`state_update`** ([LRP-0032](#lrp-0032-state-from-outputs)) takes any of them as `{{ outputs.<output> }}`, checked by its own rules against these schemas.
- **A human step with `for_each`** asks one question per item. Its entries hold the item's fields plus these outputs, as for any step.

### Attachments

- `path` is a template rendered as plain text. A relative path is from the step's `cwd`.
- Once its symlinks are followed, each file must be a regular file inside the step's working directory or a folder of the run, and at most 20 MiB. A question shows at most 10 files. These are the limits of `ask_human`.
- A file is looked up when the question is asked. One that is missing, too large or outside those folders fails the step, and its failover applies, and nobody is asked.

### Load rules

Each of these fails at load, with a message that names the field and what is wrong:

| Rule | Fails when |
| ---- | ---------- |
| `human-input` | A step sets `choices` and `input`; `input` holds a key other than the five; or `input.kind` is unset, or not one of the five kinds. |
| `human-options-kind` | `options` is set and `kind` is not `choice` or `multi_choice`; or `kind` is one of them and `options` is unset or a written list with no entry. |
| `human-options-shape` | `options` is neither a list nor one reference; a written list mixes strings and objects; or an entry is neither. |
| `human-options-ref` | The reference names no list, by the rules of `for_each`; or a list whose `items` cannot be options: a type other than `string` and `object`, `properties` with no `id`, or one of the five fields with another type. |
| `human-option` | A written option has no `id`, or one that is blank, no string, has spaces around it, is listed twice or is `stop` in any case; its `label`, `description` or `group` is no string, or its `selected` no boolean; or a `choice` has more than one option selected. |
| `human-form` | `schema` is set and `kind` is not `form`; a `form` has no `schema`; `schema` is outside the form subset; or a property is named `answer`, which every human step sets. |
| `human-default` | `default` is set on a `choice` or `multi_choice`, which take `selected` on their options, or does not fit the kind. |
| `human-attachments` | `attachments` holds more than 10 entries, one with no `path` or a blank one, or a key other than `path` and `label`. |

- `step.<name>.outputs` on a human step still fails: it declares none.
- A reference to an output the step does not set fails as `no-such-output`, listing the ones it has.

## Examples

### Tickets, curated by an agent and picked by a person

An agent turns the open tickets into options and a person picks the final list. `looprails/ticket.toml`, whose static inputs are `number` and `title`, then runs once per ticket picked:

```toml
[[step.curate]]
kind = "agent"
description = "Sorts the tickets into worth doing and not."
needs = ["fetch"]
agent = { name = "curator" }
brief = "briefs/curate.md"

[step.curate.outputs]
options = {
  description = "One option per ticket, selected when it is worth doing.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["id", "label", "group", "selected", "number", "title"],
      properties = {
        id = { type = "string" }, label = { type = "string" }, selected = { type = "boolean" },
        group = { type = "string", enum = ["Worth doing", "Not worth doing"] },
        number = { type = "integer" }, title = { type = "string" }
      }
    }
  }
}

[[step.pick]]
kind = "human"
description = "A person picks the tickets to work on."
needs = ["curate"]
ask = "Which tickets should we work on? The curator's picks are selected."
input = {
  kind = "multi_choice",
  options = "{{ steps.curate.outputs.options }}"
}

[[step.work]]
kind = "looprail"
description = "Works on one picked ticket."
needs = ["pick"]
for_each = "{{ steps.pick.outputs.answer }}"
looprail = "looprails/ticket.toml"
```

In a JSON file, `input` is the same table as an object. Say `curate` ends with:

```json
{
  "options": [
    {
      "id": "1412",
      "label": "#1412 Retry on 503",
      "group": "Worth doing",
      "selected": true,
      "number": 1412,
      "title": "Retry on 503"
    },
    {
      "id": "1398",
      "label": "#1398 Rewrite the parser",
      "group": "Not worth doing",
      "selected": false,
      "number": 1398,
      "title": "Rewrite the parser"
    }
  ]
}
```

- `pick` shows `1412` under **Worth doing**, picked already, and `1398` under **Not worth doing**. An empty reply takes `1412`.
- The person picks both. `answer` is the two options, whole, in the order of the list.
- `work` runs twice, as `work[0]` with `number = 1412` and `title = "Retry on 503"`, and as `work[1]` with 1398's. The other fields are no inputs of the child, so they are left out.
- Had the person picked none, or `curate` returned no option, `answer` would be `[]` and `work` skipped, as a step whose `for_each` list is empty is.

### A choice a `when` reads

String options make `answer` an enum of them. Written as objects, the options would get labels and groups, and `answer` would be the object picked, which a `when` cannot compare:

```toml
[[step.channel]]
kind = "human"
description = "Asks where to release."
ask = "Which channel gets this build?"
input = {
  kind = "choice",
  options = ["stable", "beta", "internal"]
}

[[step.publish]]
kind = "shell"
description = "Publishes to a public channel."
needs = ["channel"]
when = "{{ steps.channel.outputs.answer != 'internal' }}"
run = ["./publish.sh {{ steps.channel.outputs.answer }}"]
```

### A form

A form sets one output per field, so a later step reads `{{ steps.plan.outputs.version }}`, and `when = "{{ steps.plan.outputs.notify }}"` needs no comparison:

```toml
[[step.plan]]
kind = "human"
description = "Asks how to release."
ask = "How should this release go out?"
input = {
  kind = "form",
  default = { version = "1.4.0", notify = true },
  schema = {
    type = "object",
    required = ["version", "notify"],
    properties = {
      version = { type = "string", title = "Version", pattern = "^[0-9]+\\.[0-9]+\\.[0-9]+$" },
      notify = { type = "boolean", title = "Tell the channel" }
    }
  }
}
```

### Files that fail to load

- `choices = ["yes", "no"]` beside `input` on one step.
- `input = { options = ["a", "b"] }`: `kind` is required. `input = { kind = "multiple" }`: not a kind of input.
- `options = ["stable", { id = "beta" }]`: a list of options is all strings or all objects.
- `options = ["beta", "beta"]`, `options = ["Stop", "go"]`, an object option with no `id`, and a `choice` with two options selected.
- `input = { kind = "choice", options = ["stable", "beta"], default = "beta" }`: a choice takes no default.
- `when = "{{ steps.channel.outputs.answer == 'nightly' }}"` on the choice above: `"nightly"` is not one of its values.
- A form with a property named `answer`, with `type = "object"` on a property, or with `format` on one.

## Compatibility

Every file that loads today still loads and means the same. A human step with no `input` asks as before, offers its `choices` as before, takes any text, and sets `answer` to a string.

`answer` is no longer always a string: its schema follows `input`, and stays `{ type = "string" }` when `input` is unset.

The page on outputs ([LRP-0017](#lrp-0017-outputs)), which names a human step's `answer`, gains the outputs of a form and the derived schema of `answer` when this LRP is implemented. Implemented on spec 1.2.0 it makes 1.2.1, and the field and outputs above are since that version.
