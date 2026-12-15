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
- A failure opens the failure modal, with its evidence and the operator's response. A question, the review of a new run, the inputs, a checkpoint, a mismatch, an agent's question, a `human` step's [typed question](glossary.md#typed-question), the operator's queue and a command it asks you to run open the request modal. The offer to update older files opens its own dialog, with the diff of each file.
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

The Gen view is a preview, off by default, behind the [feature flag](configuration.md#feature-flags) `features.gen`. With it on, a run with an operator has a Gen view, and the selector reads Gen, Simple, Expert on every page. Gen, at `<address>simple?view=gen`, draws the run as live pictures in place of the cards and the Steps panel, so a person who has not watched the run reads it in seconds.

It is a view of the Simple page, drawn by its server and updated as it is, so the header, the run's state, the requests and Pause and Stop… are the same. With the flag off, for a run with no operator, and on a page `looprail render` wrote, there is no Gen entry, and the Gen address sends the browser to the Simple page. [Turning it on](progress-reports.md#turning-it-on) says how.

The page draws every visual by rule, live, with or without a report. The operator's [report](progress-reports.md) is a caption on them: a headline, one sentence of why, the lens and focus to open on, labels for steps and a few stickers. With no report, only the operator's words are absent. Top to bottom:

| Part | What it draws |
| ---- | ------------- |
| What asks you | Only while the run goes and one of these is there: each open request with its Answer button, each gate that sent the run back while its loop is live, round n of at most max, and the steps queued for a slot. A `do` sticker on a request or its step is that row's note. At most 5 rows, then a count. |
| The hero | A ring of the run's steps done, the headline, the operator's sentence with "operator · n min ago", chips (running, asks you, on round n, failed, next step), the one estimate with the run's clock, the progress bar, and the lens tabs. |
| The lens | Flow, Items, Time or Attention, below. |
| What runs now | A card per live step: its icon, name and way down, a clock, its last line and how long ago, context tokens, tool calls, round, and a sticker as its note. Over 6, asking and failed first, then the longest running, then `+n more running`. A `for_each` step with over 6 live items is one card of cells. |
| Totals | Lines changed, files edited, tokens and send-backs, each only when not zero; the report's facts shown as tiles; and what changed since the report as chips, as `1 passed · 1 sent back`. |
| All steps | Folded: every step of the run as rows, by rule, then the body of a report written in the older format. |

A lens is a link, `simple?view=gen&lens=<name>`, so switching needs no script, and a lens a person picked stays when a new report picks another; the operator's pick is tagged. With no `lens` in the address the report's lens leads, and with none the page picks: Attention while a request is open or a failure asks with nothing else running, Items while a `for_each` step has 8 or more items live, Time once the run ended, else Flow.

- **Flow** is the rail map: one rail per level on the way to the live step, stacked, the top one the whole run, with a tie to the rail of what runs inside the live stop. Steps that do not need each other share a rank, stacked. A send-back is an arc with `sent back n times · round n of at most max`.
- On Flow, a `for_each` step is a band of a cell per item up to 400, else one bar in proportion with every failed and asking item still a cell. A line names each other live item, at most 3. A level of over 9 steps folds its passed stretch to `✓ 12` and its far stretch to `6 to go`. At most 5 rails show, the levels between folded into one line, and a run of one level is one small rail.
- **Items**, for the `for_each` step the report focuses on or the one with the most live items: a column per step each item runs, between not started and done, with the count in each and a cell per item in the column of its live step. The failed and asking items show in a row on top, a band shows how many items reached each column, and a line per gate says how many items it sent back. Past 60 cells a column shows its count, with failed and asking cells still drawn.
- **Time**: a row per step on the run's clock, with one level of rows under the live looprail step, its rounds from the second on and the time waited for a person hatched. Beside it, the busy time summed over items and the tokens show, each on a scale of its own; the tokens are left out when no step used a model.
- **Attention**: every row of what asks you, then every failed part with its stickers and last lines, and the operator's worries.

- The open path of the rail map is the step that asks, else the one that failed, else the one running longest, or the report's `focus` while nothing asks or failed.
- A sticker pins on whatever draws its ref: a stop, a cell, a time row, a card or a row of what asks you. One whose part changed state since the report fades and reads `as of the report`. One on a part no visual draws is listed under the lens, with that part's live state.
- Clocks count on in the browser. A change of state reaches the page at once; the live steps' lines and counts reach it in batches of `gen.batch_seconds`, 2 seconds by default, every card's newest values together.
- A row or a card links to its step on the Simple page, `simple?pin=`.
- No text of a report reaches the page as markup: every value is escaped, and a web address shows only as a fact's value from the run's own inputs, outputs or state.

## The Steps panel

Pressing a stop pins it: a step that runs, passed, failed, was skipped or has not started, an item of a `for_each` step, a ghost item whose event has not come, or a looprail step that has not run. The address becomes `?pin=<loop path>`, the step's full loop path with the loop of each looprail step above it, as `code@1[0]/implement@1[0]/tests`, so a reload or a shared link opens the same pin.

- While a stop is pinned, the page no longer follows what runs now. The pressed stop is marked current, and the Now strip names it with how it went: what it does while it runs, else `Passed in 4 min 12 s`, `Failed: <error>`, `Skipped` or `Not started`. A pinned item of a looprail step says `Nothing runs in this item now` while nothing does.
- The panel's Close and the card's `auto` unpin it, close the panel, and the page follows the run again. An open request still shows its row, with the count in the header, while a stop is pinned. A pin that names no stop shows the page unpinned.
- A step that has not started shows only what its looprail file says: its kind, description, `needs`, `takes`, `for_each` and `on_fail`.
- A step that ran also shows In this run: its state, when it started and finished, how long it took or, while it runs, how long it has run, its loops and attempts, its error, its outcome, its output cut and its outputs. Each output, an output that is a JSON object or list, and the value an item ran with show as a [JSON value](looprail-page.md#json-values). A running step adds the last lines it wrote.
- A step with an open request shows a row that says what it asks, or that it failed, with a button that opens its modal: the failure modal for a failure, the request modal for the rest.
- A shell or shell-gate step, the only kinds that write an `output.log`, has Show log, which reads the whole of it; one whose run names none, as one of a session before a resume, says `no log for this step`, and an empty one says it is empty.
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
