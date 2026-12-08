# The Simple page

This page covers the Simple page that `run --web`, `runs status --web` and `runs resume --web` serve beside the [Expert page](glossary.md#expert-page): its header, the Now strip, the cards, the operator, the Steps panel, the Run details card, the open requests and the time line. The Expert page and how to run either are in [In a browser](running.md#in-a-browser), and the routes of their server in [The `--web` server](web-server.md).

## What it is

The Simple page is for a person who wants to know what the run does now and how long it will take. It shares its server with the Expert page: its address and token, `--addr`, `--yes`, the confirmation, the inputs, the offer to update, the replies, the exit codes and the five seconds for open pages at the end.

- The page's address serves the page [`web.first_page`](configuration.md#every-setting) names, the Simple page by default. `<address>simple` and `<address>expert` serve each page whatever the setting. If you ran `--web` before and want the Expert page first, run `looprail config set web.first_page expert`.
- Each page's header has a Simple/Expert switch that links to the other page's address. Expert opens the Expert page, and Simple leaves out the step `?node=` opened. Both keep the open header sections, `?open=`. Neither page remembers the choice: the address is the page.
- Both pages share one header, as [The header, live](looprail-page.md#the-header-live) says, and the run's [title](operator.md#the-runs-title) shows in the tab too. Each path chip shows once the run has that path. A change of the header waits while a chip says it copied, and swaps in once the flash ends, so the chip and what a screen reader hears stay.
- With Follow live off, the page holds the run's changes until it is on again.
- The server draws the whole page from the run's state, so a reload, or a client with no script, gets it all. Each change comes as the HTML of the parts it changed, which the page swaps in. The first change, which draws each part as the server drew the page, swaps in a part only when it differs.
- A question, a failure's explanation, the operator's proposal, its [status update](glossary.md#status-update), a field's description and an output that reads as text show as Markdown, with the Expert page's rules except that a relative link shows as its text and a bare `www.` host or mail address links. A failure's error and output show as they are, and a line the page cuts or puts in a title is plain text.

## The strip and the cards

- The Now strip, in the header's status bar, says the step the run is at, with the counts that exist, as `item 3 of 6 · eu-west/b`, `round 2` or `sent back once`, and the step's description cut to a line. While one step holds over nine tenths of the run's time, it says `in <step> for <time>` in place of `step n of m`. When no step runs, asks or failed, as between two steps or while a `for_each` list is not known yet, it says `Between steps` and names none.
- With an [operator](glossary.md#operator), its latest [status update](glossary.md#status-update) shows in the operator's control in the title row, as [The operator](#the-operator) says, not in the strip.
- The status bar also holds the run's icon, the estimate with its confidence, and Pause and Stop…, which asks first. Only Stop the run stops the run: Keep running, Escape and every later opening of the question leave it going. Its bar has a segment per step of the run, a cell per item of a `for_each` step whose list is known. A list not known yet is hatched, and says the step that sets it.
- Below, at most three cards: the run's steps, the items of the outermost `for_each` step the run is in, and the steps of the run the focus is in, with the way down to it. The focus is a step that asks you, else a failure that asks, else the step running longest. Every stop and every item is a link that pins it and opens its [Steps panel](#the-steps-panel), and `auto` releases it.
- The open request the focus has, or the first, shows with its buttons or fields, and a pager through the others. Each is answered through the reply route, as on the Expert page. See … on the Line opens the Expert page at that step, as `expert?node=<loop path>`.
- A form sends every field it shows. Cancel, Decline and Leave it to the agent go with a required field blank, and Send and Start the run wait until it is filled.
- Red marks only a failure that asks a person. A gate that sends the run back is amber, `sent back n times`, with `(max m)` only when `run --web` loaded the looprail file.
- The page's panel takes the window's width, less a small margin, at a desktop's width as at a phone's. Its prose, as a question, a description or a note, keeps to about 80 characters a line.

## The operator

When the run has an operator, the page shows it as one control in the header's title row, its Ask Operator, which opens its briefing sheet. A run with no operator shows neither. The Expert page shows the same control, which opens its Ask Operator view in place of the sheet, as [The header, live](looprail-page.md#the-header-live) says. [Status updates and estimates](operator.md#status-updates-and-estimates) says what an update holds.

- The control holds the operator's mark in a ring, a word, a line, the time left and `n new`. The time left is the latest update's estimate in words, or `unknown` with none or once its latest end passed.
- The word is `Watching`, or `Looking into it` while a turn runs, or `Needs you` while a failure or a command it asks you to run is open. It is `Done` once the run ended, and `Operator stopped` once the operator failed.
- The line is the latest update's headline, else the operator's latest note on the run, else `Watching the run`. A failed operator's line says why it failed.
- The ring's solid arc is the run's time so far, on a scale that ends at the latest end the estimate gives. Its lighter end arc spans the earliest end to the latest, so a wide arc is a loose estimate. With no estimate, or one whose latest end passed, the ring is plain.
- `n new` counts the updates since the latest this browser saw in the sheet or the Expert page's Ask Operator view, kept in the browser for each run. The browser knows an update by what it says, so the count holds when another page server, as `runs status --web` or a resume starts, follows the same run. A browser that never opened either counts the updates there when the page loaded as one. Once the update it saw is no longer among the kept ones, every kept update counts.
- A click, Enter or Space opens the sheet, a dialog that slides up from the bottom at a phone's width. Escape or Close closes it.

The sheet's parts come in this order, and a part with nothing to show is left out:

| Part | Shows |
| ---- | ----- |
| Needs you | Each open failure, with the operator's response, and each command it asks you to run. They are the cards of the page's own open requests, answered the same way, so an answer in one place clears both. |
| Now | The latest update, then the earlier ones, newest first, each with the time the page saw it come. Its text is the operator's Markdown, marked as the operator's. |
| Time left | The operator's estimate, its confidence, who made it, `operator's own` or `computed` from the run's timings, what it rests on, and the check when the middles of the two ranges are over 3 times apart. Beside it, the page's own estimate from [the time line](#the-time-line), or `unknown` and why. |
| Worries | What worries the operator, one per line. |
| Ask the operator | `What is happening?`, `How long left?`, `Why is this slow?` and a box, each posted as [the operator's `ask` reply](web-server.md#the-operators-replies-and-content). The answer shows under it, marked as the operator's, and Stop stops the turn while it answers. A failed operator is asked nothing. |

- While you answer a card of Needs you, the sheet holds the run's changes. A card whose request was answered elsewhere or withdrawn still goes at once, and what you typed in the others stays.

## The Steps panel

Pressing a stop pins it: a step that runs, passed, failed, was skipped or has not started, an item of a `for_each` step, a ghost item whose event has not come, or a looprail step that has not run. The address becomes `?pin=<loop path>`, the step's full loop path with the loop of each looprail step above it, as `code@1[0]/implement@1[0]/tests`, so a reload or a shared link opens the same pin.

- While a stop is pinned, the page no longer follows what runs now. The pressed stop is marked current, and the Now strip names it with how it went: what it does while it runs, else `Passed in 4 min 12 s`, `Failed: <error>`, `Skipped` or `Not started`. A pinned item of a looprail step says `Nothing runs in this item now` while nothing does.
- The panel's Close and the card's `auto` unpin it, close the panel, and the page follows the run again. An open question still shows, with the count in the header, while a stop is pinned. A pin that names no stop shows the page unpinned.
- A step that has not started shows only what its looprail file says: its kind, description, `needs`, `takes`, `for_each` and `on_fail`.
- A step that ran also shows In this run: its state, when it started and finished, how long it took or, while it runs, how long it has run, its loops and attempts, its error, its outcome, its output cut and its outputs. Its output, or an output, that is not text, or is text that holds a JSON object or list, shows as a [JSON value](looprail-page.md#json-values), as do an output whose name is a secret's and the value an item ran with. A running step adds the last lines it wrote. A failed step that asks shows its Retry, Skip and Stop, and the action area points to them.
- A shell or shell-gate step, the only kinds that write an `output.log`, has Show log, which reads the whole of it; one whose run names none, as one of a session before a resume, says `no log for this step`, and an empty one says it is empty.
- A looprail step shows its steps as a rail, each with how it went, or what it does and what it needs when it has not started. Pressing one moves the pin to it. A looprail step that has not run shows its steps as its file has them, not pressable yet.
- A `for_each` step lists its items, each pressable, with the first 100 shown and Show more for the rest. A list not known yet says the step that sets it.
- An item is named `item N of M` and its short label, as `item 3 of 6 · eu-west/b`, in the panel's title, its rows, the Now strip, the tooltips, the names a screen reader reads and the way down to it. The label is a string item itself, else the short id or title of its value, else its short words, cut to 24 characters, as the Expert page names it; an item with none is named `item N of M` alone, and `item N` while its list is not known. The value an item ran with shows whole as a JSON value; when the page has only the value cut short, as an event holds it, it says `value cut`.
- The panel reads as the step's details on the Expert page, with the same sections and labels. Its errors, and an output that holds no JSON object or list, are plain text.
- With the page's script, a press pins the stop with no reload, the focus goes to the panel's heading, and Close gives it back to the stop. As a live change draws the panel again, the focus and the scroll inside it stay where they were; the panel of another stop opens at its top. A press that draws no panel moves the focus nowhere.
- The panel's times are in the browser's own time zone, as on the Expert page. Without the page's script they are in UTC, and say so.
- Each stop, tile and cell is named to a screen reader as `<name>, <state>: pin and open its steps`. While a stop is pinned, the tab's icon is the run's: it shows the run waiting when it needs you and no step runs.

## Run details

Under the cards, a Run details card, closed until you open it, shows the run's inputs and its [state](../../docs/LRPS/state.md). A run with neither shows no card and no chips.

- Each input shows its name and its value. When the page saw the confirmation or the inputs form ask for it, a value left at its default is marked `default` after it, and a value given in place of a default has `view default`, which shows the default. A secret's default never shows. A page that did not see it asked, as `runs status --web` of a run that already started, says nothing of where a value came from.
- Each state entry shows its value, and under it how often it changed, with the step that changed it last, or `never changed` for an entry no step has written yet, or `at start` before the run's first state event.
- A pinned item's run shows its own inputs and state there too.
- The header's Inputs show them as `name=value` chips, and `+n` for the rest, which opens the card. The Expert page's `+n` links to the card here.
- A value is plain text, cut to a line. A list shows its count and its first items.
- A value the line does not hold whole has View all, which opens it in a dialog: a list or an object as a tree, as the Expert page draws a [JSON value](looprail-page.md#json-values), with its Copy and Expand all, and text as it is. A live change leaves the dialog open and as it was.
- Without the page's script, Show all, under the line, shows the whole value in place of View all.
- The value of an input or entry whose name holds `token`, `secret`, `password` or `key`, in any case, shows as `••••` until you open its reveal, in the card and in the dialog. So does the value under such a key, at any depth, in a line and in a tree.
- The card, its view default and reveals, and the folds and reveals of a tree in it, stay open or closed as the page swaps in each change.

## The time line

- The time card shows the estimate, its kind and confidence, and the Run time row, with the queue and `Nothing runs now` when they apply. What the estimate is drawn from and what it leaves out, one short sentence each, show only in its tip. The tip shows while the pointer is on the estimate, while it has the keyboard's focus, or once a click or a tap opens it, until Escape, a click outside or another tap closes it. The status bar shows the estimate alone.
- When the operator's latest [status update](glossary.md#status-update) gives its own estimate, the time line shows that, marked `Operator`, with its confidence. Its tip gives, one short sentence each, the operator's basis, how looprail's own range stands beside it, and what it leaves out. Beside the range goes a word when the update's check found the two over 3 times apart, else the check itself. What it leaves out is time waiting on you, and extra rounds unless the operator allowed for them. The basis and the check are clipped to 90 characters.
- Once the latest end of the operator's estimate passed, the time line shows the page's own again, until a newer update gives a new estimate, and the operator's control and sheet say `unknown`, as every front does: see [Status updates and estimates](operator.md#status-updates-and-estimates). A status turn that runs out of its cap, or fails, posts none.
- Otherwise the time line never gives one number. It says `Can't tell yet` with what it knows, until the run did 5 minutes of work and a step ran twice or two items finished. Then it gives a range, from the fastest to the slowest of them, with where it comes from and what it leaves out.
- The time the run waits for you is taken out of every estimate, and shows apart, as the page measured it while it was open, since no event carries the time of a question. A page that began following the run after it started, as `runs status --web` does, says in the tip that the earlier history may be incomplete. It knows the earlier passes and send-backs only as far as the run's record keeps them, and none of the time the run waited for you before then. An estimate drawn from passes or items that ran before then says they may hold such time.
