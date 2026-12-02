# stdio protocol

<img src="../assets/looprails.svg" alt="Looprail" width="160" align="right">

`looprail run --std` writes events to stdout and reads replies from stdin, one JSON object per line each way. Stdout carries nothing else. It is the run folder's `events.jsonl`, byte for byte, as [the runner](../docs/guide/run-folder.md#the-runner) says. Command output, harness stderr and looprail's own messages go to stderr.

A file that fails validation prints its errors on stderr, and stdout gets only the done line, `{"event":"done","exit":2,"end":"failed"}`. A looprail read from stdin uses up stdin, so no reply can come, and a human step or a failover then fails with `stdin is closed`.

Answer a question by its id, or by the step's name when no question with that id is waiting. A line that is not a JSON object, or holds none of `inputs`, `continue`, `answer`, `control` and `operator`, gets `bad input`.

Any reply may carry an `id`, which the `error` event the reply causes repeats as `reply`, so the process that wrote the reply knows its own. A reply appended to a run folder's `replies.jsonl` also carries `from`, which its writer adds and the run ignores.

The `run`, `operator_work` and `operator_turn` events carry the run's state, its pause state and controls, its resume command and its operator. Stdout carries them as `events.jsonl` does, and a client that ignores events it does not know needs no change for them. The `control` and `operator` replies act on what they show.

A run with an operator adds lines and nothing else: an `operator` event for each thing the operator does, and a failure's `question` sent again, under the id that waits, once the operator responded. A client that reads neither sees what it always has, and a run with no operator writes the same lines as before.

The stream stays small: what an agent thinks and does, what a command writes and the log records stay in the run folder, and each `step` event says where. Its `log` names the folder of the step run's records, and a shell step's `output_log` the file that holds its commands' output, both relative to the run folder. [The run folder](../docs/guide/run-folder.md#the-logs) says how the records are laid out.

There is no `live` event any more. It sent a line of an agent's thinking, or a tool call, while its step ran. Content is read by reference: a client that showed it reads the folder `step.log` names instead, following its files as they grow, and counts tool calls from `step.tools`.

## Events

<!-- BEGIN generated events -->
| Name | When |
| --- | --- |
| `design` | Once, before anything else the run sends and before its first step: the looprail's steps and how they connect, the steps of the looprails its looprail steps run included, and its named agents and limits. It names briefs by their paths and never holds their text. |
| `run` | The run's own state, whole, each time a part of it changes: starting once the looprail is loaded, running once its steps start, after the inputs and the checkpoint question, and done just before the done event. Each session of a run, the first and each --continue, starts again at starting, so a reader of the run folder's events.jsonl knows where a session begins. A title a person sets once the run ended appends the run's last run event to events.jsonl again, after the done event, with that title, so a front that reads the events later shows it. A file that does not load sends none. |
| `migrate` | Before the confirm event, the inputs event and anything that runs, when the looprail, or a looprail it runs, declares an older spec major: only for a new run a person starts with --web or the terminal UI, or with --std when the program driving it passes --offer-migrate. Never with plain --std, with --detach or --yes, for a run an MCP server starts, or for one that continues from a checkpoint: such a run fails before any step with an error event of error older spec, whose migrate field holds this event. The run waits for the migrate reply: update true writes the automatic steps of every file, sends the migrated event and goes on to the confirmation with --web or the terminal UI, or to the inputs event or the first step with --std, or, when a step is left by hand, ends the run, naming each place; false cancels the run. An update that fails gets an error event naming the reply, and the run waits again. |
| `migrated` | After the run updated the files of an older spec major and before it loads them again: once a migrate reply with update true wrote them, or once --migrate auto did. |
| `confirm` | Before anything runs, only for a new run a person starts with --web or the terminal UI. |
| `inputs` | Before anything runs, only when a static input is missing or wrong. |
| `error` | A reply, or an input the command line gave, is wrong, or a reply arrived that nothing is waiting for, or the run cannot start on a looprail of an older spec major. |
| `checkpoint` | Before any step, when the run folder holds a checkpoint and neither --continue nor --fresh was passed. |
| `proceed` | Before any step, when a continued run's checkpoint no longer matches the looprail, a brief or the inputs, and --force was not passed. |
| `step` | A step, or one item of a for_each step, changed state. |
| `state` | A run's [state] started or changed. |
| `question` | A human step, a failover or a step's agent asks a person. |
| `closed` | A question no longer waits: an answer that carries an id, or any answer to an agent's question, answered it, or the run stopped waiting, as when the run is cancelled or killed. |
| `operator` | The run's operator did something: it started, replaced one of its sessions, wrote a note on a step or on the run, ended an investigation, ran a script, proposed a fix step, gave up, reflected or failed, or a person ran its fix step, or, once the run ended with turns still queued, it asked whether to finish them and heard the answer. Only a run with an operator sends it, and the run never waits for it. When it failed, its failure question stands and is answered as before. text is at most 300 characters; the whole note is in the run folder's operator/notes.md. |
| `operator_work` | Only a run with an operator: each time one of the operator's running turns or its queue changes. |
| `operator_turn` | Only a run with an operator: a turn ended, or a person stopped it while it waited. |
| `limits` | How many units hold a slot of each limit key, and how many wait for one. |
| `done` | Always the last line of a session, but for a run event that carries a title a person set once the run ended. |

### `design`

Once, before anything else the run sends and before its first step: the looprail's steps and how they connect, the steps of the looprails its looprail steps run included, and its named agents and limits. It names briefs by their paths and never holds their text.

```json
{
  "agents": [
    {
      "files": [
        "/w/.agents/looprails/change.toml",
        "/w/.agents/looprails/review.toml"
      ],
      "lifetime": "run",
      "llm": [
        {
          "model": "opus",
          "provider": "claude-agent-acp"
        }
      ],
      "name": "coder"
    }
  ],
  "description": "Changes the code and checks it.",
  "event": "design",
  "limits": {
    "agent.claude-agent-acp": 2
  },
  "looprail": "change",
  "path": "/w/.agents/looprails/change.toml",
  "state": [
    {
      "default": "quick",
      "description": "How careful the review is.",
      "name": "mode",
      "schema": {
        "enum": [
          "quick",
          "deep"
        ],
        "type": "string"
      }
    }
  ],
  "steps": [
    {
      "agents": [
        "coder"
      ],
      "brief": "/w/.agents/briefs/code.md",
      "description": "Writes the change.",
      "kind": "agent",
      "step": "code"
    },
    {
      "description": "Reviews the change.",
      "for_each": "{{ steps.code.outputs.parts }}",
      "kind": "looprail",
      "needs": [
        "code"
      ],
      "runs": {
        "description": "Reviews one part.",
        "looprail": "review",
        "path": "/w/.agents/looprails/review.toml",
        "state": [
          {
            "description": "The problems not yet fixed.",
            "name": "errors",
            "schema": {
              "items": {
                "properties": {
                  "file": {
                    "type": "string"
                  },
                  "message": {
                    "type": "string"
                  }
                },
                "required": [
                  "file",
                  "message"
                ],
                "type": "object"
              },
              "type": "array"
            }
          }
        ],
        "state_outputs": {
          "open": "errors"
        }
      },
      "state": [
        "mode"
      ],
      "step": "review",
      "takes": [
        {
          "output": "parts",
          "step": "code"
        }
      ]
    },
    {
      "agents": [
        "coder"
      ],
      "brief": "/w/.agents/briefs/check.md",
      "description": "Checks the part.",
      "kind": "agent-gate",
      "on_fail": "review/fix",
      "state": [
        "errors"
      ],
      "step": "review/check"
    },
    {
      "brief": "/w/.agents/briefs/fix.md",
      "description": "Fixes what the check found.",
      "kind": "agent",
      "needs": [
        "review/check"
      ],
      "step": "review/fix"
    },
    {
      "description": "Passes once no problem is left.",
      "kind": "shell-gate",
      "needs": [
        "review/fix"
      ],
      "on_fail": "review/check",
      "state_file": true,
      "step": "review/clean"
    }
  ]
}
```

| Field | Type | What |
| --- | --- | --- |
| `agents` | array | The named agents the looprail and those it runs define, each once. Absent when none does. |
| `agents.files` | array of string | The absolute paths of the looprail files that define it. |
| `agents.lifetime` | string | How long its session lives: step, item or run. |
| `agents.llm` | array | Its llm rows, in the order a session tries them. |
| `agents.llm.command` | array of string | The row's command. Absent when it names a provider. |
| `agents.llm.model` | string | The row's model. Absent when it leaves the model to the harness. |
| `agents.llm.provider` | string | The row's provider. Absent when it names a command. |
| `agents.name` | string | The agent's name. |
| `description` | string | The looprail's description. Absent when it has none. |
| `event` | string | Always design. |
| `limits` | object | The max_parallel of each limit key the files set, resolved as the run resolves them: the looprail's own, else the largest a looprail it runs sets. A --limit is not in it; the limits event shows the caps the run counts against. Absent when no file sets one. |
| `looprail` | string | The looprail's name. |
| `path` | string | The looprail file's absolute path. |
| `state` | array | The entries of the looprail's [state], in the file's order. Absent when it declares none. |
| `state.default` | any | The value the run starts the entry with. Absent when the file sets none, and the entry starts as the empty value of its schema's type. |
| `state.description` | string | What the entry holds. |
| `state.name` | string | The entry's name, as {{ state.<name> }} references it. |
| `state.schema` | object | The entry's JSON Schema: its type and bounds. |
| `steps` | array | Every step, in the file's order, each looprail step followed by the steps of the looprail it runs. |
| `steps.agents` | array of string | The named agents the step and its overrides use. Absent when it names none. |
| `steps.brief` | string | The absolute path of the step's brief file. Absent when it has none. |
| `steps.description` | string | The step's description. |
| `steps.for_each` | string | What the step runs once per item of, as the file writes it. Absent for a step that runs once. |
| `steps.kind` | string | The step's kind. |
| `steps.needs` | array of string | The steps it needs, named as steps.step names them. Absent when it needs none. |
| `steps.on_fail` | string | The step a gate's rejection goes to, named as steps.step names it. Absent when none. |
| `steps.runs` | object | The looprail a looprail step runs. Absent for any other kind. |
| `steps.runs.description` | string | Its description. Absent when it has none. |
| `steps.runs.looprail` | string | Its name. |
| `steps.runs.path` | string | Its file's absolute path. |
| `steps.runs.state` | array | The entries of its [state], as state holds the looprail's own. Absent when it declares none. |
| `steps.runs.state.default` | any | As state.default. |
| `steps.runs.state.description` | string | As state.description. |
| `steps.runs.state.name` | string | As state.name. |
| `steps.runs.state.schema` | object | As state.schema. |
| `steps.runs.state_outputs` | object | Each of its [outputs] whose from is {{ state.<name> }}, by output name, to the name of the state entry it hands back. Absent when none is. |
| `steps.state` | array of string | The state entries the step's text references as {{ state.<name> }}, in its run, when, for_each, brief and request fields, each once, in the order [state] declares them. Absent when it references none. |
| `steps.state_file` | boolean | True on a shell or shell-gate step whose run names $LOOPRAIL_STATE or ${LOOPRAIL_STATE}, the file that holds the state. Writing $LOOPRAIL_STATE_UPDATES alone does not set it. Absent otherwise. |
| `steps.step` | string | The step's name as a step event names it, without the item: <looprail step>/<step> for a step of a looprail step. |
| `steps.takes` | array | The step outputs the step's text references as {{ steps.<step>.outputs.<name> }}, each once, in the order of the steps they come from. Absent when it references none. |
| `steps.takes.output` | string | The output's name. |
| `steps.takes.step` | string | The step the output comes from, named as steps.step names it. |

### `run`

The run's own state, whole, each time a part of it changes: starting once the looprail is loaded, running once its steps start, after the inputs and the checkpoint question, and done just before the done event. Each session of a run, the first and each --continue, starts again at starting, so a reader of the run folder's events.jsonl knows where a session begins. A title a person sets once the run ended appends the run's last run event to events.jsonl again, after the done event, with that title, so a front that reads the events later shows it. A file that does not load sends none.

```json
{
  "checkpoint": "checkpoint.json",
  "controls": true,
  "dir": "/work/.looprail/runs/change-ab12cd34",
  "event": "run",
  "inputs": {
    "": {
      "slug": "fix-login"
    },
    "checks[1]/": {
      "target": "unit"
    }
  },
  "logs": "logs",
  "operator": true,
  "pause": "paused",
  "state": "running",
  "title": "Fix the login fixture",
  "title_by": "person"
}
```

| Field | Type | What |
| --- | --- | --- |
| `checkpoint` | string | The run's checkpoint, relative to dir: checkpoint.json, which exists while the run has something to continue from. Absent with dir. |
| `controls` | boolean | Set while the run takes a control reply: pause, resume or kill. |
| `dir` | string | The run folder, absolute, once the run knows it: after the inputs are in. Absent before. |
| `event` | string | Always run. |
| `inputs` | object | Each run's input values, the derived ones included, by the prefix its steps show under: the empty key for the run itself, and as checks[1]/ for a looprail step's run. Absent before the run starts. |
| `logs` | string | The run's log folder, relative to dir: logs. Absent with dir. |
| `operator` | boolean | Set while the run has an operator an operator reply can ask, have reflect, or stop a turn of. |
| `pause` | string | pausing while the units that started before a pause finish, paused once they did. Absent while the run goes. |
| `resume` | string | On the last run event, the command that continues the run, when it stopped with its checkpoint kept. Absent otherwise. |
| `state` | string | starting, running or done. |
| `title` | string | The run's title, once a person or its operator set one: a person's, set with the title reply, wins over the operator's. Absent before. |
| `title_by` | string | Who set title: operator or person. Absent with title. |

### `migrate`

Before the confirm event, the inputs event and anything that runs, when the looprail, or a looprail it runs, declares an older spec major: only for a new run a person starts with --web or the terminal UI, or with --std when the program driving it passes --offer-migrate. Never with plain --std, with --detach or --yes, for a run an MCP server starts, or for one that continues from a checkpoint: such a run fails before any step with an error event of error older spec, whose migrate field holds this event. The run waits for the migrate reply: update true writes the automatic steps of every file, sends the migrated event and goes on to the confirmation with --web or the terminal UI, or to the inputs event or the first step with --std, or, when a step is left by hand, ends the run, naming each place; false cancels the run. An update that fails gets an error event naming the reply, and the run waits again.

```json
{
  "event": "migrate",
  "file": "looprail.toml",
  "files": [
    {
      "automatic": 14,
      "by_hand": 0,
      "diff": "--- looprail.toml\n+++ looprail.toml\n@@ -1 +1 @@\n-spec_version = \"0.9.0\"\n+spec_version = \"1.0.0\"\n",
      "dirty": false,
      "path": "looprail.toml",
      "tracked": true,
      "version": "0.9.0",
      "writable": true
    },
    {
      "automatic": 6,
      "backup": "review.toml.bak",
      "by_hand": 1,
      "diff": "--- review.toml\n+++ review.toml\n@@ -1 +1 @@\n-spec_version = \"0.9.0\"\n+spec_version = \"1.0.0\"\n",
      "dirty": true,
      "path": "review.toml",
      "places": [
        {
          "field": "agents.reviewer.llm[0].provider",
          "fix": "llm-removed-provider",
          "line": 12,
          "text": "Replace an llm row of a removed provider with a harness and a model."
        }
      ],
      "step": "code/review",
      "tracked": false,
      "version": "0.9.0",
      "writable": true
    }
  ],
  "from_version": "0.9.0",
  "to_version": "1.0.0"
}
```

| Field | Type | What |
| --- | --- | --- |
| `event` | string | Always migrate. |
| `file` | string | The looprail the run was started on. |
| `files` | array | One entry per file the run would load, the looprail first. |
| `files.automatic` | integer | The count of the file's automatic steps, which updating it writes. |
| `files.backup` | string | The path of the copy the file would get before it is written. Absent when it would get none. |
| `files.by_hand` | integer | The count of the file's steps left by hand, which updating it leaves untouched. |
| `files.diff` | string | The unified diff of the automatic steps. Absent when none changes the file. |
| `files.dirty` | boolean | True when the file has changes git has not committed. |
| `files.path` | string | The file's path. |
| `files.places` | array | One entry per place of the file left by hand. |
| `files.places.field` | string | The field of the place. |
| `files.places.fix` | string | The fix id of the guide's step. |
| `files.places.line` | integer | The line of the place in the file. |
| `files.places.text` | string | The text of the guide's step. |
| `files.step` | string | The step that runs the file, as its path such as code/review. Absent for the looprail the run was started on. |
| `files.tracked` | boolean | True when git tracks the file. |
| `files.version` | string | The spec version the file declares. |
| `files.writable` | boolean | True when the file can be written. |
| `from_version` | string | The spec version the looprail declares. |
| `to_version` | string | The spec version the files would be updated to. |

### `migrated`

After the run updated the files of an older spec major and before it loads them again: once a migrate reply with update true wrote them, or once --migrate auto did. When by_hand is 0 the run goes on to the confirm event when it sends one, as with --web or the terminal UI, and to the inputs event or the first step otherwise, as with --std; otherwise it ends before any step, and each place left by hand is the migrate event's.

```json
{
  "by_hand": 1,
  "event": "migrated",
  "file": "looprail.toml",
  "files": [
    {
      "by_hand": 0,
      "path": "looprail.toml"
    },
    {
      "backup": "review.toml.0.9.0.bak",
      "by_hand": 1,
      "path": "review.toml"
    }
  ],
  "to_version": "1.0.0"
}
```

| Field | Type | What |
| --- | --- | --- |
| `by_hand` | integer | The count of the places of every file left by hand. The run starts only when it is 0. |
| `event` | string | Always migrated. |
| `file` | string | The looprail the run was started on. |
| `files` | array | One entry per file the update wrote, the looprail first. |
| `files.backup` | string | The path of the copy of the file as it was, which a file git does not track gets. Absent when it got none. |
| `files.by_hand` | integer | The count of the file's places left by hand. |
| `files.path` | string | The file's path. |
| `to_version` | string | The spec version the files were updated to. |

### `confirm`

Before anything runs, only for a new run a person starts with --web or the terminal UI. Never with --std or --detach, for a run an MCP server starts, for one that continues from a checkpoint, or with --yes. The run waits for the confirm reply: start true starts it, false cancels it. A wrong value gets a bad input error, with field an input's name, or models.<agent>, limits.<key> or kinds.<kind>, and the run waits again. It replaces the inputs event: a required input is asked for here.

```json
{
  "agents": [
    {
      "models": [
        "claude opus-5-5",
        "codex gpt-5"
      ],
      "name": "coder",
      "pinned": 3
    }
  ],
  "event": "confirm",
  "file": "looprail.toml",
  "inputs": [
    {
      "description": "A short name for the branch.",
      "name": "slug",
      "schema": {
        "type": "string"
      },
      "source": "given",
      "value": "fix-login"
    },
    {
      "default": 2,
      "name": "count",
      "schema": {
        "minimum": 1,
        "type": "integer"
      },
      "source": "default",
      "value": 2
    }
  ],
  "kinds": [
    {
      "key": "agent",
      "max": 30,
      "source": "default"
    }
  ],
  "limits": [
    {
      "key": "agent.claude-agent-acp",
      "max": 2,
      "source": "file"
    },
    {
      "key": "shell",
      "source": "none"
    }
  ]
}
```

| Field | Type | What |
| --- | --- | --- |
| `agents` | array | One entry per named agent, in name order. An agent with one model is shown, and not changed. |
| `agents.models` | array of string | The agent's configured models, each as its provider and model, in the order the agent tries them. |
| `agents.name` | string | The agent's name. |
| `agents.pinned` | integer | The index in models of the one model the run is pinned to, which it never fails over from. Absent when the agent uses its models in order. |
| `event` | string | Always confirm. |
| `file` | string | The looprail's path, or - when it comes on stdin. |
| `inputs` | array | One entry per static input, in the file's order, with the value the run would take. |
| `inputs.default` | any | The value an empty answer takes. Absent means the input is required. |
| `inputs.description` | string | What the input is for. |
| `inputs.name` | string | The input's name. |
| `inputs.schema` | object | The input's JSON Schema: its type and bounds. |
| `inputs.source` | string | Where value comes from: given, default or required. |
| `inputs.value` | any | The value the run would take: the one the command line gave, else the default. Absent for a required input nothing gave. |
| `kinds` | array | The kind limits, which cap the steps of a kind across every run of your home. |
| `kinds.key` | string | The kind: agent, shell, mcp or api. |
| `kinds.max` | integer | The cap on steps of the kind running at once across every run. |
| `kinds.source` | string | Where the cap comes from: default or flag. |
| `limits` | array | The limits that cap this run's steps, one per key a step counts against. |
| `limits.key` | string | The limit's key: shell, agent.<command> or decision-model.<provider>. |
| `limits.max` | integer | The cap on steps of the key running at once in this run. Absent when no cap holds. |
| `limits.source` | string | Where the cap comes from: file, nested (only a looprail it runs sets it), flag or none. |

### `inputs`

Before anything runs, only when a static input is missing or wrong. An input with no default is required.

```json
{
  "event": "inputs",
  "fields": [
    {
      "description": "A short name for the branch.",
      "name": "slug",
      "schema": {
        "minLength": 1,
        "type": "string"
      }
    },
    {
      "default": 2,
      "description": "How many to make.",
      "name": "count",
      "schema": {
        "minimum": 1,
        "type": "integer"
      }
    }
  ]
}
```

| Field | Type | What |
| --- | --- | --- |
| `event` | string | Always inputs. |
| `fields` | array | One entry per static input still to ask for, in the file's order. |
| `fields.default` | any | The value an empty answer takes. Absent means the input is required. |
| `fields.description` | string | What the input is for. |
| `fields.name` | string | The input's name. |
| `fields.schema` | object | The input's JSON Schema: its type and bounds. |

### `error`

A reply, or an input the command line gave, is wrong, or a reply arrived that nothing is waiting for, or the run cannot start on a looprail of an older spec major. error is bad input (with message, field when it is about one input, continue, control, operator or a field of an answer, and id when an agent's question refused the answer), not waiting (with id or step for an answer, or message for the other replies), refused (with message) for a control or operator reply the run would not do, or older spec (with message and migrate) when the looprail, or a looprail it runs, declares an older spec major and the run was not offered to update the files: with plain --std, --detach or --yes, --migrate auto with a step left by hand, a run an MCP server starts, one that continues from a checkpoint, or a looprail on stdin. The run then ends before any step. An error a reply caused carries the reply's id as reply, when the reply had one.

```json
{
  "error": "older spec",
  "event": "error",
  "message": "looprail.toml declares spec 0.9.0, and this looprail reads 1.0.0; update it before it runs. Update the files with looprail migrate --write looprail.toml",
  "migrate": {
    "event": "migrate",
    "file": "looprail.toml",
    "files": [
      {
        "automatic": 14,
        "by_hand": 0,
        "diff": "--- looprail.toml\n+++ looprail.toml\n@@ -1 +1 @@\n-spec_version = \"0.9.0\"\n+spec_version = \"1.0.0\"\n",
        "dirty": false,
        "path": "looprail.toml",
        "tracked": true,
        "version": "0.9.0",
        "writable": true
      }
    ],
    "from_version": "0.9.0",
    "to_version": "1.0.0"
  }
}
```

| Field | Type | What |
| --- | --- | --- |
| `error` | string | bad input, not waiting, refused or older spec. |
| `event` | string | Always error. |
| `field` | string | The input the bad input is about, or continue, control or operator, or the field of an answer, such as action or values. |
| `id` | string | The question id a not waiting answer named, or the agent's question whose answer a bad input refused. |
| `message` | string | Why a bad input or a refused reply was refused, which reply was not waited for, or why an older spec run did not start and how to update its files. |
| `migrate` | object | On older spec only: what updating the files would do, with every field of the migrate event. |
| `migrate.event` | string | The migrate event's event: Always migrate. |
| `migrate.file` | string | The migrate event's file: The looprail the run was started on. |
| `migrate.files` | array | The migrate event's files: One entry per file the run would load, the looprail first. |
| `migrate.files.automatic` | integer | The migrate event's files.automatic: The count of the file's automatic steps, which updating it writes. |
| `migrate.files.backup` | string | The migrate event's files.backup: The path of the copy the file would get before it is written. Absent when it would get none. |
| `migrate.files.by_hand` | integer | The migrate event's files.by_hand: The count of the file's steps left by hand, which updating it leaves untouched. |
| `migrate.files.diff` | string | The migrate event's files.diff: The unified diff of the automatic steps. Absent when none changes the file. |
| `migrate.files.dirty` | boolean | The migrate event's files.dirty: True when the file has changes git has not committed. |
| `migrate.files.path` | string | The migrate event's files.path: The file's path. |
| `migrate.files.places` | array | The migrate event's files.places: One entry per place of the file left by hand. |
| `migrate.files.places.field` | string | The migrate event's files.places.field: The field of the place. |
| `migrate.files.places.fix` | string | The migrate event's files.places.fix: The fix id of the guide's step. |
| `migrate.files.places.line` | integer | The migrate event's files.places.line: The line of the place in the file. |
| `migrate.files.places.text` | string | The migrate event's files.places.text: The text of the guide's step. |
| `migrate.files.step` | string | The migrate event's files.step: The step that runs the file, as its path such as code/review. Absent for the looprail the run was started on. |
| `migrate.files.tracked` | boolean | The migrate event's files.tracked: True when git tracks the file. |
| `migrate.files.version` | string | The migrate event's files.version: The spec version the file declares. |
| `migrate.files.writable` | boolean | The migrate event's files.writable: True when the file can be written. |
| `migrate.from_version` | string | The migrate event's from_version: The spec version the looprail declares. |
| `migrate.to_version` | string | The migrate event's to_version: The spec version the files would be updated to. |
| `reply` | string | The id of the reply that caused the error. Absent when the reply had none, and for an error of the inputs the command line gave. |
| `step` | string | The step a not waiting answer named. |

### `checkpoint`

Before any step, when the run folder holds a checkpoint and neither --continue nor --fresh was passed. Nothing runs until the reply comes.

```json
{
  "dir": "/work/.looprail/runs/change-ab12cd34",
  "event": "checkpoint",
  "finished": [
    "branch"
  ],
  "saved": "2026-11-09T10:00:00Z"
}
```

| Field | Type | What |
| --- | --- | --- |
| `dir` | string | The run folder. |
| `event` | string | Always checkpoint. |
| `finished` | array of string | The steps the checkpoint marks finished. |
| `saved` | string | When the checkpoint was saved, RFC 3339. |

### `proceed`

Before any step, when a continued run's checkpoint no longer matches the looprail, a brief or the inputs, and --force was not passed. Nothing runs until the continue reply comes: true continues anyway, false ends the run as a refused continue.

```json
{
  "dir": "/work/.looprail/runs/change-ab12cd34",
  "event": "proceed",
  "why": "the looprail file changed since the checkpoint"
}
```

| Field | Type | What |
| --- | --- | --- |
| `dir` | string | The run folder. |
| `event` | string | Always proceed. |
| `why` | string | Why the checkpoint no longer matches. |

### `step`

A step, or one item of a for_each step, changed state. finished_at is set only once it ended. tokens.in and tokens.out count the turns that ended; tokens.context is the size of a turn still running, and a step event goes out, status unchanged, each time a harness reports one, and each time what an agent step waits for (waiting) changes, and each time an agent's tool call that changed or read files or ran a command finished, and each time a shell step starts a command. A continued run starts the token count and the changes again. The first step event of a run comes with one for every other step of the file, in the file's order, the pending ones included, so a reader knows all the steps before any runs. A step a checkpoint marks finished is sent once, as passed or skipped, when a continued run starts. A looprail step's steps are named <looprail step>[<item>]/<step>, and carry loop_path, which tells the loops of a looprail step that runs more than once apart. What an agent thinks and the tool calls it makes, and what a shell step's commands write, are not sent: a reader follows them in the folder log names, and in the file output_log names, while the step runs. A tool call adds one to tools but sends no event of its own.

```json
{
  "accepted": true,
  "brief": "/w/briefs/check.md",
  "changes": {
    "added": 231,
    "files_edited": 3,
    "files_read": 12,
    "removed": 23
  },
  "event": "step",
  "files": {
    "commands": [
      "go test ./internal/check"
    ],
    "edited": [
      "internal/check/check.go"
    ],
    "read": [
      "go.mod",
      "internal/check/check.go"
    ]
  },
  "finished_at": "2026-11-09T10:03:07Z",
  "input": "brief check.md",
  "item": 2,
  "label": "\"internal/check\"",
  "log": "logs/0001/check~1~2",
  "loops": 1,
  "model": "claude-agent-acp opus",
  "output": "verdict=pass",
  "outputs": {
    "verdict": "pass"
  },
  "run_changes": {
    "added": 1231,
    "files_edited": 17,
    "files_read": 42,
    "removed": 123
  },
  "started_at": "2026-11-09T10:00:00Z",
  "status": "passed",
  "step": "check",
  "tokens": {
    "in": 120400,
    "out": 6100
  },
  "tools": 14
}
```

| Field | Type | What |
| --- | --- | --- |
| `accepted` | boolean | Set on a gate: whether it accepted. |
| `brief` | string | The absolute path of an agent step's brief. |
| `changes` | object | What the step's agents changed and read over every loop so far, counted from their finished tool calls, not from git. Absent before they changed or read anything. |
| `changes.added` | integer | Lines the step's edits added: the lines of a diff's newText outside its common lines with oldText, every line of a new file. |
| `changes.files_read` | integer | Distinct files the step's read tool calls named. |
| `changes.removed` | integer | Lines the step's edits removed: the lines of a diff's oldText outside its common lines with newText. |
| `error` | string | Why a failed step failed. |
| `event` | string | Always step. |
| `feedback` | string | What the person who asked for the retry said, in a retry or a feedback answer, absent when they said nothing. The step event of each retry carries its own. |
| `files` | object | Which files the step's agents read and edited and which commands the step ran, over every loop so far: an agent's execute tool calls, failed ones included, and each command of a shell step's run. Sent when a list changed and when the step's status did, absent otherwise: keep the last one sent. Each list keeps its first 200 entries and counts the rest in its _dropped field. |
| `files.commands` | array of string | The commands the step ran, in order, repeats included. |
| `files.commands_dropped` | integer | Commands run past the first 200, not listed. Left out when none. |
| `files.edited` | array of string | Distinct files the step's edit tool calls changed, in the order first edited, relative to the step's working directory when inside it. |
| `files.edited_dropped` | integer | Files edited past the first 200, not listed. Left out when none. |
| `files.read` | array of string | Distinct files the step's read tool calls named, in the order first read, relative to the step's working directory when inside it. |
| `files.read_dropped` | integer | Files read past the first 200, not listed. Left out when none. |
| `finished_at` | string | When the step ended, RFC 3339. Absent while it runs. |
| `input` | string | One line on what the step is given. |
| `item` | integer | The for_each item, from 0. Absent for a step that does not run per item. |
| `label` | string | On a for_each item's event: the item's value from the list the step runs over, as JSON, cut to 300 characters. |
| `log` | string | The folder, relative to the run folder, that holds the log records of the step's latest run, or of the item's: its agent's thinking, messages and tool calls, its commands and the output of those that failed, as JSONL files. A reader follows it to show what a running step does. Absent for a step that did not run in this invocation, such as one a checkpoint marks finished, and on the events of a for_each step itself, whose items carry their own. |
| `loop_path` | string | On a step of a looprail step's run: step with the loop of each looprail step above it after its name, from 1, as wave@1[0]/w@3[0]/ci for wave[0]/w[0]/ci in w's third loop. The steps of two loops of a looprail step share their step and differ in loop_path. Absent on the run's own steps. |
| `loops` | integer | How many times the step has run, counting the one in flight. |
| `model` | string | The harness and model of an agent step. A named agent shows its live llm row, a Claude row with its pinned version, such as `claude-agent-acp claude-opus-5-5`. |
| `note` | string | The run's operator's latest note on the step, cut to 300 characters as its operator event's text is. Absent before it wrote one. |
| `outcome` | string | limited for a usage limit, rejected for a gate whose verdict or exit was not accepted, as against a crash. Absent otherwise. |
| `output` | string | One line on what the step produced. |
| `output_log` | string | The output.log, relative to the run folder, of a shell or shell-gate step's latest run, or of the item's: the whole output of its commands, appended as they write. Absent for any other step, and wherever log is absent. |
| `outputs` | object | What the step, or the item, wrote, once it ended: its outputs, or for a for_each step entries, one per item with the item's fields and the outputs the step added for it. A looprail step's steps carry theirs too. Absent while it runs and when it wrote none. |
| `outputs.<name>` | any | One output, by its name, as the step wrote it. |
| `retry` | integer | Which retry of its loop the step runs, after a person answered its failure with the action retry or feedback: 1 for the first. Absent before any retry. Retries do not count in loops. |
| `run_changes` | object | The whole run's changes so far, those of its looprail steps included, on every step event once the run's agents changed or read anything. Each count only grows. |
| `run_changes.added` | integer | Lines the run's edits added so far. |
| `run_changes.files_read` | integer | Distinct files the run's agents read so far, each counted once whichever step read it. |
| `run_changes.removed` | integer | Lines the run's edits removed so far. |
| `session` | string | Why the step's named agent got a new session in place of the live one its lifetime shares: the harness exited, the live row hit a usage limit, or the step's cwd, env or MCP servers differ from the live session's. Absent when the step reuses the live session or starts the first. |
| `start_state` | string | For a looprail that declares [state]: the start-state.json, relative to the run folder, that holds the run's state as the step's latest run, or the item's, saw it at its start, as a JSON object. Absent wherever log is absent, and for a file that declares no [state]. |
| `started_at` | string | When the step started, RFC 3339. |
| `status` | string | The step's status: pending, running, passed, failed or skipped. |
| `step` | string | The step's name, or <looprail step>[<item>]/<step> for a step of a looprail step. |
| `tokens` | object | What the step's agents spent over every loop so far. |
| `tokens.context` | integer | The context size of a turn still running. |
| `tokens.in` | integer | Input tokens of the turns that ended, cached tokens included. |
| `tokens.out` | integer | Output tokens of the turns that ended. |
| `tools` | integer | How many tool calls the step's agents started over every loop so far; on an item's event, the item's. Absent before the first. |
| `waiting` | string | What a running agent step waits for once its agent's turn ended, such as 2 background tasks: looprail-dev test affected, sleep 60. Absent when it waits for nothing, and on a step that ended. |

### `state`

A run's [state] started or changed. Only a looprail that declares [state] sends it, and each looprail step's run of a file that declares one: once as the run's steps start, with the state it starts from, and after each change a step makes, with the change. A continued run sends the run's first state event again, with the state its checkpoint kept. Each run of a looprail step has its own, with its own loop_path, so a looprail step that ran three times sends three that start from the defaults. The events of one run go out in the order it applied the changes.

```json
{
  "change": {
    "at": "2026-11-09T10:00:00Z",
    "loop": 1,
    "name": "failures",
    "op": "append",
    "step": "ticket[1]/checks/lint"
  },
  "event": "state",
  "loop_path": "ticket@1[1]/checks@2/",
  "run": "ticket[1]/checks/",
  "values": {
    "checked": 1,
    "failures": [
      {
        "file": "cmd/billing/main.go",
        "message": "imported and not used: fmt"
      }
    ]
  }
}
```

| Field | Type | What |
| --- | --- | --- |
| `change` | object | The change that made values. Absent on the run's first state event of a session, which holds the state it starts from. |
| `change.at` | string | When the run applied it, RFC 3339 in UTC. |
| `change.item` | integer | The for_each item that made it, from 0. Absent for a step that does not run per item. |
| `change.loop` | integer | The run of the step that made it, from 1, as the step's loops counts them. |
| `change.name` | string | The entry it changed. |
| `change.op` | string | set, which replaced the entry, or append, which added to a list. |
| `change.step` | string | The step that made the change, named as its step events name it. |
| `event` | string | Always state. |
| `loop_path` | string | On a looprail step's run: how its step events' loop_path starts, as ticket@1[1]/checks@2/, which tells the runs of a looprail step that runs more than once apart. Absent for the run itself. |
| `run` | string | The run whose state it is: the prefix its steps show under, as the keys of the run event's inputs, as ticket[1]/checks/. Empty for the run itself. |
| `values` | object | The run's whole state now, each entry by its name. |

### `question`

A human step, a failover or a step's agent asks a person. id is q1, q2, ... in the order the run asks, unique within the run. A failover's question carries failure and the choices retry, skip and stop, or skip and stop once the step spent its max_retries, with feedback (while retries are left) and ask after them when a failed gate's on_fail target, or the gate itself, names an agent whose session is live; a human step's carries the choices it declares. An answer to a failover that names no offered action is refused and the question asked again. A client that reads neither still gets an ask it can answer with text: a failover's ends in Continue, or stop? A question whose id already waits replaces it: the run's operator sends a failure's question again with its response in failure.operator and, when it proposes a fix step, the choice fix, and an answer is checked against the choices of the latest one. A client that keeps only the first still gets an answer accepted, but not fix. A question with about set is about no step, and its step is empty: about operator_queue is the run's operator asking, once the run ended and its result was recorded, whether to finish the turns it still has queued, the choices finish and close, before the done event. Answered close, or not answered in 30 seconds, the operator closes as a run with no question does. A question with source agent is one a step's agent asks: kind says the shape of the answer it wants, with options, schema, default and attachments, and proposal the answer the run's operator proposes, sent again under the same id once it has one. Its ask and choices stay as the agent's question fills them, so a client that reads only those can still answer it. Answered with no reply id, it is followed by a closed event all the same.

```json
{
  "ask": "Step ci failed: run[0] (sh ci.sh) exited 1\nFAIL TestLogin. Continue, or stop?",
  "choices": [
    "retry",
    "skip",
    "stop",
    "feedback",
    "ask"
  ],
  "event": "question",
  "failure": {
    "error": "run[0] (sh ci.sh) exited 1",
    "log": "/w/.looprail/runs/x/logs/0001/ci~1",
    "output": "FAIL TestLogin",
    "reply": "The login fixture is missing from testdata.",
    "summary": "TestLogin fails"
  },
  "id": "q3",
  "step": "ci"
}
```

| Field | Type | What |
| --- | --- | --- |
| `about` | string | What a question about no step is about: operator_queue when the run ended while its operator had turns queued, and it asks whether to finish them (finish) or close the run (close). Absent for a step's question. |
| `ask` | string | The question, as the step asked it. |
| `attachments` | array | The files the question shows, which looprail carries by path, not by content. Absent when none. |
| `attachments.label` | string | What the file is. Absent when none. |
| `attachments.path` | string | The file's absolute path. |
| `attachments.size` | integer | The file's size in bytes. |
| `attachments.type` | string | The file's media type, such as text/plain. |
| `choices` | array of string | The actions an answer may name: retry, skip and stop for a failure (skip and stop alone once the step spent its max_retries), followed by feedback (while retries are left) and ask when the failed step is a gate and the named agent of its on_fail target, or its own, has a live session, or a human step's declared choices, and fix once the run's operator proposed a fix step for the failure. Absent when the question offers none. |
| `default` | any | The answer the agent suggests, in the shape of values. Absent when none. |
| `event` | string | Always question. |
| `failure` | object | Set when a step failed and asks whether to go on. |
| `failure.error` | string | The step's error, without the output tail. |
| `failure.log` | string | The absolute path of the failed step run's log folder, `logs/<session>/<step>~<loop>[~<item>]/`, whose records hold the failed command's whole output, the records of a failed api or mcp call, or the failed agent's thoughts, messages and tool calls. |
| `failure.operator` | object | The run's operator's response once it investigated the failure, in the fixed sections of LRP-0025. It recommends; a person decides. Absent with no operator and before its response. |
| `failure.operator.access_missing` | array | The access the operator did not have, one entry per request. Absent when it had all it needed, which shows as none. |
| `failure.operator.access_missing.what` | string | What the operator could not reach. |
| `failure.operator.access_missing.why` | string | Why it would have helped. |
| `failure.operator.confidence` | string | How sure the operator is of the likely cause: high, medium or low. |
| `failure.operator.fix` | object | A fix step the operator proposes, which the choice fix runs as the step fix-<number> of this run only. Absent when it proposes none. |
| `failure.operator.fix.brief` | string | The brief an agent fix step runs. Absent for a shell fix step. |
| `failure.operator.fix.commands` | array of string | The commands a shell fix step runs. Absent for an agent fix step. |
| `failure.operator.fix.description` | string | What the fix step does. |
| `failure.operator.fix.kind` | string | shell for a step that runs commands, agent for one that runs a brief. |
| `failure.operator.fix.number` | integer | The proposal's number, as in operator/proposals/<number>.toml. |
| `failure.operator.likely_cause` | string | The likely cause. Absent when the operator gave up. |
| `failure.operator.looked_at` | array of string | What the operator looked at, when it gave up. |
| `failure.operator.recommended` | object | The answer the operator recommends. Absent when it recommends none. |
| `failure.operator.recommended.choice` | string | One of the question's choices. |
| `failure.operator.recommended.evidence` | string | What the recommendation rests on, such as log lines. |
| `failure.operator.recommended.text` | string | The feedback text to answer with. Absent when none. |
| `failure.operator.ruled_out` | array of string | What the operator ruled out, when it gave up. |
| `failure.operator.verdict` | string | answer when the operator responded with its sections, give_up when it found no answer, stopped when a person stopped it from the web page; neither of the last two counts as resolved. |
| `failure.operator.what_happened` | string | What happened, in the operator's words. |
| `failure.operator.would_help` | array of string | What else would help find the cause. |
| `failure.output` | string | The end of the failed command's output: its last 80 lines, at most about 8 KB. Absent when the failure was not a command's. |
| `failure.reply` | string | What the agent's live session answered the last ask. The question is asked again with it after each ask. Absent before any. |
| `failure.session_error` | string | Why the last ask or feedback to the agent's live session, or the fix that runs before a retry with feedback of a step that is not an agent step, failed or timed out. The question is asked again with it, and the step did not run again. Absent when the last session worked. |
| `failure.summary` | string | At most four sentences, written in the live session of an agent that saw the work, on what failed and the likely cause; a fixed sentence for a usage limit; or could not generate summary when that session did not answer in 10 seconds. Absent when no live agent session saw the work. |
| `id` | string | The question's id, q1, q2, ... in the order the run asks. |
| `item` | integer | The for_each item, when the step runs per item. |
| `kind` | string | The shape of the answer an agent's question wants: text, confirm, choice, multi_choice or form. Absent for any other question. |
| `options` | array | The options of a choice or multi_choice question, in order. Absent for other kinds. |
| `options.description` | string | More about the option. Absent when none. |
| `options.id` | string | The option's id, which an answer's values names. |
| `options.label` | string | What the option says. Absent when the id says it. |
| `proposal` | object | The answer the run's operator proposes to an agent's question. It proposes; a person decides. Absent with no operator and before its proposal. |
| `proposal.evidence` | string | What the proposal rests on. |
| `proposal.text` | string | A note to answer with. Absent when none. |
| `proposal.value` | any | The proposed answer, in the shape of values. Absent when the operator proposes only a text. |
| `schema` | object | The JSON Schema of a form question's answer: an object of flat fields. Absent for other kinds. |
| `source` | string | agent for a question a step's agent asks. Absent for a failover's, a human step's and the operator's. |
| `step` | string | The step that asks, named as in a step event. Empty when about is set. |

### `closed`

A question no longer waits: an answer that carries an id, or any answer to an agent's question, answered it, or the run stopped waiting, as when the run is cancelled or killed. An answer without an id to any other question is followed by none, so a client that sends no id reads the events it always has. A later answer to it gets not waiting.

```json
{
  "event": "closed",
  "id": "q3",
  "reply": "r2"
}
```

| Field | Type | What |
| --- | --- | --- |
| `event` | string | Always closed. |
| `id` | string | The question's id. |
| `reply` | string | The id the answer that answered it carried. Absent when the run stopped waiting for it, or when the answer that closed an agent's question carried none. |

### `operator`

The run's operator did something: it started, replaced one of its sessions, wrote a note on a step or on the run, ended an investigation, ran a script, proposed a fix step, gave up, reflected or failed, or a person ran its fix step, or, once the run ended with turns still queued, it asked whether to finish them and heard the answer. Only a run with an operator sends it, and the run never waits for it. When it failed, its failure question stands and is answered as before. text is at most 300 characters; the whole note is in the run folder's operator/notes.md.

```json
{
  "event": "operator",
  "kind": "investigation",
  "seconds": 41.5,
  "step": "test",
  "text": "The fixture testdata/login.json was never copied to .tmp/.",
  "tokens": {
    "in": 18200,
    "out": 900
  },
  "verdict": "answer"
}
```

| Field | Type | What |
| --- | --- | --- |
| `edited` | boolean | Set on a fix event when a person replaced the proposed command or brief with an answer's text. |
| `event` | string | Always operator. |
| `item` | integer | The for_each item it is about. Absent for any other step. |
| `kind` | string | What the operator did: started, replaced for a session it closed and starts anew, with why in text (its turn count, its context size or an error), note, title for the run's title it set, investigation, script, proposal for a fix step or for an answer to a step agent's question, gave_up, reflect, failed, fix for a fix step a person ran, queued for the question it asks once the run ended with turns queued, with the question in text, or queue_answer for its answer, with text finish or close and who gave it, as finish: a person answered or close: no answer in 30s. |
| `seconds` | number | How long the turn took. Absent for an event that is not a turn's. |
| `step` | string | The step it is about, named as in step events. Absent when it is about the run itself. |
| `text` | string | The note for note, the title for title, why it failed for failed, the question for queued, the answer and who gave it for queue_answer, and a line on what it did for the others, at most 300 characters. Absent when it has none. |
| `tokens` | object | What the operator's turn spent. Absent for an event that is not a turn's. |
| `tokens.context` | integer | The context size of the turn. |
| `tokens.in` | integer | Input tokens of the turn, cached tokens included. |
| `tokens.out` | integer | Output tokens of the turn. |
| `verdict` | string | How an investigation ended: answer when the operator responded with its sections, give_up when it found no answer, stopped when a person stopped it from the web page. |

### `operator_work`

Only a run with an operator: each time one of the operator's running turns or its queue changes. No event carries a turn's lines: they are appended to lines.jsonl in the turn's dir as they come, and a reader follows that file while the turn runs.

```json
{
  "current": {
    "dir": "operator/turns/3",
    "id": "t3",
    "item": 1,
    "kind": "investigation",
    "queued": "2026-11-09T10:00:00Z",
    "started": "2026-11-09T10:00:01Z",
    "step": "test"
  },
  "event": "operator_work",
  "queue": [
    {
      "ask": "Why does the login test need a fixture?",
      "id": "t4",
      "kind": "answer",
      "queued": "2026-11-09T10:03:07Z",
      "reply": "r3"
    }
  ],
  "running": [
    {
      "dir": "operator/turns/3",
      "id": "t3",
      "item": 1,
      "kind": "investigation",
      "queued": "2026-11-09T10:00:00Z",
      "started": "2026-11-09T10:00:01Z",
      "step": "test"
    },
    {
      "dir": "operator/turns/4",
      "id": "t5",
      "kind": "note",
      "queued": "2026-11-09T10:00:00Z",
      "started": "2026-11-09T10:00:01Z",
      "step": "lint",
      "steps": [
        "lint",
        "build"
      ]
    }
  ]
}
```

| Field | Type | What |
| --- | --- | --- |
| `current` | object | The oldest turn of running, for a reader that shows one turn. Absent when the operator takes none. |
| `current.ask` | string | The question a person put to the operator, for an answer. |
| `current.dir` | string | The turn's folder, operator/turns/<n>, relative to the run folder, once it started: lines.jsonl holds its lines as they come, one JSON object of n, kind and text each, a line written again with the same n replacing the one before; transcript.md the whole of each block once it ended; and turn.json what the turn was for and, once it ended, how, with the result it gave, such as the answer. |
| `current.id` | string | The turn's id, t1, t2, ... in the order the operator queued them, unique within the operator's process. An operator reply stops a turn by it. |
| `current.item` | integer | The for_each item the turn is about. Absent for any other step. |
| `current.kind` | string | What the turn is for: note, stuck_check, investigation, proposal for an answer to a step agent's question, answer or reflection. |
| `current.queued` | string | When the turn was queued, RFC 3339. |
| `current.reply` | string | The id of the operator reply that asked for the turn. Absent for a turn the run asked for, or a reply with no id. |
| `current.started` | string | When the turn started, RFC 3339. Absent while it waits for the operator's slot. |
| `current.step` | string | The step the turn is about, named as in step events. Absent when it is about the run. |
| `current.steps` | array | The steps a note turn writes a note on, one each, when it takes several at once; step is then the first of them. Absent for a turn about one step or the run. |
| `event` | string | Always operator_work. |
| `queue` | array | The turns waiting for the operator, oldest first, each with the fields of current but started and dir. Absent when none waits. |
| `running` | array | Every turn the operator takes now, oldest first, each with the fields of current. The operator takes a person's questions, investigations and notes in lanes of their own, so several turns run at once. A turn taken from a queue that waits for the operator's slot is here with no started. Absent when it takes none. |

### `operator_turn`

Only a run with an operator: a turn ended, or a person stopped it while it waited. A run sends one first for each turn its operator folder already holds, so a continued run's history shows. The outcome of an operator reply that asks or has the operator reflect is the operator_turn of the turn it made, whose reply is the reply's id; the answer or the reflection is in the turn's dir, as turn.json's result.

```json
{
  "event": "operator_turn",
  "turn": {
    "ask": "Why does the login test need a fixture?",
    "dir": "operator/turns/4",
    "ended": "2026-11-09T10:03:07Z",
    "id": "t4",
    "kind": "answer",
    "outcome": "done",
    "queued": "2026-11-09T10:00:00Z",
    "reply": "r3",
    "started": "2026-11-09T10:00:01Z"
  }
}
```

| Field | Type | What |
| --- | --- | --- |
| `event` | string | Always operator_turn. |
| `turn` | object | The turn, as operator_work showed it, with how it ended. |
| `turn.ask` | string | The question a person put to the operator, for an answer. |
| `turn.dir` | string | The turn's folder, operator/turns/<n>, relative to the run folder, once it started: lines.jsonl holds its lines as they come, one JSON object of n, kind and text each, a line written again with the same n replacing the one before; transcript.md the whole of each block once it ended; and turn.json what the turn was for and, once it ended, how, with the result it gave, such as the answer. |
| `turn.ended` | string | When the turn ended, RFC 3339. |
| `turn.error` | string | Why the turn failed or ran out. Absent otherwise. |
| `turn.id` | string | The turn's id, t1, t2, ... in the order the operator queued them, unique within the operator's process. An operator reply stops a turn by it. |
| `turn.item` | integer | The for_each item the turn is about. Absent for any other step. |
| `turn.kind` | string | What the turn is for: note, stuck_check, investigation, proposal for an answer to a step agent's question, answer or reflection. |
| `turn.outcome` | string | How the turn ended: done, stopped by a person, cancelled when its caller or run stopped waiting, ran_out of time or tokens, or failed. |
| `turn.queued` | string | When the turn was queued, RFC 3339. |
| `turn.reply` | string | The id of the operator reply that asked for the turn. Absent for a turn the run asked for, or a reply with no id. |
| `turn.started` | string | When the turn started, RFC 3339. Absent while it waits for the operator's slot. |
| `turn.step` | string | The step the turn is about, named as in step events. Absent when it is about the run. |
| `turn.steps` | array | The steps a note turn writes a note on, one each, when it takes several at once; step is then the first of them. Absent for a turn about one step or the run. |
| `turn.verdict` | string | How an investigation ended: answer, give_up, or stopped. Absent for any other turn. |

### `limits`

How many units hold a slot of each limit key, and how many wait for one. At most once every 250 ms, and only when the numbers changed; the last numbers always go out before done.

```json
{
  "event": "limits",
  "limits": {
    "agent.claude-agent-acp": {
      "in_use": 2,
      "max": 2,
      "waiting": 1
    },
    "shell": {
      "in_use": 1
    }
  }
}
```

| Field | Type | What |
| --- | --- | --- |
| `event` | string | Always limits. |
| `limits` | object | One entry per limit key in use or capped. The key is the limit's name, such as shell or agent.claude-agent-acp. |
| `limits.in_use` | integer | How many units hold a slot of the key. |
| `limits.max` | integer | The cap, from the file or --limit. Absent when the key has no cap. |
| `limits.waiting` | integer | How many units wait for a slot. Present only when the key has a cap. |

### `done`

Always the last line of a session, but for a run event that carries a title a person set once the run ended. exit is the run's exit code: 0 passed, 1 a step failed, 2 the invocation or the file was wrong. end says how the run ended, which the exit code alone does not: a run stopped by a signal and a run whose step failed both exit non-zero.

```json
{
  "changes": {
    "added": 1231,
    "files_edited": 17,
    "files_read": 42,
    "removed": 123
  },
  "end": "passed",
  "event": "done",
  "exit": 0,
  "outputs": {
    "artifact": "out/app"
  }
}
```

| Field | Type | What |
| --- | --- | --- |
| `changes` | object | What the whole run's agents changed and read, those of its looprail steps included, as the last step event's run_changes. Absent when they changed and read nothing. |
| `changes.added` | integer | Lines the run's edits added. |
| `changes.files_edited` | integer | Distinct files the run's agents edited. Left out when none. |
| `changes.files_read` | integer | Distinct files the run's agents read. |
| `changes.removed` | integer | Lines the run's edits removed. |
| `end` | string | How the run ended: passed, failed (a person's stop after a failure included), cancelled when a signal or the client stopped it, or interrupted when its server went away. Absent from older producers. |
| `event` | string | Always done. |
| `exit` | integer | The run's exit code. |
| `outputs` | object | The looprail's declared outputs, by name, each with the JSON type its step wrote: the top-level [outputs] entries whose step passed, a failed run's included. An output with no value is absent, and the field is absent when the file declares none or none has a value. A looprail step's run sends none of its own. |

<!-- END generated events -->

## Replies

<!-- BEGIN generated replies -->
| Name | When |
| --- | --- |
| `migrate` | Answers a migrate event: update true updates the files, false cancels the run before any step. |
| `confirm` | Answers a confirm event: start true starts the run with the choices, false cancels it before any step. |
| `inputs` | Answers an inputs event. |
| `continue` | Answers a checkpoint event. |
| `answer` | Answers a question, with action, text or both, or for an agent's question with values and files as well or alone. |
| `control` | Pauses, resumes or kills the run, once it takes controls, as the run event's controls says. |
| `operator` | Puts a person's question to the run's operator, has it reflect on a run that ended, or stops a turn by its id, once the run has an operator, as the run event's operator says. |
| `title` | Sets the run's title a person gives, while the run goes: on one line of at most 80 characters, with control characters dropped and the values of the variables the file's steps take as {{ env.<NAME> }} hidden. The run keeps it in its folder, sends the run event with it, and its operator sets no title while it stands. An empty title clears it, and the operator's last title is the run's again. Anything but a string gets bad input with field title, and one while the run takes none, before its folder is known or once it ended, gets not waiting. |

### `migrate`

Answers a migrate event: update true updates the files, false cancels the run before any step.

```json
{
  "migrate": {
    "update": true
  }
}
```

| Field | Type | What |
| --- | --- | --- |
| `from` | object | Who appended the reply to the run folder's replies.jsonl. The writer of replies.jsonl adds it, a sender never sets it, and the run ignores it. |
| `from.mode` | string | The mode that process runs in, such as web or tui. |
| `from.pid` | integer | The pid of the process that appended the reply. |
| `id` | string | Optional, on any reply: a name the sender gives the reply, such as r1. The run repeats it as reply on the error event the reply causes, and on the outcome that names the reply, so the process that wrote it knows its own. |
| `migrate` | object | The answer. |
| `migrate.update` | boolean | True updates the files, false cancels the run. |

### `confirm`

Answers a confirm event: start true starts the run with the choices, false cancels it before any step. An absent input, limit or model keeps what the confirm event showed.

```json
{
  "confirm": {
    "inputs": {
      "slug": "fix-login"
    },
    "limits": {
      "shell": 4
    },
    "models": {
      "coder": 3
    },
    "start": true
  }
}
```

| Field | Type | What |
| --- | --- | --- |
| `confirm` | object | The choice. |
| `confirm.inputs` | object | Values for the inputs, by name. |
| `confirm.kinds` | object | By kind, the cap across every run of your home. |
| `confirm.limits` | object | By limit key, the cap on this run. |
| `confirm.models` | object | By agent name, the index of the model to pin the run to, or null to use the agent's models in order. |
| `confirm.start` | boolean | True starts the run, false cancels it. |
| `from` | object | Who appended the reply to the run folder's replies.jsonl. The writer of replies.jsonl adds it, a sender never sets it, and the run ignores it. |
| `from.mode` | string | The mode that process runs in, such as web or tui. |
| `from.pid` | integer | The pid of the process that appended the reply. |
| `id` | string | Optional, on any reply: a name the sender gives the reply, such as r1. The run repeats it as reply on the error event the reply causes, and on the outcome that names the reply, so the process that wrote it knows its own. |

### `inputs`

Answers an inputs event. Merged over the inputs the command line gave. Each input still wrong gets a bad input error, and the run waits again. With cancel true it declines the inputs event instead: the run ends before any step, with exit 130, and the values are ignored. A cancel other than true or false gets a bad input error with field cancel.

```json
{
  "inputs": {
    "slug": "fix-login"
  }
}
```

| Field | Type | What |
| --- | --- | --- |
| `cancel` | boolean | True ends the run before any step, instead of giving the inputs. Absent or false gives them. |
| `from` | object | Who appended the reply to the run folder's replies.jsonl. The writer of replies.jsonl adds it, a sender never sets it, and the run ignores it. |
| `from.mode` | string | The mode that process runs in, such as web or tui. |
| `from.pid` | integer | The pid of the process that appended the reply. |
| `id` | string | Optional, on any reply: a name the sender gives the reply, such as r1. The run repeats it as reply on the error event the reply causes, and on the outcome that names the reply, so the process that wrote it knows its own. |
| `inputs` | object | Values for the inputs the inputs event asked for, by name. |

### `continue`

Answers a checkpoint event. Anything other than true or false gets bad input with field continue.

```json
{
  "continue": true
}
```

| Field | Type | What |
| --- | --- | --- |
| `continue` | boolean | True continues from the checkpoint. False starts from the first step. |
| `from` | object | Who appended the reply to the run folder's replies.jsonl. The writer of replies.jsonl adds it, a sender never sets it, and the run ignores it. |
| `from.mode` | string | The mode that process runs in, such as web or tui. |
| `from.pid` | integer | The pid of the process that appended the reply. |
| `id` | string | Optional, on any reply: a name the sender gives the reply, such as r1. The run repeats it as reply on the error event the reply causes, and on the outcome that names the reply, so the process that wrote it knows its own. |

### `answer`

Answers a question, with action, text or both, or for an agent's question with values and files as well or alone. Answer by the question's id: answer is a question id first, and a step name only when no waiting question has that id, so a step named like an id, such as q2, is answered by name only while no question q2 waits. The step name is kept for older producers. For a for_each step, answer each question by its id. An action the question does not offer gets bad input with field action, and the question still waits. An answer with text alone means what it always has: stop stops, and anything else continues past a failure. A question with source agent also takes the action decline, whether its choices list it or not, which leaves the answer to the agent; text alone never stops the run; and an answer that does not fit the question's kind gets bad input with the question's id and the field, such as values, and the question still waits.

```json
{
  "action": "feedback",
  "answer": "q3",
  "text": "The login fixture is in testdata; use it."
}
```

| Field | Type | What |
| --- | --- | --- |
| `action` | string | One of the question's choices. For a failure, retry runs the step again with text as the person's feedback (a step that is not an agent step first has the agent it needs fix it in its live session, when text is set), skip continues past it, stop ends the run, feedback tells the agent's live session text as what a person who reviewed the failure says and runs the gate again, spending a retry, and ask puts text, or why it failed when text is empty, to that session and asks again with its reply, spending none, and fix runs the fix step the operator proposed, as the step fix-<number> of this run only. For a human step it becomes the step's answer output. For an agent's question, decline leaves the answer to the agent. |
| `answer` | string | The question's id, or, for older producers, a step name when no question with that id is waiting. |
| `files` | array of string | The paths of files the answer gives an agent's question. Absent when none. |
| `from` | object | Who appended the reply to the run folder's replies.jsonl. The writer of replies.jsonl adds it, a sender never sets it, and the run ignores it. |
| `from.mode` | string | The mode that process runs in, such as web or tui. |
| `from.pid` | integer | The pid of the process that appended the reply. |
| `id` | string | Optional, on any reply: a name the sender gives the reply, such as r1. The run repeats it as reply on the error event the reply causes, and on the outcome that names the reply, so the process that wrote it knows its own. |
| `text` | string | The answer as text, required when action and values are left out. Alone, it becomes a human step's answer output, and stop ends the run; with action, it is a note beside the choice, with retry the feedback the step runs again with, with feedback what the agent is told, with ask the question the agent answers, and with fix the command or brief that replaces the proposed one, recorded as edited by a person. A failover answer with text alone is refused and asked again, unless the text is stop. For an agent's question it is the answer of a text question, or a note beside values. |
| `values` | any | The answer to an agent's question in its kind's shape: a string for text, a boolean for confirm, an option id for choice, a list of option ids for multi_choice, an object of the schema for form. Any other question refuses it with bad input. |

### `control`

Pauses, resumes or kills the run, once it takes controls, as the run event's controls says. A pause lets the units already running finish and starts no other, and the run event says pausing and then paused; resume lets the run go on; kill ends it at once, and done follows. Any other action gets bad input with field control, a control while the run takes none gets not waiting, and one the run would not do, such as a pause of a paused run, gets refused.

```json
{
  "control": "pause",
  "id": "r2"
}
```

| Field | Type | What |
| --- | --- | --- |
| `control` | string | pause, resume or kill. |
| `from` | object | Who appended the reply to the run folder's replies.jsonl. The writer of replies.jsonl adds it, a sender never sets it, and the run ignores it. |
| `from.mode` | string | The mode that process runs in, such as web or tui. |
| `from.pid` | integer | The pid of the process that appended the reply. |
| `id` | string | Optional, on any reply: a name the sender gives the reply, such as r1. The run repeats it as reply on the error event the reply causes, and on the outcome that names the reply, so the process that wrote it knows its own. |

### `operator`

Puts a person's question to the run's operator, has it reflect on a run that ended, or stops a turn by its id, once the run has an operator, as the run event's operator says. The run never waits for it. The outcome of ask and reflect is the operator_turn event of the turn they made, whose reply is this reply's id; a stop's is the operator_turn of the turn it stopped. Any other action, or an ask with no question or a stop with no turn, gets bad input with field operator; one while the run has no operator gets not waiting; and one the operator would not do, such as a reflect while the run goes or a stop of no turn it runs or queues, gets refused.

```json
{
  "id": "r3",
  "operator": "ask",
  "question": "Why does the login test need a fixture?"
}
```

| Field | Type | What |
| --- | --- | --- |
| `from` | object | Who appended the reply to the run folder's replies.jsonl. The writer of replies.jsonl adds it, a sender never sets it, and the run ignores it. |
| `from.mode` | string | The mode that process runs in, such as web or tui. |
| `from.pid` | integer | The pid of the process that appended the reply. |
| `id` | string | Optional, on any reply: a name the sender gives the reply, such as r1. The run repeats it as reply on the error event the reply causes, and on the outcome that names the reply, so the process that wrote it knows its own. |
| `operator` | string | ask, reflect or stop. |
| `question` | string | For ask, the question. |
| `turn` | string | For stop, the id of the turn, as operator_work or operator_turn showed it. |

### `title`

Sets the run's title a person gives, while the run goes: on one line of at most 80 characters, with control characters dropped and the values of the variables the file's steps take as {{ env.<NAME> }} hidden. The run keeps it in its folder, sends the run event with it, and its operator sets no title while it stands. An empty title clears it, and the operator's last title is the run's again. Anything but a string gets bad input with field title, and one while the run takes none, before its folder is known or once it ended, gets not waiting.

```json
{
  "id": "r4",
  "title": "Fix the login fixture"
}
```

| Field | Type | What |
| --- | --- | --- |
| `from` | object | Who appended the reply to the run folder's replies.jsonl. The writer of replies.jsonl adds it, a sender never sets it, and the run ignores it. |
| `from.mode` | string | The mode that process runs in, such as web or tui. |
| `from.pid` | integer | The pid of the process that appended the reply. |
| `id` | string | Optional, on any reply: a name the sender gives the reply, such as r1. The run repeats it as reply on the error event the reply causes, and on the outcome that names the reply, so the process that wrote it knows its own. |
| `title` | string | The run's title, or empty to clear a person's title and give the title back to the operator. |

<!-- END generated replies -->

`looprail spec` prints the looprail file format. This page is only the line protocol.
