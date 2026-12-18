# The `--web` server

This page covers the routes the server of `run --web` and `runs status --web` answers, which serves the [Simple page](glossary.md#simple-page) and the [Expert page](glossary.md#expert-page), the replies and content its pages send and read, and the page a run shows before its file loads. What the pages show, and how to run them, is in [In a browser](running.md#in-a-browser).

## Routes

The server answers these routes under the address, and any other is status 404:

| Route | What it is |
| --- | --- |
| `GET <address>` | The page [`web.first_page`](configuration.md#every-setting) names, the Simple page by default, and the address the browser opens. |
| `GET <address>simple` | The Simple page, whatever the setting, drawn on the server with the Expert page's scripts that draw its requests and modals from `events`. `?pin=<loop path>` pins a step or an item and opens its Steps panel. |
| `GET <address>simple?view=gen` | The [Gen view](simple-page.md#the-gen-view), for a run with an operator while the server's `features.gen` is on: the Simple page with the operator's progress report in place of the stack and the Steps panel. With the flag off, or for a run with no operator, it is a 302 to `simple`, keeping `?open=`. |
| `GET <address>expert` | The Expert page, whatever the setting. `?node=<loop path>` opens that step. |
| `GET <address>view` | Each change of the Simple page, as server-sent events: the HTML of each part it changed, the first with every part, and the tab's title and icon. It takes the page's `pin` and `view` (`gen`), and `parts=a,b` sends only those parts. |
| `GET <address>events` | The run's state, then each change, as server-sent events, which both pages follow. |
| `POST <address>reply` | Every answer, input, continue, control and question to the operator, as a JSON object whose `reply` names it: `answer`, `control`, `migrate`, `operator`, `signal`, `title` or `theme`. The question list covers the Theme dialog. |
| `POST <address>upload?id=<question>&name=<file name>` | A file a person sends with their answer to the open agent's question `<question>`, posted as `application/octet-stream`. |
| `GET <address>content?of=<what>` | What the events point to, named by `of`: `search`, a page of the log records; `output`, `brief`, `state` and `attachment`, below; and the operator's `note`, `transcript` and `lines`. |

- The parts of `view` are `head`, `ident`, `state`, `slots`, `runclock`, `inputs`, `now`, `op`, `views`, `time`, `gen`, `stack`, `detail`, `details` and `end`. `views` is the selector of the views, Gen (for a run with an operator while `features.gen` is on), Simple, Expert, Setup and State. The Expert page follows `view?parts=op,views,inputs,now`, so the server draws its Ask Operator control, its selector, its inputs and its status bar as the Simple page's.
- Both pages are served with the saved look on `<html>` (`data-theme-store="config"`, `data-theme`, `data-palette` and `data-vision`), read from the config file on each load.
- Both pages take `?open=`, the header's open sections, as [The header, live](looprail-page.md#the-header-live) says. Both post to `reply` and read `content` alike.
- A reply's `values` names the inputs request's texts or, for a [typed question](glossary.md#typed-question), its answer in the question kind's shape. The server checks it first: one that does not fit is status 422 with `errors` per field, and never reaches the run. `{"action": "decline"}` leaves an agent's question to the agent.
- A `human` step's typed question takes its `values` alone: `decline`, or `text` beside the values, is status 400 and never reaches the run.
- `{"reply": "answer", "id": "inputs", "cancel": true}`, `inputs` being the request's id, declines the inputs request instead. The run ends before any step with exit 130, any `values` are ignored, and the post is answered with status 200 once the run has taken it.
- `cancel` on a request of any other kind is status 400, with the error `only the inputs form takes cancel: …` followed by what that request takes.
- An upload is stored under the run folder's `questions/<question>/`, its name made safe, and numbered when taken. A file over 20 MiB is refused. A question takes at most 10 files, 100 MiB in all, uploads still being sent among them, and an upload past either is status 413, with an error that names the limit.
- An upload is answered with `{"ok": true, "files": [...]}`, the names of every file uploaded for the question so far. The question's answer then carries the stored paths in `files`.
- An upload is refused from another site as a reply is. Any other content type is status 403, a question that is not an open typed question is 409, a `human` step's is 400, and a file the store refuses is 422.
- Once an answer to a question is sent, an upload to it is status 409, `the answer is already being sent`, so no file misses that answer. The question takes uploads again only when the run refuses the answer, even if the page that sent it left first. A refused upload leaves no file in the run folder.
- A reloaded page gets the whole state, then live changes. That holds the run's design, its last 10 log records, and each new one comes as a `record` event. The page follows a search by the records it hears.
- Every record the server sends, in the state, a `record` event or a search page, is the log record's keys plus `id`, a string. One record has the same `id` on every route, and no two records of a run share one, those of nested run folders included. The log files hold no `id`.
- A record of a looprail step's run also has `loop_path`, its step with the loop of each looprail step above it, as the [step event](../../docs/reference/protocol/events/step.md)'s `loop_path`. A record of a loop before the latest one has that loop path as its `step`, which names the step of that loop on the page.
- For a looprail that declares [run state](glossary.md#run-state), or runs one that does, the page also gets `states`. That is the state of each run that has one: the run's own, and that of each run of a looprail step and of its items. Every other run sends none.
- Each state starts or changes as a `state` event, and holds:

| Field | Holds |
| --- | --- |
| `key` | The run's key. A looprail step that runs again starts a new run, with a new key, from the defaults. |
| `loop_path` | The `loop_path` of the run's [`state` events](../../docs/reference/protocol/events/state.md). |
| `prefix` | The prefix the run's steps show under. |
| `values` | The whole state now. |
| `changes` | How many changes it had since the run started. |
| `entries` | Each entry a step changed, with its count of changes, the steps seen writing it and its last change. |
| `units` | Each run of a step or an item that changed it, with its changes by entry. |

- `GET <address>content?of=search` gives a page of the run's log records, read from the run folder's `logs/`. It takes:

| Parameter | Meaning |
| --- | --- |
| `q` | Text found in the record's `text`, whatever its case. |
| `step` | The step, or anything inside it. A step with its loops, as `w@2[0]/probe`, picks that loop's records only, and a step of a looprail step's latest loop picks that loop's. |
| `item`, `loop` | A number: the records whose `item` or `loop` is it. |
| `source`, `kind` | One value or several split by commas. A leading `!` makes it every record but these, as `kind=!step,stderr`. |
| `limit` | 1 to 1000, 100 by default. |
| `before`, `after`, `around` | At most one, a record `id`: the matches older than it, the `limit` matches just newer than it, or the matches around it, about half each side, the record among them when it matches. |
| `count` | `1` asks for the count of matches. |

- The answer is `{"records": [...], "before": "...", "after": "..."}`, with `"count"` and `"capped"` when asked. The records are newest first.
- `before` is the `id` of the page's oldest record and `after` that of its newest, each `""` when no match lies beyond. Passing them back walks the matches both ways with no gap and no repeat.
- `count` is how many records match in the whole run, whatever the page. The server stops counting at 10000 and then says `capped: true`.
- Two of `before`, `after` and `around`, a value that is no record `id`, or an `item`, `loop` or `count` that is not a number is status 400 with `{"error": "..."}`.
- The confirmation of a new run is answered as `{"reply": "answer", "id": "confirm", "confirm": {"start": true, "inputs": {"name": "text"}, "models": {"agent": 1}, "limits": {"key": "4"}, "kinds": {"agent": "10"}}}`, a model its index or `null` for Failover, and `"start": false` cancels the run. A field it leaves out keeps what the confirmation showed. A wrong value is status 422 with `{"errors": [{"field": "...", "msg": "..."}]}`, the field an input's name, `models.<agent>`, `limits.<key>` or `kinds.<kind>`.
- The offer to update a looprail of an older spec major is answered as `{"id": "migrate", "migrate": {"update": true}}`, and `"update": false` cancels the run before any step. A post without `migrate` is status 400 naming the shape to post, and a refused update or no open offer is status 409.
- The [sign-in form](mcp-sign-in.md#answering-the-form) is answered as `{"id": "<form>", "authorize": {"action": "paste", "url": "<the address the browser ended on>"}}`, or the action `retry` or `cancel`. A post with no `authorize` or an unknown action is status 400 naming the shape to post, and a `paste` with no address is status 400 too. A refused answer is status 409.
- A form of [harnesses](harness-sign-in.md#answering-the-form) also takes the actions `method`, with `"method": "<id>"`, `input`, with `"text": "<a line>"`, and `skip`. A paste or an input goes to the sign-in, never into the run folder, and one with no `method` or `text` is status 400.
- The answer is taken once the form changes, so a paste goes on to the token exchange. The pasted address is handed to the run's redirect address and never kept in the run folder.
- A control is `{"reply": "control", "action": "pause"}`, `"resume"` or `"kill"`, refused from elsewhere as an answer is. It is status 400 for another action, and 409 once the run is over, while the page offers no control, or when the action does not apply, as a resume of a run that goes.
- A signal to a [`wait` step](run-control.md#signalling-a-wait-step) is `{"reply": "signal", "signal": "<step>", "fail": true, "message": "..."}`, with `fail` false for a release. It answers `{"outcome": "taken", "said": "..."}`, `said` as `runs signal` words it. A signal the run refused is status 409, with `outcome` `refused` and the reason as `error`, and one that names no step is status 400.
- `GET <address>content?of=output&step=<name>` answers a shell or script step's whole `output.log` as `{"output": "..."}`, and with `&item=<n>` an item's.
- `content?of=brief&path=<path>` answers a brief the design names as `{"brief": "..."}`.
- `content?of=state&path=<start_state>` answers the `start-state.json` a step event named in `start_state` as `{"state": {...}}`. That is what that run of the step, or of an item, saw of the run state at its start.
- `output`, `brief` and `state` are status 404 for a file the run does not name.
- `GET <address>content?of=attachment&id=<question>&index=<n>` answers the file the open typed question, an agent's or a `human` step's, shows at index `n`, read from the path the question holds, so a `path` the page sends is never read. An image goes out in place with its media type, any other file as `application/octet-stream` with a download disposition. It is status 404 once the question closed, for an index out of range, and for a question that is not typed.

## Before the file loads

A `run --web` on a looprail of an older spec major, or one that runs such a looprail, opens the page before the file loads, so it can show the offer to [update the files](running.md#updating-an-older-file). With `--migrate` it opens before the file loads only when the update starts the run: a step left by hand keeps the page closed, nothing is written, and the command ends exit 2, naming each place, as `run --migrate` does. A file that is wrong in any other way fails as before, with no page.

- The run has no design yet, so the page shows no Line, only the offer, as a modal over the run page. It names the version the files go to, and lists each file with its counts and the step that runs it. A file shows a note when git tracks it with changes not committed, when it gets a copy first, or when it cannot be written. Each file also lists every place left by hand, with its guide's step, and its diff, which opens and closes. Below the files, the offer names each file that will still not load once updated, and why.
- Its buttons are those of the terminal UI, in its words: the update, then Cancel, which ends the run with nothing written. U, D and C press the update, open or close every diff and Cancel when no text box has focus. Esc or Answer later closes the modal and leaves a card in the panel of questions that opens it again.
- The page posts the answer as [Routes](#routes) says. After an update the run refuses, such as a file that cannot be written, the offer waits again.
- Once the files are updated the run loads them, and the page draws the Line and shows the confirmation. A run that ends at the offer leaves a note in the panel that says why, and a page opened after the run ended, as a reload or `runs status --web` on the run, shows the same note.

## The operator's replies and content

Each reply is refused from elsewhere as an answer is.

- `{"reply": "operator", "operator": "ask", "question": "..."}` puts the question to the operator through the run's replies, and answers `{"answer": "...", "path": "..."}`, `path` the `operator/answers/<n>.md` it was written to. It is status 400 with no question, and 409 when the page offers no ask.
- `{"reply": "operator", "operator": "reflect"}` answers `{"reflection": "...", "path": "..."}`. It is status 409 while the run goes, while a reflection runs, and with no operator.
- Both also answer with `turn`, the record of the turn that answered, as `operator/turns/<n>/turn.json` holds it, also when they fail. Once the run ended no event names the operator's turns, so the page shows a question or reflection asked after the end from the reply.
- `GET <address>content?of=note&step=<name>` answers the operator's latest note on the step, the run's with no step, as `{"note": "...", "issues": [...]}`, read from `operator/notes.md`. It is status 404 when there is none.
- `{"reply": "operator", "operator": "stop", "id": "..."}`, the id the page has for a turn running or queued, stops it. It is status 400 with no id, and 409 for a turn that neither runs nor waits, or when no runner runs the run.
- `{"reply": "title", "title": "..."}` sets the run's [title](operator.md#the-runs-title), or clears a person's with an empty title, and answers `{"ok": true}`. It goes through the runner while the run goes. Once the run ended, `runs status --web` writes it to the run folder itself. It is status 400 with no `title` field, and 409 when it is refused or when no runner runs the run and the page cannot write the folder (503 when the request is cancelled).
- `{"reply": "theme", "set": {"mode": "dark", "style": "moss", "vision": "none"}}` saves the run pages' look to `~/.looprail/config.toml` as `web.theme_mode`, `web.theme_style` and `web.color_vision` (a value at its default is unset) and answers `{"ok": true}`. It is status 400 for a value its key does not take or a post with no `set`, and 409 when the config file refuses the save (for example a file others can read or a managed one), with the reason as `error`. Like other replies, it is refused from another site with status 403.
- `GET <address>content?of=transcript&n=<n>` answers the transcript of the operator's turn `n` as `{"transcript": "..."}`, read from `operator/turns/<n>/transcript.md`, and `content?of=lines&n=<n>` its lines as `{"lines": [...]}`. Each is status 404 when there is none.
