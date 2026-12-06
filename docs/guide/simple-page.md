# The simple page

This page covers the simple page that `run --web2`, `status --web2` and `runs resume --web2` serve: its header, the Now strip, the cards, the operator, the Run details card, the open requests and the time line. The `--web` page and how to run either are in [In a browser](running.md#in-a-browser), and the routes of their server in [The `--web` server](web-server.md).

## What it is

The simple page is a preview, for a person who wants to know what the run does now and how long it will take. Everything else is as `--web`: the server, its address and token, `--addr`, `--yes`, the confirmation, the inputs, the offer to update, the replies, the exit codes and the five seconds for open pages at the end. `--web2` with another mode flag is exit 2.

- The page's address serves the simple page, and `<address>expert` the `--web` page of the same run, which its Expert switch links to. The Expert page's header has the same switch, whose Simple goes back to the page's address and leaves out the step `?node=` opened. Neither page remembers the choice: the address is the mode. The header names the run as `--web` does, with the short run id, the run's [title](operator.md#the-runs-title), also in the tab, and the `toml`, `run` and `checkpoint` chips, each once the run has that path, which copy as there. Set the title on the `--web` page.
- The server draws the whole page from the run's state, so a reload, or a client with no script, gets it all. Each change comes as the HTML of the parts it changed, which the page swaps in. A question, a failure's explanation, the operator's proposal, its [status update](glossary.md#status-update), a field's description and an output that reads as text show as Markdown, with the rules of `--web` except that a relative link shows as its text and a bare `www.` host or mail address links. A failure's error and output show as they are, and a line the page cuts or puts in a title is plain text.

## The strip and the cards

- The Now strip, under the header, says the step the run is at, with the counts that exist, as `item 3 of 6`, `round 2` or `sent back once`, and the step's description cut to a line. While one step holds over nine tenths of the run's time, it says `in <step> for <time>` in place of `step n of m`. When no step runs, asks or failed, as between two steps or while a `for_each` list is not known yet, it says `Between steps` and names none.
- With an [operator](glossary.md#operator), its latest [status update](glossary.md#status-update) shows under the strip, as [The operator](#the-operator) says, not in it.
- The strip also holds the run's icon, the time line, Pause and Stop, which asks first and kills as Kill does, and a bar with a segment per step of the run, a cell per item of a `for_each` step whose list is known. A list not known yet is hatched, and says the step that sets it.
- Below, at most three cards: the run's steps, the items of the outermost `for_each` step the run is in, and the steps of the run the focus is in, with the way down to it. The focus is a step that asks you, else a failure that asks, else the step running longest. A tile pins its item, and `auto` releases it.
- The open request the focus has, or the first, shows with its buttons or fields, and a pager through the others. Each is answered through the reply route, as on the `--web` page. See … on the Line opens the `--web` page at that step, as `expert?node=<loop path>`.
- Red marks only a failure that asks a person. A gate that sends the run back is amber, `sent back n times`, with `(max m)` only when `run --web2` loaded the looprail file.

## The operator

When the run has an operator, the page shows it as one control under the Now strip, which opens its briefing sheet. A run with no operator shows neither. [Status updates and estimates](operator.md#status-updates-and-estimates) says what an update holds.

- The control holds the operator's mark in a ring, a word, a line, the time left and `n new`.
- The word is `Watching`, or `Looking into it` while a turn runs, or `Needs you` while a failure or a command it asks you to run is open. It is `Done` once the run ended, and `Operator stopped` once the operator failed.
- The line is the latest update's headline, else the operator's latest note on the run, else `Watching the run`. A failed operator's line says why it failed.
- The time left is the latest update's estimate in words, or `unknown`.
- The ring's solid arc is the run's time so far, on a scale that ends at the latest end the estimate gives. Its lighter end arc spans the earliest end to the latest, so a wide arc is a loose estimate. With no estimate the ring is plain.
- `n new` counts the updates since this browser last opened the sheet, kept in the browser for each run. A browser that never opened it counts the updates there when the page loaded as one.
- A click, Enter or Space opens the sheet, a dialog that slides up from the bottom at a phone's width. Escape or Close closes it.

The sheet's parts come in this order, and a part with nothing to show is left out:

| Part | Shows |
| ---- | ----- |
| Needs you | Each open failure, with the operator's response, and each command it asks you to run. They are the cards of the page's own open requests, answered the same way, so an answer in one place clears both. |
| Now | The latest update, then the earlier ones, newest first, each with the time the page saw it come. Its text is the operator's Markdown, marked as the operator's. |
| Time left | The operator's estimate, its confidence and what it rests on. Beside it, the page's own estimate from [the time line](#the-time-line), or `unknown` and why. |
| Worries | What worries the operator, one per line. |
| Ask the operator | `What is happening?`, `How long left?`, `Why is this slow?` and a box, each posted as [the operator's `ask` reply](web-server.md#the-operators-replies-and-content). The answer shows under it, marked as the operator's, and Stop stops the turn while it answers. A failed operator is asked nothing. |

## Run details

Under the cards, a Run details card, closed until you open it, shows the run's inputs and its [state](../LRPS/state.md). A run with neither shows no card and no chips.

- Each input shows its value, and `given` or `default` when the page saw the confirmation or the inputs form ask for it. A page that did not, as `status --web2` of a run that already started, says nothing of where a value came from.
- Each state entry shows its value and how often it changed, with the step that changed it last, or `never changed` for an entry no step has written yet, or `at start` before the run's first state event.
- A pinned item's run shows its own inputs and state there too.
- The header shows the first three inputs as `name=value` chips, and `+n` for the rest, which opens the card.
- A value is plain text, cut to a line, with Show all for the whole of it. A list shows its count and its first items.
- The value of an input or entry whose name holds `token`, `secret`, `password` or `key`, in any case, shows as `••••` until you open its reveal.
- The card, its Show all and its reveals stay open or closed as the page swaps in each change.

## The time line

- The time line never gives one number. It says `Can't tell yet` with what it knows, until the run did 5 minutes of work and a step ran twice or two items finished. Then it gives a range, from the fastest to the slowest of them, with where it comes from and what it leaves out.
- The time the run waits for you is taken out of every estimate, and shows apart, as the page measured it while it was open, since no event carries the time of a question. A page that began following the run after it started, as `status --web2` does, says so: it knows the earlier passes and send-backs only as far as the run's record keeps them, and none of the time the run waited for you before then. An estimate drawn from passes or items that ran before then says they may hold such time.
