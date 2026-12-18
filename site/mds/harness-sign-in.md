# Signing in to agent harnesses

An agent step runs on a [harness](glossary.md#harness), such as `claude-agent-acp` or `codex-acp`, with your own login to it. This page says when a run asks you to sign a harness in, how to answer the form, what each harness's sign-in looks like, and what looprail keeps of it.

looprail is not the OAuth client of any harness. Each harness keeps its own tokens where it always does, and looprail never reads, copies or writes them. It drives the sign-in the harness itself offers over [ACP](glossary.md#acp): the methods `initialize` advertises, then `authenticate`, or the harness's own login command. Any `provider`, `[harnesses.<name>]` or `command` row that advertises a method works the same way.

## When a run asks

- Once a file's inputs are known, and before its first step, looprail checks each distinct harness that its agent steps, overrides and [operator](operator.md) run on, all at once. It starts each one and asks for a session, as a step would, but sends no prompt.
- A harness that refuses the session for want of a sign-in shows in the `authorize` form, the same form as the [sign-in to MCP servers](mcp-sign-in.md). A looprail that a looprail step runs asks before its own first step, under that step's name.
- A harness checked signed in during the last 12 hours is not started again. One that advertises no way to sign in is left to its step.
- Some harnesses only refuse at the prompt: Claude's adapter takes a session with no login. A session such a harness takes proves no sign-in, so the check calls it unconfirmed and lets its step go on. It counts as signed in only once looprail signed it in, or once it refused a session before, as codex does when it is not signed in.
- A step whose harness refuses its start or its prompt for want of a sign-in shows the form too, under that step, then starts that llm row once more.
- With `--unattended` or `--detach` nobody is asked. The run fails before any step, exit 2, only when a named agent has no row on a harness that may run. Otherwise a refused row moves the agent to its next row, as a usage limit does. Sign in with [`looprail login`](#looprail-login) first.

## Answering the form

The form lists each harness with the agents that run on it. For the harness being signed in to, it shows how it signs in, and what to do next.

- **Several methods.** When the harness offers more than one way to sign in, the form lists them, and you pick one.
- **A link.** A harness that signs in by itself opens a browser. looprail stands in for the browser and shows the link instead. Open it, on this machine or another one, and sign in.
- **Coming back.** When the link's browser must come back to an address on this machine, as with codex, and your browser is elsewhere, its last page fails to load. Copy the address it ended on, and paste it into the form. A device code, as with grok, needs nothing pasted.
- **A terminal.** A harness whose sign-in is a command, as Claude's is, runs it in a terminal of looprail's own. The form shows its last lines, and any link in them. Type what it asks for, such as the code a page gives you, into the form's field, and it is typed into that terminal.
- **Full screen.** A sign-in that draws a whole screen is easier in your own terminal. The terminal UI has a key on a terminal method that hands the whole terminal to it, then comes back to the form.
- **Checked.** Once the sign-in ends, looprail asks the harness for a session again. A harness that still refuses fails its entry, with what its method said it does and the harness's own login command. goose's method, for one, returns at once and signs nothing in: run `goose configure`.
- **Skip.** When each agent of the harness has another llm row, on another harness, the form offers skip. Its agents run on their other rows for the rest of the run.
- **Try again** starts the sign-in anew. It first asks the harness for a session, so a sign-in you finished another way, as in a terminal of your own, counts. **Cancel** ends the run before any step, or fails the step that asked.

A pasted address and what you type go straight to the sign-in, through an address on this machine the form names. They never reach the run folder, its replies or its logs, and the terminal's lines show what you typed as `***`, from the line you typed it on. An answer shorter than four characters, such as the `1` of a menu, shows as `***` only where it stands as a word of its own.

- Over `--std` the form is the `authorize` event, with `harnesses` in place of `servers`. It is answered by the `authorize` reply, with the actions `method`, `input` and `skip` besides `paste`, `retry` and `cancel`.
- Over MCP it is the pending request `authorize`, answered by `provide_looprail_input` with `authorize`. The [protocol](https://looprails.skyg.ca/guide/#stdio) and the [MCP tools](https://looprails.skyg.ca/guide/#mcp) say more.
- On the page, the field for what you type hides it, and empties once it is sent.

## What each harness does

What each built-in harness advertised to `TestACPContractAuth` with an empty home, which [Repository checks](../../docs/contributing/checks.md#harness-contract-tests) keeps current:

| Harness | Methods | Its sign-in in the form | Outside looprail |
| ------- | ------- | ----------------------- | ---------------- |
| `claude-agent-acp` 0.112.0 | Two terminal methods: claude.ai and the Console | Its login command, in the terminal: follow the link, then type the code | `claude auth login` |
| `codex-acp` 2.9.0 | `chat-gpt`, and `api-key`, which reads the key from codex's own environment | A link that comes back to `127.0.0.1:1455`: paste the address from elsewhere | `codex login` |
| `grok` | `grok.com` | A device-code link: approve it, and nothing is pasted | `grok login` |
| `goose` 1.60.2 | `goose-provider` | Signs nothing in, so its entry fails | `goose configure` |

A method that would have looprail hold a key, of ACP's `env_var` type, is never offered. Set such a key in the harness's own environment.

## From looprail list

[`looprail list`](list.md) marks a looprail `needs login` when the last check of one of its harnesses found it refused, as `looprail doctor`, a run or `looprail login` left it. The list starts no harness itself.

- Space opens the row, which lists each harness with where it stands.
- `l` on the row signs in to its harnesses, as to its MCP servers, and runs no step. The mark goes once each is signed in.
- `--json` gives each looprail its `harnesses`, each with its `login`: `needed`, `signed-in` or `unknown`, when no check has said or the harness was unconfirmed.

## looprail login

`looprail login` signs in to harnesses with no step run. It checks each one first, signs in to each that refuses a session or is unconfirmed, as Claude's adapter is until looprail signs it in, and says where each stands at the end.

| Run | Signs in to |
| --- | ----------- |
| `looprail login <looprail>` | The harnesses of its agents, its operator's and those of the looprails it runs |
| `looprail login <provider>` | The built-in harness of a provider, such as `claude` or `codex` |
| `looprail login -- <command>...` | The harness that command starts |
| `looprail login` | Each built-in harness on your PATH |

- `--status` checks and prints where each stands, and signs in to nothing. `unconfirmed` is a harness that took a session it would take with no login too.
- `--logout` signs each one out through ACP's `logout`, where the harness offers it, and forgets looprail's record. Where it does not, it prints the harness's own login command, to sign out with.
- A provider's name wins over a looprail of the same name: give such a looprail by its path.
- On a terminal the form takes the whole screen. Off one, it prints each change of the form as lines, and reads one answer a line. While the form offers a choice, a number picks a method. `skip`, `retry` or `cancel` act, an address starting with `http://` or `https://` is pasted, and any other line, a number too, is typed into the terminal sign-in.
- It exits 0 when each harness ends signed in or skipped, or signed out with `--logout`, 1 otherwise, and 2 for a wrong argument or a looprail that does not load. The [command line](https://looprails.skyg.ca/guide/#cli) has its flags.

## What looprail keeps

- One [harness record](glossary.md#harness-record) per harness command, in `auth/harnesses/` beside the [grants](mcp-sign-in.md#where-grants-are-kept), so it follows `LOOPRAIL_RUN_DIR` and `run.dir`. Each is readable by you only.
- A record holds the command, the name and version the harness gave, the method it last signed in with, whether it was signed in, needed a login or was unconfirmed, whether it ever refused a session, and when it was signed in and last checked. It holds no token, code or key.
- `looprail doctor` writes one for each harness it checks, and its fix for a harness that is not signed in is `looprail login`.
- Two looprail processes never sign in to one harness at once: the second waits, then checks what the first left.
