# Signing in to MCP servers

A looprail that names an MCP server with `auth` in its [`[mcp-servers]`](../../docs/LRPS/mcp-servers.md) has a person sign in to it with OAuth before any step of the file starts. This page says where that form shows, how to answer it, and where the [grant](glossary.md#grant) is kept. The same form signs in to the [agent harnesses](harness-sign-in.md) a file's agents run on.

## When a run asks

- Once a file's inputs are known, and before its first step, looprail looks for a kept grant for each server with `auth` that a step names. Servers with the same `url` and client count once.
- A grant that covers the server's scopes is used, and one that expired is renewed with no question. Any server left needs a sign-in, and the run shows the `authorize` form.
- A looprail that a looprail step runs asks before its own first step, with that run's inputs, under the looprail step's name. A grant the server stops taking mid-run, or that expired and cannot be renewed, asks again, under the mcp step.
- An `env` variable a server needs that is not set fails the run before any step, naming it.
- With `--unattended` or `--detach` nobody is asked, and no server is asked anything either. The run fails before any step, exit 2, naming each server; a looprail a looprail step runs fails that step. Sign in from [`looprail list`](#from-looprail-list), then run it again.

## Answering the form

The form lists each server with its address, its authorization server and its scopes. For the server being signed in to, it gives a link.

1. **Open the link in a browser and sign in.** The terminal UI opens it in this machine's browser, or copies it. The page opens it in a new tab.
2. **Come back.** When the browser is on this machine, looprail takes the sign-in at its redirect address, `http://127.0.0.1:33418/callback`, by itself. Elsewhere, the browser fails to load that address: copy the address it ended on, and paste it into the form.

- Whichever comes first ends that server's sign-in. A pasted address goes straight to the redirect address and is never kept in the run folder.
- A failed sign-in says why in the server's place: what an authorization server answered shows as its status and error code only, and secrets and the values of `env` variables are hidden. Try again makes a new link.
- Cancel ends the run before any step, or fails the step that asked.
- The terminal UI shows the form on the whole screen, its title saying how many servers are done: the servers on the left, and on the right the two numbered steps over the numbered choices. Its paste field says what the address starts with. The page shows one server at a time, in three steps, under `Server 1 of 2`.
- Over `--std` the form is the `authorize` event, answered by the `authorize` reply. A paste with no address is refused there, on the page and over MCP, and one that reaches the sign-in needs no other answer. Over MCP it is the pending request `authorize`, answered by `provide_looprail_input` with `authorize`. The [protocol](https://looprails.skyg.ca/guide/#stdio) and the [MCP tools](https://looprails.skyg.ca/guide/#mcp) say more.

## From looprail list

[`looprail list`](list.md) marks a looprail whose servers have no grant. Its STATUS says `needs login`, or `may need login` when a server's address comes from its inputs, and its name carries `◆` or `◇`. The title counts them, behind the same marks.

- Space opens the row, which leads with a `! login` line naming each server and where it stands.
- `l` on the row signs in, asking first for only the inputs a server's address needs, and runs no step. The mark goes once the grants are there, but for a server whose address comes from the inputs.
- Esc, `q` or ctrl+c leaves the sign-in screen at once, even while a server does not answer, and cancels the sign-in.
- A server whose address comes from the inputs always may need a login: each address gets a grant of its own, and `l` always offers the sign-in. A looprail that a looprail step runs gets the inputs of the same names. One run once per `for_each` item takes its inputs from the run, so the run signs in to its servers.
- `--json` gives such a looprail its `login`, `needed`, `may-need` or `signed-in`, and its `servers`, each with its own.

## Where grants are kept

- In the `auth` folder beside the [runs folder](run-folder.md#the-runs-folder), so it follows `LOOPRAIL_RUN_DIR` and `run.dir`. Clearing the runs leaves it.
- One file per grant, keyed by the server's address and the client, readable by you only. It holds the tokens, when they expire, the scopes granted, the authorization server and, for a client looprail registered itself, that registration.
- A server with no `client` gets one registration, with the redirect address above. A client registered ahead of time must allow that address.
- When the authorization server refuses that registration, at its token endpoint or in its answer to the browser, the sign-in registers once again and shows a new link. When the browser shows the authorization server's error page instead, ask for a new link: that registers again too.
- Two runs never sign in to, or renew, one grant at once: the second waits, then uses what the first kept.
- A grant is sent only to its server, and no redirect is followed. Tokens and `client.secret` appear in no log, event, output or `state.json`.
