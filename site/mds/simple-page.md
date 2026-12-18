# The Simple page

This page covers the Simple page that `run --web`, `runs status --web` and `runs resume --web` serve beside the [Expert page](glossary.md#expert-page): its header, the Now strip, the cards, the open requests, the operator, the Gen view, the Steps panel, the Run details card and the time line. The Expert page and how to run either are in [In a browser](running.md#in-a-browser), and the routes of their server in [The `--web` server](web-server.md).

## What it is

The Simple page is for a person who wants to know what the run does now and how long it will take. It shares its server with the Expert page: its address and token, `--addr`, `--yes`, the confirmation, the inputs, the offer to update, the replies, the exit codes and the five seconds for open pages at the end.

- The page's address serves the page [`web.first_page`](configuration.md#every-setting) names, the Simple page by default. `<address>simple` and `<address>expert` serve each page whatever the setting. If you ran `--web` before and want the Expert page first, run `looprail config set web.first_page expert`.
- Each page's header has the same selector of the views: Gen, for a run with an [operator](glossary.md#operator) while `features.gen` is on, as [The Gen view](#the-gen-view) says, Simple, Expert, Setup and, for a run that keeps [run state](glossary.md#run-state), State, as [The header, live](looprail-page.md#the-header-live) says. From this page, Expert opens the Expert page's Line, and Setup and State its Setup and State views, in one press. Simple leaves out the step `?node=` opened. Every entry keeps the open header sections, `?open=`.
- The address still picks the page shown, and the browser opens no page from a choice. It does keep the mode last used, Simple or Expert, which only Close Operator reads, as [The operator](#the-operator) describes.
- Both pages share one header, as [The header, live](looprail-page.md#the-header-live) says, and the run's [title](operator.md#the-runs-title) shows in the tab too. Each path chip shows once the run has that path. A change of the header waits while a chip says it copied, and swaps in once the flash ends, so the chip and what a screen reader hears stay.
- The looprail's description under its name keeps to one line. A press opens it in place, whole and wrapped, at a phone's width as at a desktop's, and it scrolls when it is longer than the window holds. It stays open or closed as you left it while the run's changes swap in.
- With Follow live off, the page holds the run's changes until it is on again.
- The server draws the run's progress, so a reload, or a client with no script, gets the header, the cards, the Steps panel, Run details and the time line. Each change comes as the HTML of the parts it changed, which the page swaps in. The first change, which draws each part as the server drew the page, swaps in a part only when it differs.
- What you answer or do is the Expert page's, drawn by the Expert page's own scripts from the run's events in the browser: the requests and their modals, Pause and Stop…, the Outputs modal and the operator's view. So the page needs its script to show a request.
- A step's description, the operator's line and an output that reads as text show as Markdown, with the Expert page's rules except that a relative link shows as its text and a bare `www.` host or mail address links. An error shows as it is, and a line the page cuts or puts in a title is plain text.
- Every value, an input, a state entry or an output, shows as the one [JSON value](looprail-page.md#json-values) component of both pages: its line, or a chip that opens it whole.

## The strip and the cards

- The Now strip, in the header's status bar, says the step the run is at, with the counts that exist, as `item 3 of 6 · eu-west/b`, `round 2` or `sent back once`, and the step's description cut to a line. While one step holds over nine tenths of the run's time, it says `in <step> for <time>` in place of `step n of m`. When no step runs, asks or failed, as between two steps or while a `for_each` list is not known yet, it says `Between steps` and names none.
- With an [operator](glossary.md#operator), its latest [status update](glossary.md#status-update) shows in the operator's control in the title row, as [The operator](#the-operator) says, not in the strip.
- The status bar also holds the run's icon, the estimate with its confidence, and the Expert page's Pause and Stop…, which asks first in its Stop modal, as [Run control](run-control.md) says. Its bar has a segment per step of the run, a cell per item of a `for_each` step whose list is known. A list not known yet is hatched, and says the step that sets it.
- Below, at most three cards: the run's steps, the items of the outermost `for_each` step the run is in, and the steps of the run the focus is in, with the way down to it. The focus is a step that asks you, else a failure that asks, else the step running longest. Every stop and every item is a link that pins it and opens its [Steps panel](#the-steps-panel), and `auto` releases it.
- Red marks only a failure that asks a person. A gate that sends the run back is amber, `sent back n times`, with `(max m)` when the gate's file sets `max_loops`, as the run's design event carries it, whichever command serves the page.
- A [`wait` step](../../docs/LRPS/kinds/wait.md) that waits on its condition is apart from what asks you. The Now strip lists each with what it waits for and its facts, and its Steps panel shows them, with Release… and Fail… for a wait on `until.signal`, as [Signalling a wait step](run-control.md#signalling-a-wait-step) says. The run bar says waiting while only waits are left.
- The page's panel takes the window's width, less a small margin, at a desktop's width as at a phone's. Its prose, as a description or a note, keeps to about 80 characters a line.
- Once the run ended, How it ended sums it up in a few lines. Its outputs are in the Expert page's Outputs modal, which opens by itself when the page saw the run end, and from Outputs (n) at the start of the run bar's end.

## The open requests

Every request is answered as on the Expert page, in the same modals, drawn by the same scripts, as [In a browser](running.md#in-a-browser) says.

- Each open request leaves a "needs you" row above the time line, which opens its modal, and each opens by itself once, in arrival order. The Now strip's `needs you · n` leads to the rows.
- A failure opens the failure modal, with its evidence and the operator's response. A question, the review of a new run, the inputs, a checkpoint, a mismatch, an agent's question, a `human` step's [typed question](glossary.md#typed-question), the operator's queue, a command it asks you to run and the sign-in to the run's [MCP servers](mcp-sign-in.md) or [agent harnesses](harness-sign-in.md) open the request modal. The offer to update older files opens its own dialog, with the diff of each file.
- A request that `runs status --web` shows, answered where the run was started, is read-only: its row shows it, with no button that answers.
- What you typed in an open modal stays as the page swaps in a change, since the modals are in no part of the page.

## The operator

When the run has an operator, the page shows it as one control in the header's title row, its Ask Operator, which shows the Expert page's Ask Operator view in place of the run. [Where each run mode shows it](operator.md#where-each-run-mode-shows-it) says what the view holds, and a run with no operator shows neither. The Expert page shows the same control, which opens its Ask Operator view, as [The header, live](looprail-page.md#the-header-live) says. [Status updates and estimates](operator.md#status-updates-and-estimates) says what an update holds.

- The control holds the operator's mark in a ring, a word, a line, the time left and `n new`. The time left is the latest update's estimate in words, or `unknown` with none or once its latest end passed. Once the run ended, the control shows no time left.
- The word is `Watching`, or `Looking into it` while a turn runs, or `Needs you` while a failure or a command it asks you to run is open. Once the run ended it is `Wrapping up` while the operator still writes its closing note on the run, or runs a turn that waited, and `Done` once none is left. It is `No longer followed` once the page stopped following a run that has no end, and `Operator stopped` once the operator failed.
- The line is the latest update's headline, else the operator's latest note on the run, else `Watching the run`. A failed operator's line says why it failed.
- The ring's solid arc is the run's time so far, on a scale that ends at the latest end the estimate gives. Its lighter end arc spans the earliest end to the latest, so a wide arc is a loose estimate. With no estimate, or one whose latest end passed, the ring is plain.
- `n new` counts the updates since the latest this browser saw in the Ask Operator view, on either page, kept in the browser for each run. The browser knows an update by its place among the run's updates, so two updates that say the same count as two, and the count holds when another page server, as `runs status --web` or a resume starts, follows the same run. A browser that never showed the view counts the updates there when the page loaded as one. Once the update it saw is no longer among the kept ones, the kept updates after it count.
- Ask Operator works the same on both pages. A click, Enter or Space shows the operator's view, on this page in place of the run, and the address takes `#operator`. The "needs you" rows stay above the view.
- While the view shows, the control reads Close Operator, and the selector of the views marks no entry. Close Operator returns to the page the view was opened from, at the view it showed.
- When the page opened at the view, as from a link, Close Operator returns to the page this browser last showed, Simple or Expert, else to the run on this page.
- From the view, the selector's Simple shows the run on this page, and its Expert, Setup and State open the Expert page at those views.

## The Gen view

The Gen view is a preview, off by default, behind the [feature flag](configuration.md#feature-flags) `features.gen`. With it on, a run with an operator has a Gen view, and the selector reads Gen, Simple, Expert on every page. Gen, at `<address>simple?view=gen`, is a quiet page the operator's [report](progress-reports.md#what-a-report-is) composes, in place of the cards and the Steps panel, so a person who has not watched the run reads it in seconds.

It is a view of the Simple page, drawn by its server and updated as it is, so the header, the run's state, the requests and Pause and Stop… are the same. With the flag off, for a run with no operator, and on a page `looprail render` wrote, there is no Gen entry, and the Gen address sends the browser to the Simple page. [Turning it on](progress-reports.md#turning-it-on) says how.

Under the header, top to bottom, and nothing else:

| Part | What it draws |
| ---- | ------------- |
| What asks you | Only when something does: each open request, each live agent step quiet past its `quiet_ok`, and each failed part, whatever the report says. |
| Now | The report's `now`, large, with `because` under it when it fits one line. Before the first report, a sentence by rule from the longest-running live step's name and description. |
| The picture | Only when the report asks for one: one of the [six shapes](progress-reports.md#the-picture), its step's icon, its live state and a link to Simple. |
| The agent card | The live agent step the report names, else the longest running: a full card when nothing else is drawn, else one row. |
| The chip row | Closed: what is one click away, each chip a `<details>` that opens with no script. |

With nothing in What asks you, the view draws at most now, the picture and the agent card, and a run of one short step draws now and one element. Three kinds of text are on the page: the operator's words, from the report; values the page computes, as states, clocks, counts and rounds, which it fills in place of the report's [tokens](progress-reports.md#tokens); and the agent's own words, from its step's log, never rewritten.

## What asks you

| Row | What it draws |
| --- | --- |
| A request | `Needs you`, how long it waited, which step asked, its first sentence, its options and the Answer button. The operator's note puts its `crux` in place of the question, marks the option it leans to and how sure it is, and adds the folds `Why the operator leans that way` and `The full question`. |
| A stall | A live agent step inside one call with no result, or with no record, past its `quiet_ok`: how long, the call and since when, the `quiet_ok` in force, `Open the step in Simple` and `Keep waiting`, which hides it for 5 minutes here. The operator's note adds its words. A new record removes it. |
| A failed part | The part, its state and its last lines; the operator's note adds its `crux`. |

No report can remove a row. A gate that sent the run back and steps queued for a slot are no rows: neither asks a person anything, and a `loop` picture shows a send-back.

## Now, the picture and the agent card

- For 4 minutes after a request is answered, a line under now says `You answered "…" 15 s ago`, with a link to the decision. Once the run ended, now is the last report's when it was posted as the run ended, else `Finished: everything that ran passed` or how the run ended, and the picture is the run's time and how many agent steps ran.
- A `fact`'s number is large and its unit small beside it, with its label under it. A `fact` on the live agent step holds the agent's one row inside it. A `scene` is drawn inside the picture's card, with its lanes, places and pieces, and the agent card as one row under it.
- The full agent card opens with its icon in a ring coloured by state, the operator's name for it, its round, time in step and model, and the pulse. Then come what it is doing in the operator's words, with their age; the parts of its work, when the agent named them; and a quote of its own words, the operator's pin or its newest line. Under them are a heartbeat with a tick for each thought, message and file edit, what comes next, and its tool calls, files edited and notes, with the chips `What it said` and `What it touched`.
- The pulse says `last sign 8 s ago`, with the call it is in once one is open for 15 seconds, and `paused on its question` while it asks. It turns amber, `quiet 2 min 10 s`, when the step is quiet, inside a call with no result or before its first record, past 90 seconds or 8 times its median gap between records, whichever is longer. Nothing else on the page changes for amber.
- The one row draws the icon, the name, `working`, the amber pulse or `stopped, waiting for your answer`, its clock and tool calls, and its newest line with its age.
- A quotable line starts a sentence and is no JSON blob; others are skipped.

## The chip row

| Chip | Holds |
| ---- | ----- |
| `Why this view` | What matters, the picture's shape and why, when it was chosen and that a redraw is held to once per `gen.redraw_every_minutes`, and `because`. |
| `What it said · n` | The agent step's newest thoughts and messages, newest first, each with its age, at most 7 rows, a silence of 90 seconds or more a row of its own. On the full card, it is in the card's facts. |
| `What it touched · n` | The files the step edited, newest first, at most 8. On the full card, it is in the card's facts. |
| `more: …` | A picture of an earlier report the report's `more` names, drawn live. |
| `Earlier · n` | The `now` of the run's last six earlier reports, with their ages. |
| `Decisions · n` | Each answered request: its question's first line, the answer, how long it waited. |

- A chip is drawn only when it holds something. The row also counts the running steps neither the picture nor the agent card draws, and links to Simple.
- Every row, picture, card and panel links to its step's panel on the Simple page, `simple?pin=`, with no script, and the view uses only the page's theme tokens, its 12 icons and its mini shapes.
- At a phone's width the stages stack and the agent's row wraps. Clocks count on in the browser. A change of state reaches the page at once; the agents' lines and counts reach it in batches of `gen.batch_seconds`, 2 seconds by default.
- No text of a report or of an agent's line reaches the page as markup: every value is escaped.

## The Steps panel

Pressing a stop pins it: a step that runs, passed, failed, was skipped or has not started, an item of a `for_each` step, a ghost item whose event has not come, or a looprail step that has not run. The address becomes `?pin=<loop path>`, the step's full loop path with the loop of each looprail step above it, as `code@1[0]/implement@1[0]/tests`, so a reload or a shared link opens the same pin.

- While a stop is pinned, the page no longer follows what runs now. The pressed stop is marked current, and the Now strip names it with how it went: what it does while it runs, else `Passed in 4 min 12 s`, `Failed: <error>`, `Skipped` or `Not started`. A pinned item of a looprail step says `Nothing runs in this item now` while nothing does.
- The panel's Close and the card's `auto` unpin it, close the panel, and the page follows the run again. An open request still shows its row, with the count in the header, while a stop is pinned. A pin that names no stop shows the page unpinned.
- A step that has not started shows only what its looprail file says: its kind, description, `needs`, `takes`, `for_each`, `on_fail` and, on a script step, its `runtime`.
- A step that ran also shows In this run: its state, when it started and finished, how long it took or, while it runs, how long it has run, its loops and attempts, its error, its outcome, its output cut and its outputs. Each output, an output that is a JSON object or list, and the value an item ran with show as a [JSON value](looprail-page.md#json-values). A running step adds the last lines it wrote.
- A step with an open request shows a row that says what it asks, or that it failed, with a button that opens its modal: the failure modal for a failure, the request modal for the rest.
- A shell, shell-gate or script step, the only kinds that write an `output.log`, has Show log, which reads the whole of it; one whose run names none, as one of a session before a resume, says `no log for this step`, and an empty one says it is empty.
- A looprail step shows its steps as a rail, each with how it went, or what it does and what it needs when it has not started. Pressing one moves the pin to it. A looprail step that has not run shows its steps as its file has them, not pressable yet.
- A `for_each` step lists its items, each pressable, with the first 100 shown and Show more for the rest. A list not known yet says the step that sets it.
- An item is named `item N of M` and its short label, as `item 3 of 6 · eu-west/b`, in the panel's title, its rows, the Now strip, the tooltips, the names a screen reader reads and the way down to it. The value an item ran with shows whole as a JSON value; when the page has only the value cut short, as an event holds it, it says `value cut`.
- The label is the title of the item's run, once the operator or a person gave it one, as [Titles of item runs](item-run-titles.md) says. Until then it is a string item itself, else the short id or title of its value, else its short words, cut to 24 characters, as the Expert page names it. An item with none is named `item N of M` alone, and `item N` while its list is not known.
- The panel reads as the step's details on the Expert page, with the same sections and labels. Its errors, and an output that holds no JSON object or list, are plain text.
- With the page's script, a press pins the stop with no reload, the focus goes to the panel's heading, and Close gives it back to the stop. As a live change draws the panel again, the focus and the scroll inside it stay where they were; the panel of another stop opens at its top. A press that draws no panel moves the focus nowhere.
- The panel's times are in the browser's own time zone, as on the Expert page. Without the page's script they are in UTC, and say so.
- Each stop, tile and cell is named to a screen reader as `<name>, <state>: pin and open its steps`. While a stop is pinned, the tab's icon is the run's: it shows the run waiting when it needs you and no step runs.

## Run details

Under the cards, a Run details card, closed until you open it, shows the run's inputs and its [state](../../docs/LRPS/state.md). A run with neither shows no card and no chips.

- Each input shows its name and its value. When the confirmation or the inputs form asked for it, a value left at its default is marked `default` after it, and a value given in place of a default says its default under it. A page opened once they were answered, as `runs status --web` of a run that already started, marks them the same. A secret's default never shows. An input nothing asked for, as in a run whose confirmation or inputs form never asked, says nothing of where its value came from.
- Each state entry shows its value, and under it how often it changed, with the step that changed it last, or `never changed` for an entry no step has written yet, or `at start` before the run's first state event.
- A pinned item's run shows its own inputs and state there too.
- The header's Inputs show them as `name=value` chips, and `+n` for the rest. On either page, `+n` opens every input of the run in a modal of its own, each by its name with its value, a secret's masked, with no move of the page. The row of inputs stays pressable while a request or another modal is open, so `+n` opens the inputs above it.
- Each value is a [JSON value](looprail-page.md#json-values): its line, a list as its count and its first items, or a chip that opens it whole in the [value viewer](glossary.md#value-viewer). A live change leaves the viewer open and as it was.
- The value of an input or entry whose name holds `token`, `secret`, `password` or `key`, in any case, shows as `••••`, in the card, in the header and in the viewer until you reveal it there. So does the value under such a key, at any depth.
- The card stays open or closed as the page swaps in each change.

## The time line

- The time card shows the estimate, its kind and confidence, and the Run time row, with the queue and `Nothing runs now` when they apply. What the estimate is drawn from and what it leaves out, one short sentence each, show only in its tip. The tip shows while the pointer is on the estimate, while it has the keyboard's focus, or once a click or a tap opens it, until Escape, a click outside or another tap closes it. The status bar shows the estimate alone.
- When the operator's latest [status update](glossary.md#status-update) gives its own estimate, the time line shows that, marked `Operator`, with its confidence. Its tip gives, one short sentence each, the operator's basis, how looprail's own range stands beside it, and what it leaves out. Beside the range goes a word when the update's check found the two over 3 times apart, else the check itself. What it leaves out is time waiting on you, and extra rounds unless the operator allowed for them. The basis and the check are clipped to 90 characters.
- Once the latest end of the operator's estimate passed, the time line shows the page's own again, until a newer update gives a new estimate, and the operator's control and view say `unknown`, as every front does. Once the run ended, its view says `finished` and shows no estimate, whatever end the update gave: see [Status updates and estimates](operator.md#status-updates-and-estimates). A status turn that runs out of its cap, or fails, posts none.
- Otherwise the time line never gives one number. It says `Can't tell yet` with what it knows, until the run did 5 minutes of work and a step ran twice or two items finished. Then it gives a range, from the fastest to the slowest of them, with where it comes from and what it leaves out.
- The time the run waits for you is taken out of every estimate, and shows apart, as looprail measured it while it followed the run, since no event carries the time of a question. Every page of the run shows the same time, however long it has been open: the note beside it says `measured since the run started`, or `measured only since looprail began following the run` when looprail began following it after it started.
- A page that began following the run after it started, as `runs status --web` does, says in the tip that the earlier history may be incomplete. It knows the earlier passes and send-backs only as far as the run's record keeps them, and none of the time the run waited for you before then. An estimate drawn from passes or items that ran before then says they may hold such time.
