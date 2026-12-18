# The looprail page

This page covers the page [`looprail render`](../../docs/reference/cli/render.md) draws of a looprail, and what the live pages of `run --web` and `runs status --web` add to it: the Line, Setup and State views, a step's details, its JSON values, the chooser, the theme and the header both live pages share. [See the looprail](../docs/#see) opens it and shows the shape of each kind of step, such as a shield for a [gate](glossary.md#gate); the inputs are a door. The rest of the live page is in [In a browser](running.md#in-a-browser).

## The views

The Line view shows how the steps run. The Setup view shows their configuration.

- **Picking a step.** It shows what the step reads and writes, its [`needs`](glossary.md#needs), [`when`](glossary.md#when), [`for_each`](glossary.md#for_each) and [`on_fail`](glossary.md#on_fail), a script step's runtime, and its [brief](glossary.md#brief) with `{{ }}` references as written. The address names the step, so you can link to it.
- **Line.** A looprail opens on its Line view (`#<looprail>~line`), drawn top to bottom as a rail. An address of the old Graph view, `#<looprail>~graph` or `#<looprail>~steps`, opens the Line.
  - Steps that each need only one step, or that start a looprail and need no step, run at once, the next step joining them again if there is one. A step with an `on_fail` path stays on the main line, so its path has the gutter.
  - Steps that run at once stack top to bottom as lanes beside the rail, each a card the full width of the line on a spur off the rail. A caption above them says how many run, as `5 at once`, and `all 5 join` under them says the next step joins them. A lane of several steps holds them in order in its card.
  - A stop in a lane is one line: its shape, name, kind or state, tags and actions, which wraps when the line is too narrow. Its details open under it, inside its card.
  - `on_fail` paths run in a gutter on the left, one lane each, the shortest innermost, so nested paths never cross.
  - A looprail step opens in place, or is gone into, with crumbs back up. An agent's brief opens in a sheet.
  - A `for_each` step is tagged "repeats per item". When every step of a split repeats, its caption says `each repeats per item` instead.
- **The selector.** The header's selector of the views reads Expert, Setup and, for a looprail that keeps state, State. Expert opens the Line, `#<looprail>~line`, and is marked on the Line and on a step's details. On a folder's page each looprail has its own.
- **Setup.** The selector's Setup opens `#<looprail>~setup`: what the looprail, and each looprail it runs, runs with. Each entry names the file that defines it and links to the steps that use it. Without JavaScript it is part of the plain page.
  - Named agents: the [`lifetime`](glossary.md#lifetime), each `llm` row in order with its provider, model, command, `config` and the harness it starts, the [limit](glossary.md#limits) key the agent counts against, and what `--set @<name>` pins.
  - Decision models: the `llm` rows, and the limit key `decision-model.<provider>` of each row's provider.
  - Limits: each key the run uses, its `max_parallel`, and where it comes from: `--limit`, the file, or the looprail step whose looprail sets the largest. A key a step counts against that nothing sets shows as no cap.
- **State.** A looprail that declares [run state](glossary.md#run-state), or runs one that does, shows it as the live pages do, from the same part of the [`design`](../../docs/reference/protocol/events/design.md) event: state chips on the Line's stops, Its state on a looprail stop, and the selector's State after Setup, `#<looprail>~state`. [The State view](state-view.md) says what each shows. A file with no `[state]` draws none of it.
- **Step details.** A stop's link to every detail opens the step's card (`#<step>`) beside a searchable list of the steps. `j` and `k` move between steps, and `Esc` or Back returns to the Line.
- **Chooser.** On a folder's page, the page is named after the folder, and the looprail's name in the header opens a list of every looprail, with a search box. Names that match come first, then descriptions, then what the steps and their briefs say.
- **Theme.** The Theme button, a half-filled circle, opens a small dialog with three choices. A change shows at once and is saved at once, and Reset returns all three to their defaults. Escape, Done, the close button or a click outside closes it.
  - **Mode** is Auto, which follows the device and changes with it, Light or Dark.
  - **Style** is Autumn, the default, Hearth, Oat, Ink & Cream, Clay, Moss, Plum, Harbour, Tidewater, Kingfisher or Letterpress. A strip under it shows the style's colours.
  - **Colour vision** is Standard colours, Protanopia, Deuteranopia or Tritanopia. Each moves the step-kind and state colours further apart, and leaves the page, text and buttons as the style has them.
  - On the live pages of `run --web` and `runs status --web`, each change is saved to `~/.looprail/config.toml` as [`web.theme_mode`, `web.theme_style` and `web.color_vision`](configuration.md#every-setting), so every later run opens both pages in that look, from the first paint and with scripts off. A choice the file refuses, such as a managed file, says "Not saved" and why, and the tab keeps it until it reloads. The old button's choice in the browser is not carried over.
  - A page `looprail render` wrote, or a page saved to a file, keeps the three choices in the browser's `localStorage`, as `looprail-theme` (the mode, as the old button kept it), `looprail-theme-style` and `looprail-color-vision`.

## The live pages

`run --web` and `runs status --web` draw the Line, the step list, the step details and Setup from the run's [`design`](../../docs/reference/protocol/events/design.md) event, not the file, so a file changed or deleted since the run started changes nothing.

- The design holds each step's kind, needs, `on_fail`, `for_each`, brief, named agents and, on a script step, its runtime, the [run state](glossary.md#run-state) entries a step references and the outputs it takes, each looprail's `[state]` and the outputs it hands back from it, the named agents and the limits.
- So the live pages show which state entries a step reads and writes, and a script step's runtime. Nothing else of its work is there: the inputs and outputs a step reads and writes, its script text, decision models and a looprail's inputs show on `render`'s page only.
- **Title, live.** While the run goes or once it ended, a click on the header's title, or on the pencil beside it, sets the [run's title](operator.md#the-runs-title), as [The header, live](#the-header-live) says.
- **Operator, live.** For a run with an [operator](glossary.md#operator), the Ask Operator view, which the header's Ask Operator control opens, shows its latest [status update](glossary.md#status-update), with its estimate and confidence, and the earlier updates folded under it. [In a browser](running.md#in-a-browser) says what the view holds, and [The operator](simple-page.md#the-operator) where the Simple page shows the update.
- **State, live.** The run's values and changes fill in the state chips, the State view and Its state, and the small nodes of a looprail step's item rows get pips. [The State view](state-view.md) says what each shows.
- **Controls, live.** On `run --web`, and on `runs status --web` while a runner holds `run.lock`, the header's status bar offers Stop… and [Pause](glossary.md#pause)/Resume. See [In a browser](running.md#in-a-browser).

## The header, live

The two pages of `run --web` and `runs status --web`, the [Simple page](glossary.md#simple-page) and the [Expert page](glossary.md#expert-page), share one header. Top to bottom it holds:

| Part | Holds |
| ---- | ----- |
| Title row | The run's [title](operator.md#the-runs-title), or the looprail's name while the run has none, with a pencil. Then the `toml`, `run` and `checkpoint` chips, Ask Operator, the selector of the views and the Theme button. |
| Name line | The looprail's name and the short run id, then the description on one line. A click on the description opens it in full on the Expert page, and a press opens it in place on the Simple page, as [the Simple page](simple-page.md#what-it-is) says. |
| Run bar | The state pill, then Slots & totals: a meter per [limit](glossary.md#limits) of each agent and of shell, the total tokens, and the code added, removed, edited and read. Then the run time, Connected and Follow live. |
| Inputs | The run's inputs as `name=value` chips, each value a [JSON value](#json-values), secrets masked, with `+N` for the rest, which opens every input of the run in a modal of its own, on either page. |
| Status bar | The Now strip: the current step, how long it has run, its description and the estimate with its confidence. Then the progress bar, which notes the lists not known yet, then Stop… and Pause, or Resume while paused. |

- A click on the title or the pencil opens a field, on either page. Enter sets the title, and Escape cancels.
- Ask Operator is the operator's control, and it works the same on both pages, as [The operator](simple-page.md#the-operator) describes it. It opens the Ask Operator view, on the Simple page in place of the run and on the Expert page as a view of its own. There it reads Close Operator, which returns to where the view was opened from.
- The selector of the views is the same on both pages: first, for a run with an [operator](glossary.md#operator) while `features.gen` is on, [Gen](simple-page.md#the-gen-view), then Simple, Expert, Setup and, for a run whose looprail or one it runs declares [run state](glossary.md#run-state), State with the count of the run's changes. Expert opens the Expert page's Line, `expert#overview~line`, Setup its Setup and State its State view.
- The selector marks one entry: Gen on the Gen view, `simple?view=gen`, Simple on the rest of the Simple page, and on the Expert page Expert on the Line and a step's details, Setup or State on theirs. While the Ask Operator view shows, it marks none.
- On the Expert page, Expert, Setup and State change the view in place, at any address of the page. From the Simple page each opens the Expert page at its view. Gen, from either page, opens the Simple page's Gen view, keeping `view=gen` beside `?open=`.
- State shows once the run's design says the run keeps state, with no reload. The count is the server's, the same on both pages, and a screen reader hears it as `State, 3 changes`. Under 700 px wide the count shows only to a screen reader.
- The `+N` inputs modal is out of the page's modal queue, as the [value viewer](glossary.md#value-viewer) is: it opens above a modal that is open, and Esc closes it alone. While a modal is open, the header's row of inputs stays above the dimmed page and can still be pressed, its fold, its value chips and `+N` alike, and the modal starts below it. The rest of the page is inert.
- Stop… asks first, "Stop the run?", with Keep running and Stop the run. The status bar stays in view, so a run can always be stopped.
- On the Expert page the server draws Ask Operator, the selector of the views, the inputs and the status bar from the Simple page's changes, so the two pages show them alike. Until it first sends them, Ask Operator is not shown, the selector has no State, and the status bar shows only Stop… and Pause.
- Slots & totals, Inputs and the status bar each fold by a chevron, and each starts folded. Folded, Slots & totals shows the busy slots of all slots, the context tokens or the tokens in and out, and the code as `+added −removed`. Inputs shows how many are set, as `8 set`. The status bar shows the step and the estimate on one row, and the progress bar on a full row below.
- Until the run has a limit slot, tokens or code changes, Slots & totals has nothing to show, and both pages hide its chevron.
- The address names the open sections, as `?open=slots,inputs,now`. Each chevron click rewrites it in place, so a reload or a shared link opens the same sections. Every entry of the selector carries it with its `#…`, so the page it opens opens them too, at its view. Nothing else stores it.
- As the page scrolls, only the title row and the status bar stay pinned. On the Expert page's desktop layout, whose panes scroll in place of the page, a pane scrolled down drops the other parts until it is back at its top.
- Under 700 px wide the button rows are centred and fill the width: Ask Operator by its ring alone, the selector across the width that is left and the Theme button on one row, and Pause and Stop… as two equal buttons. An open status bar folds to its thin form once the page scrolls.

## Setup, live

- Each named agent is one card. Its header holds the name, the `lifetime` and `unused` or `N steps`, a button that shows the links to those steps.
- Under it, the folder of the files that define the agent shows once, cut in the middle when it does not fit, with the full path on hover. Each file then shows as a chip with `.toml` dropped: the first 5, and a `+N more` chip that shows the rest.
- The `llm` rows show on one line in the order a session tries them, as `claude / opus → grok / grok-4.5`.
- The Limits table holds the limits the design resolved, and a key the run's `--limit` set once the run reports its slots. It shows each key's [slots](glossary.md#slot) in use and waiting as the run goes, and, on `run --web`, the home's kind limits.

## Line, live

On `run --web` and `runs status --web` the Line also shows the run.

- A `for_each` stop opens downward into a row per item, once the run reported the step's list. Before that it shows no count and no rows, and a count has a total only once the list is known.
- A plain step's row is the item's label, state, time and last line.
- A looprail step's row is the item's label and a small track of its run's steps, each the small shape of its kind in its state, with the step that runs named. A nested `for_each` shows its count of items passed. The label opens the item's own line in place, to any depth.
- A list of more than 8 items folds what passed and what waits, and puts what asks, failed or runs first. More than 12 get a filter. A stop that is done with nothing amiss folds its rows.
- A `for_each` stop in a lane sums its items up on its own line: a strip of one cell per item in its state, once the list is known and while it has at most 40 items, a count such as `7/9`, and Rows. Rows opens its rows under the line, inside the lane's card. Its rows start folded, and open once an item asks or failed. What a person chose holds over a repaint.
- In and out is the one way to a node's details: the button on every stop, row and nested stop, and a stop on a track, opens them in a modal with Close at its foot and the page behind it inert, the header's row of inputs apart. It opens only while no other modal of the shell is open.
- Pressing a stop or a row opens nothing under it, a looprail step is gone into and never opens in place, and a stop has no Show brief button and no link to a page of its own.
- The modal shows what the node does in the run: its state, stream, outputs, files, items and attempts, with the values the run gave the inputs of its run. An item's shows its stream, its `each` value and outputs, and a looprail item's its run inputs and what it gave back.
- Under them it shows what the design says of the step: its flow, the looprail it runs, its brief, and its named agents with every file that defines them and their `llm` rows on one line.
- A click in the trail shows its node on the Line. `o` or Enter there, and a click on a margin note's line, open the node's modal at that record.
- A gate that sent the run back says once why and where to, and how often. Its `on_fail` path is drawn solid and marked taken, and a path never used is faint.
- A [`wait` step](../../docs/LRPS/kinds/wait.md) that waits on its condition has a state of its own, `waits on file`, `command`, `signal` or `api`, and the run bar says waiting while only waits are left. Its line and its details say what it waits for, since when and how long, the attempt and the time left of its timeout. They also say what its condition met, as an api's last status and requests unanswered in a row.
- The details of a wait step show its settings as the design writes them, a template as its text, and once it settled how it ended: its condition held, it timed out, or its condition failed and why. On a wait on `until.signal` that takes a signal, and on no other, they offer Release… and Fail…, as [Signalling a wait step](run-control.md#signalling-a-wait-step) says.
- A stop that ran again has a switch of its runs, each by the engine's number for it. An earlier run shows its items, rows and log as they ended.
- The server keeps a stop's first run and its latest five, and the switch says how many it dropped. A run a send-back cut short while it ran is not kept, and the stop says so. A run that never started, as one that waited for a slot or was skipped, is not shown.
- A loop back inside an item's run shows on its track as an arc with a count, and on its row as `↺` and how often. The stop above says once how many items looped back, with Show timelines.
- The `↺` of a row, or Show timelines for every row, opens a timeline per gate that sent the run back. It says the gate, the step it went back to and where the gate sits. It says how often against the gate's `max_loops`: `max 2`, or `no cap` for a gate with no `max_loops`. The cap comes from the run's design. Each round lists its steps with their times and when it ran, and a step or Open round opens that run. A `+` after a count means earlier runs are no longer kept, so it is at least that many.
- An item whose run of a looprail step has a title, from the operator or a `title.txt` in its folder, is named by that title in place of any name from its value, as [Titles of item runs](item-run-titles.md) says.
- An item with no such title is named by a short id or title from its value, as `#863 follow-ups`, else by its short words, as `eu/b`, cut to 24 characters, with the whole title on hover. An item whose value has no name of its own, as a blank string, is named `item N` on its row and on hover, like one with no value, never from the titles inside its run.
- The terminal UI's rows name it by the same rule. Once its list is known the page names it from its whole value. A value the run cut short, with no list known, is named `item N`, counted from 1, on its row and on hover, never by its cut value; a string cut short is named so in the jump index too. An item with no value of its own takes the first title on the items inside its run. The value itself shows only in In and out.

## Margin notes

- Margin notes show each stop, row and nested stop's newest one to three log records beside it, one or two for a stop in a lane. A call and its result share one line, a thought shows as its growing last line, and a failure's output as its first line in red.
- A parent rolls up the newest line from inside it, with a short path such as `…/zone b/probe`, and a fold rolls up the rows it hides. A settled node shows one summary line, such as `14 items · 25 calls · ✗1 on try 1, then ✓ · 19s`. Clicking a note line opens that node's stream, failed output or files.
- The notes sit in the margin right of the Line column, which narrows to 600-720 px for them, while the Line pane is at least 900 px wide. On a narrower pane, as when the trail is dragged wide or on a phone, they drop under their nodes. While they show, an item row's own last line is hidden.
- The Notes button in the Line's header turns the notes off and on, and the browser remembers the choice in `localStorage`, as `looprail-notes`. Whether they show or not, a node's shape pulses once for each new record in it.
- The notes and the trail point at each other. Clicking a note line also selects its record in the trail, fetching it and opening its episode when they are not on the page, and the line stays marked.
- On a phone the tap opens the node's details and sets the sheet's peek bar to that episode, and leaves the sheet as it was.
- With a mouse, hovering an episode or a row rings its node on the Line, or the nearest node drawn above it, and lights its note. Hovering a node, a note or a note line lights its episode and row.
- Each note, even a node's with no records yet, has a `⟩` that scopes the trail to that node.

## JSON values

Every value is one component on the Expert page, the [Simple page](simple-page.md) and a page `looprail render` wrote. That holds for an input, an output, a step's or an item's outputs, the value an item ran with, a state entry or its change, what a trail row was given, a step's `body` or `arguments`, a declared default and the operator's proposal.

- Each value gets a line of at most 80 characters: a list as `N items: first, second, …`, anything else as its text, JSON with its keys sorted for a value that is not a string, cut at a word. The value under a secret's key is masked in the line first.
- A value its line holds whole shows inline, as that line. Any other is a chip, a button that shows the line and opens the whole value in the value viewer. A trail row's raw value is a chip that shows `{…}`. In a Trail episode's header and the Trail table's inputs column a line that does not fit its place is cut short; elsewhere it wraps.
- The viewer is a dialog of its own, above any modal that is open. It shows a string as text, cut at 4000 characters, and anything else as a tree of folds, coloured by type, with Expand all and Copy. Esc or Close closes the viewer alone, and gives the focus back to the chip.
- In the tree the first two levels start open, a closed fold says how many keys or items it holds, and keys show sorted. A fold shows its first 50 entries and Show more for the next 50.
- A value whose compact JSON is over 64,000 characters shows as a bounded tree, one level open. Each list and object keeps its first entries, the last of them saying how many more there are, each long string and key is cut, and a deep value is said in words, as `[12 items]`. A secret's key cut short of the word that names it shows its value as `••••`, with no Reveal.
- The value of a key whose name holds `token`, `secret`, `password` or `key`, in any case and at any depth, shows as `••••` until you open its Reveal in the viewer. An input, an output or a state entry with such a name shows `••••` on its chip, and its whole value under Reveal. Copy copies each secret as `••••` until you revealed it, and each opening of the viewer starts with every secret masked.
- The folds are native disclosure widgets, so Tab reaches each one and Enter or Space opens it.
