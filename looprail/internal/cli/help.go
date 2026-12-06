package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// command is one command of the overview. Its details are what help prints
// about it, one fact each, and its example is a call of it.
type command struct {
	name, args, summary string
	details             []string
	example             string
}

type commandGroup struct {
	title    string
	commands []command
}

var commandGroups = []commandGroup{
	{"Run", []command{
		{name: "run", args: "[looprail] [inputs-json]", summary: "Run a looprail", example: `looprail run --tui checks '{"dir": "."}'`, details: []string{
			"The looprail is a file path, or a bare name such as checks found in the project's or your home's .agents/looprails. When both have it, run asks which, and --std fails.",
			"--web, --web2, --tui, --std and --detach pick how to follow the run, at most one. With none, at a terminal, run asks which; with CI set, or stdin or stdout not a terminal, it opens the terminal UI.",
			"Every mode runs the looprail in a background process. With --std, events go to stdout and replies come from stdin as JSON lines, and the looprail comes from stdin when no file is given.",
			"A new run in --web, --web2 or the terminal UI first shows its inputs, models and limits, and starts once a person confirms them. --yes skips that; a continued run, --std and --detach never ask.",
			"With --unattended, inputs it was not given and a checkpoint with neither --continue nor --fresh exit 2. It holds for this call only, and looprail status shows where the run stopped.",
			"A looprail, or one it runs, of an older spec major, or that loads only once updated, gets the offer to update it before any step. --migrate updates unasked; --std offers only with --offer-migrate.",
		}},
		{name: "runs", summary: "List the project's runs, and at a terminal act on one", example: "looprail runs --json", details: []string{
			"At a terminal, opens the runs, newest first: ↑/↓ or k/j move, Enter opens a run, and q, Esc or Ctrl-C quits. Otherwise, or with --json, prints the runs as a table or as JSON.",
			"/ and ? search the runs, n and N repeat the search, f cycles the state filter, s the sort and S its direction, and u rereads the runs.",
			"A run's page shows its file, project, state, steps, inputs, checkpoint and whether a process runs it, with the actions (r)esume, (d)elete, (w)atch, (s)top and (c)ancel.",
			"Resume continues a run that is not live, as looprail runs resume does. Delete asks y/n and removes the run's folder, never a live run's.",
			"Watch follows a live run as status --watch does, or prints a finished run's status. Stop asks a live run to stop as Ctrl-C would, keeping its checkpoint.",
			"Cancel goes back to the list. An action the run does not allow is dimmed, with a line saying why.",
		}},
		{name: "runs resume", args: "[--web | --web2 | --tui | --std | --detach] [run]", summary: "Continue a run from its checkpoint", example: "looprail runs resume --tui a-028aac4ddb2f", details: []string{
			"Picks the run by name or prefix or, at a terminal, from the runs table, which / and ? search as the runs list does.",
			"With no mode flag, asks how to follow it as run does. --web, --web2, --tui, --std and --detach go to run as they are, and so do --stop-with-parent and --unattended, for this resume only.",
		}},
		{name: "status", args: "[--watch | --web | --web2] [run folder | run id]", summary: "Show a run's state, or follow it live", example: "looprail status --watch a-028aac4ddb2f", details: []string{
			"A run id is one looprail runs lists, under --project. Under each step it prints the operator's note on it. After the run's state, before Waiting on you, it prints the operator's latest status update, marked as its own: its headline, its estimate in words and its confidence, or unknown with no estimate.",
			"Under Waiting on you, it lists each question the run waits on: its id, step, ask and choices, and for an agent's question its kind, options or form fields, attachments and the operator's proposal.",
			"A failure's question also shows its error, summary and the operator's response, any fix whole. Each shows the answer command that answers it, and an agent's those that decline it or give the proposal.",
			"Once the run ended, it lists the outputs, each value whole, of its passed steps if it failed, as get_looprail_status does. --watch and the web pages get them at the end, and a --detach run keeps them.",
			"--watch follows the run until it ends: at a terminal it redraws the steps and the questions waiting, otherwise it prints a line per step change. --web and --web2 follow it on run's pages.",
			"--watch, --web and --web2 exit 0 when the run passed and 1 when it failed or its process died, and then print how to continue it. Ctrl-C stops watching, never the run.",
		}},
		{name: "answer", args: "<run folder | run id> <action> [text]", summary: "Answer a question a running run waits on", example: "looprail answer --id 1-1 a-028aac4ddb2f retry 'Run the tests first.'", details: []string{
			"Answers from another terminal a question a run waits on, with no MCP server, through the run folder, which the process running the run reads. Any front end may have started it, run --std included.",
			"The action is one of the question's choices, such as retry, skip, stop, feedback or fix. Text goes with it: a retry's or feedback's text, or the edited command or brief of a fix the operator proposed.",
			"--text alone gives a text answer. A step's agent's question also takes decline, which leaves the answer to the agent, and an answer of its kind, as looprail status shows it.",
			"An agent's text question takes --text, a confirm yes or no, a choice an option id, and a multi_choice or form --value with a JSON list of option ids or a JSON object of its fields.",
			"--value takes any kind's JSON value, with --text beside it as a note, and each --file copies a file into the run folder for the agent.",
			"With one open question --id may be left out. It waits until the run records the answer, and exits 1, changing nothing, when the run takes none, saying why; the question then still waits.",
		}},
		{name: "ask", args: "<run folder | run id> <question>", summary: "Ask a run's operator a question", example: "looprail ask a-028aac4ddb2f 'Why did the review fail?'", details: []string{
			"Puts a question to the operator of a running or ended run, through the run folder, so it needs no MCP server.",
			"While a looprail process runs the run, such as one started with run --std, its operator answers in a session of its own, beside its notes and investigations.",
			"Once the run ended, ask opens the operator on the folder and starts a session of its own, one turn at a time across processes.",
			"Either way the turn keeps the operator's budget and its writes to its own folder.",
			"Prints the answer, which is also written to operator/answers/<n>.md, and exits 1 when the run's looprail has no enabled operator or the operator gave no answer.",
		}},
		{name: "reflect", args: "<run folder | run id>", summary: "Have a run's operator look back at the run", example: "looprail reflect a-028aac4ddb2f", details: []string{
			"On a run that ended and whose folder still exists, opens its operator on the folder for one reflection.",
			"The reflection holds a table per step, what went well, what was slow or broke, the changes it proposes to the looprail and its briefs as a diff, and the fix steps worth keeping in the file.",
			"Prints it, writes it to operator/reflection.md and records operator.reflect in the run's log.",
			"It needs no git and opens no pull request. A change it proposes takes a new run, since a resume is refused once the file changed.",
			"Exits 1, starting nothing, while a process runs the run or when its looprail has no enabled operator.",
		}},
	}},
	{"Looprails", []command{
		{name: "list", summary: "List the project's and your home's looprails", example: "looprail list --global", details: []string{
			"Looks in the project's .agents/looprails, under --dir, and in your home's ~/.agents/looprails. --global lists only your home's.",
			"At a terminal, opens a table: space opens a row, / filters, f cycles the scope, s the sort, e edits the file and r reads them again. Piped, or with --json, it prints the list.",
			"Enter opens the run form in the row: the inputs, checked against their schemas, the run mode and --unattended. It shows the looprail run command it starts, and a run started detached comes back.",
			"Ctrl-O opens the overrides of one run: pin an agent's or a decision model's model, limits, an agent step's idle_limit and env, notify, --migrate and --dir. A secret env goes through a pipe.",
			"A file that does not load is listed with its errors and cannot start, and list still exits 0. A name more than one file has is marked as a clash, and starts by its path.",
			"--json gives each input of a looprail in the shape of a --std inputs field.",
		}},
		{name: "validate", args: "looprail", summary: "Check a looprail and every looprail it runs", example: "looprail validate --json .agents/looprails/checks.toml", details: []string{
			"Loads the looprail and every looprail its looprail steps run, and lists every error by field. Nothing runs. It exits 2 when a file is not valid.",
			"--set and --set-file take run's settings, for steps, @<agent> and [operator], and their errors are listed too.",
			"At a terminal, without --json, a looprail, or one it runs, of an older spec major, or loading only once moved to the current spec, is offered migrate --write's update, and checked again once updated.",
			"A valid file that sets a deprecated field gets a warning line and still exits 0. No field is deprecated in spec 1.1.2. run prints the warnings on stderr as it starts, and goes on.",
			"A warning for a file a looprail step runs starts with that file's path. With --json the warnings go to stderr.",
		}},
		{name: "render", args: "[looprail|folder]", summary: "Draw a looprail, or a folder's looprails, as one HTML page", example: "looprail render --out checks.html .agents/looprails/checks.toml", details: []string{
			"Draws a looprail, and every looprail it runs, as one HTML page that needs no network, to read it without running it: a Line view of each looprail top to bottom, each step's details, and Setup.",
			"A folder's page draws its .toml and .json looprails, not its subfolders', with an index and a chooser, and lists the files that do not load with their errors, which also go to stderr.",
			"With no argument, renders the project's .agents/looprails folder in the current directory, and fails when there is none.",
			"Writes looprail-<name>-*.html to the temp dir, prints its path and opens it with $BROWSER, or xdg-open or open. When none opens it, serves it on 127.0.0.1 until Ctrl-C.",
			"A looprail that does not load prints validate's errors on stderr and exits 2, before anything is written.",
			"At a terminal, without --raw or --out, a looprail, or one it runs, of an older spec major, or loading only once moved to the current spec, is offered migrate --write's update, and drawn once updated.",
		}},
		{name: "doctor", args: "[looprail]", summary: "Check the harnesses a looprail uses", example: "looprail doctor --json .agents/looprails/checks.toml", details: []string{
			"Validates the looprail, applies any --set, then starts every harness and model it names at once and checks the model is offered. It runs no step, and exits 1 when a line fails.",
			"With no looprail, checks the built-in providers, such as claude-agent-acp, codex-acp, grok agent stdio and goose acp. A harness not installed is no failure; one that does not start is.",
			"A line per check with its fix; --verbose adds raw errors and logs. Says if nix and nix-shell are on PATH, never failing. Fails on a ~/.looprail/config.toml that does not parse or is not private.",
			"Lists each decision-model preset with env, key_set and a note, calls no provider, and fails a decision-model step none of whose llm rows has its key set.",
			"At a terminal, without --json, a looprail, or one it runs, of an older spec major, or loading only once moved to the current spec, is offered migrate --write's update, and checked once updated.",
			"Says if a newer release is out, daily on stderr at a terminal; --json adds latest and outdated. Shows the global and project installs: current, N files outdated or missing, with the fix. Never fails.",
		}},
		{name: "migrate", args: "<looprail | folder>", summary: "Update a looprail of an older spec, and the looprails it runs", example: "looprail migrate --write .agents/looprails", details: []string{
			"With no flag it changes nothing: it prints the diff of the automatic steps of each file, and the steps left by hand with their file, line, field and the migration guide's step.",
			"A file brings the files its looprail steps run, at any depth, each once. A folder brings every .toml and .json file under it with a spec_version, skipping dot folders but .agents.",
			"--write rewrites each file in place, whole or not at all: a file git tracks is left to git to undo, and any other first gets a copy beside it, <file>.<version>.bak, which it names.",
			"--to picks the spec version to update to, the one this looprail reads by default. --json prints the plan, and what --write did, as JSON.",
			"validate, doctor and render offer the same update at a terminal, for a file that does not load because it is of an older major, or because moving it to the current spec makes it load.",
			"A file already at the target prints nothing to do, so a second --write prints only that, and exits 0.",
		}},
		{name: "spec", args: "[page]", summary: "Print the looprail file format", example: "looprail spec kinds/api", details: []string{
			"With no page, the index, which names every page; with a page, such as kinds/api, that page; with --all, every page as one document.",
			"A page that does not exist exits 2, naming the pages. --json prints the format as a JSON Schema instead.",
			"--std prints the JSON Schema of the --std protocol's lines instead, the bytes of looprail-std.schema.json: a definition per event and per reply, and event and reply, which match any of them.",
			"The MCP tool get_looprail_file_spec serves the same pages.",
		}},
	}},
	{"Setup", []command{
		{name: "install", summary: "Add the skill and MCP server to your agents", example: "looprail install --global", details: []string{
			"Registers looprail mcp for Claude Code, Codex, Grok and goose, in the project or, with --global, in your home.",
			"For Claude Code it also adds the progress hook and, when none is set, the status line to .claude/settings.json.",
			"Each file carries a looprail-install marker with its checksum, or for JSON an entry in ~/.looprail/install/manifest.json. A marked file this build no longer writes is removed.",
			"--check writes nothing: it lists the files that differ and exits 1 when the install is outdated. Every other command says so on stderr, once a day, at a terminal.",
			"--check also names a config an older build wrote that this one no longer writes, whether the install is current or not.",
			"--auto-update on has those commands update an outdated global or project install instead, and updates it now; off, the default, stops that. LOOPRAIL_UPDATE_CHECK=off or DO_NOT_TRACK=1 stops the check.",
		}},
		{name: "mcp", summary: "Serve the MCP tools on stdin and stdout", example: "looprail mcp --kind-limit agent=4", details: []string{
			"Each run is a child looprail run --std.",
			"When a newer looprail release is out, or the install is outdated, the update field of the first start_looprail or get_looprail_status answer after the session's install check finishes says so.",
			"No answer waits for the check.",
		}},
		{name: "statusline", summary: "Print the active runs for Claude Code's status line", example: "looprail statusline", details: []string{
			"Reads the JSON Claude Code passes a status line on stdin and prints one line for the project's active runs.",
			"With one, the line shows its looprail, steps done, the step running with its model and elapsed time, and its tokens; with several, each one's steps done; with none, nothing.",
			"It reads only the run folders, and on any error prints nothing and exits 0.",
			"looprail install sets it as the status line when none is set.",
		}},
		{name: "hook post-tool-use", summary: "Show a run's progress after a looprail tool call in Claude Code", example: "looprail hook post-tool-use", details: []string{
			"A Claude Code PostToolUse hook for start_looprail, get_looprail_status and provide_looprail_input.",
			"Reads the hook's JSON on stdin and prints a systemMessage with the run's state and a short line per step (status, name, elapsed time, model), or a line per active run when the call named none.",
			"For a run the call named, the message also carries the operator's latest status update, marked as its own, with its estimate in words and its confidence.",
			"On any error it prints nothing and exits 0.",
			"looprail install adds it to Claude Code's settings.",
		}},
		{name: "config", args: "[list | get <key> | set <key> <value> | unset <key> | path | edit [key]]", summary: "Show and change your own settings in ~/.looprail/config.toml", example: "looprail config set global_limits.agent 2", details: []string{
			"list, the default, prints every setting with its value and its source: file, default, env NAME, flag, legacy <path> or forced <switch>. --json prints them as JSON, and so does get.",
			"get prints a value alone; --verbose adds its source, the file's value, its default and the order. set checks the value as its flag does and changes only that key's line; unset removes it.",
			"path [--resolved] prints the file, and the file a link leads to. edit [key] opens the settings at a terminal: enter changes a value, u unsets it, / filters, e opens $EDITOR, q quits.",
			"The order of every setting is flag, then environment variable, then the file, then the default. Telemetry is off when any source says off, and --kind-limit merges over [global_limits] kind by kind.",
			"The file must be yours alone (mode 0600), or owned by root and writable by nobody else, which is read and never written. Any other file, or one that does not parse, stops the command with exit 2.",
			"The first command that loads settings moves ~/.looprail/telemetry/config.json's off and ~/.looprail/notify/config.json into it, once, and says so on stderr.",
		}},
		{name: "completion", args: "<bash|zsh|fish>", summary: "Print a shell completion script for looprail", example: "looprail completion bash", details: []string{
			"Prints the script that completes looprail's commands, the config actions, the setting keys after config get, set, unset and edit, and true or false after config set of a boolean.",
			"The script asks looprail for the keys each time, so a new setting completes with no new script. Source it, as source <(looprail completion bash), or install it where your shell reads completions.",
		}},
		{name: "telemetry", args: "<off|on|status|show>", summary: "Turn anonymous usage data off or on, or see what it sends", example: "looprail telemetry status", details: []string{
			"off writes telemetry.enabled = false to ~/.looprail/config.toml until on turns it back on, and each prints the resulting state.",
			"on says when another switch, such as a dev build, LOOPRAIL_TELEMETRY=off or DO_NOT_TRACK=1, still keeps it off.",
			"status prints whether it is on, which switch decided that, the install's ID and the config file.",
			"show prints the queued events exactly as they would be sent.",
		}},
		{name: "notify", args: "<on [events] | off | detail on|off | command set <command> | command clear | command show | status | test>", summary: "Turn notifications off or on, set the notify command, or see where they go", example: "looprail notify on needs-input,error", details: []string{
			"A run notifies when it needs a person, fails or ends: the desktop, on Linux over the freedesktop notification server, and the notify command when one is set. It is on by default.",
			"on writes notify.enabled to ~/.looprail/config.toml, with notify.events when a list names them, and off turns them off. detail on or off sets notify.detail, a question's or an error's first line.",
			"command set writes notify.command, which every run runs with sh -c per notification, the event as JSON on stdin; command clear removes it, and command show [--json] prints it and its source.",
			"They write the config file as looprail config set does, and stop with exit 2 on a file others can read or write, or a managed one.",
			"status [--json] prints whether they are on and which switch decided, the events, detail, the notification server and the command's source; test sends a sample, and runs the command once.",
			"run --notify, --no-notify and --notify-command, LOOPRAIL_NOTIFY and LOOPRAIL_NOTIFY_COMMAND win over the file.",
		}},
		{name: "version", summary: "Print the version", example: "looprail version", details: []string{
			"Prints the version and the spec version this binary reads, as 2026.12.2+e67c989 (spec 1.1.2).",
			"A release's version is YYYY.M.D+<short commit>, from the commit's UTC date with no leading zeros, and any other Nix build's YYYY.M.D-dev+<short commit>.",
			"An uncommitted tree's version ends in -dirty, and a plain go build prints dev. The static and live HTML pages show the version at the top right.",
			"--check asks GitHub at once for the latest release: exit 0 when this build is current or no release build, 1 when a newer release is out, and 2 when it could not ask.",
			"run at a terminal or with --web or --web2, doctor, install and mcp ask GitHub in the background when the cache is stale; LOOPRAIL_UPDATE_CHECK=off, DO_NOT_TRACK=1 or update.check = false stops that.",
			"The cache is stale a day after an answer, an hour after a failure or timeout, and a minute after a check its process left. --check still asks.",
		}},
	}},
}

func findCommand(name string) (command, bool) {
	for _, g := range commandGroups {
		for _, c := range g.commands {
			if c.name == name {
				return c, true
			}
		}
	}
	return command{}, false
}

type helpStyles struct {
	title, heading, name, faint, wrap lipgloss.Style
}

func stylesFor(w io.Writer) helpStyles {
	r := lipgloss.NewRenderer(w)
	return helpStyles{
		title:   r.NewStyle().Bold(true),
		heading: r.NewStyle().Bold(true).Foreground(lipgloss.Color("3")),
		name:    r.NewStyle().Foreground(lipgloss.Color("6")),
		faint:   r.NewStyle().Faint(true),
		wrap:    r.NewStyle().Width(76),
	}
}

func printUsage(w io.Writer) {
	s := stylesFor(w)
	var b strings.Builder
	fmt.Fprintf(&b, "%s runs looprail files.\n\n", s.title.Render("looprail"))
	fmt.Fprintf(&b, "%s looprail %s %s\n", s.heading.Render("Usage:"), s.name.Render("<command>"), s.faint.Render("[flags] [args]"))
	width := 0
	for _, g := range commandGroups {
		for _, c := range g.commands {
			width = max(width, len(c.name))
		}
	}
	for _, g := range commandGroups {
		fmt.Fprintf(&b, "\n%s\n", s.heading.Render(g.title))
		for _, c := range g.commands {
			fmt.Fprintf(&b, "  %s  %s\n", s.name.Render(pad(c.name, width)), c.summary)
		}
	}
	fmt.Fprintf(&b, "\nRun %s for a command's flags, and %s for every command as JSON.\n", s.name.Render("looprail help <command>"), s.name.Render("looprail help --json"))
	io.WriteString(w, b.String())
}

// newFlags makes a command's flag set. The flag package calls Usage both for
// --help and after it prints a parse error, so the output notes whether an
// error came first: then the error gets one line pointing at the help
// rather than all of it.
func newFlags(name string, out io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	o := &flagOutput{w: out}
	fs.SetOutput(o)
	fs.Usage = func() {
		if sink, ok := out.(*flagSink); ok {
			sink.fs = fs
			return
		}
		if o.failed {
			fmt.Fprintf(out, "Run looprail help %s for its flags.\n", name)
			return
		}
		printCommandHelp(out, name, fs)
	}
	return fs
}

type flagOutput struct {
	w      io.Writer
	failed bool
}

func (o *flagOutput) Write(p []byte) (int, error) {
	o.failed = true
	if _, err := fmt.Fprintf(o.w, "looprail: %s", p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func printCommandHelp(w io.Writer, name string, fs *flag.FlagSet) {
	c, _ := findCommand(name)
	s := stylesFor(w)
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", s.title.Render("looprail "+c.name), c.summary)
	for _, d := range c.details {
		fmt.Fprintf(&b, "\n%s\n", wrap(s, d))
	}
	fmt.Fprintf(&b, "\n%s %s\n", s.heading.Render("Usage:"), usageLine(c, fs != nil && hasFlags(fs), s.faint))
	if c.example != "" {
		fmt.Fprintf(&b, "%s %s\n", s.heading.Render("Example:"), c.example)
	}
	if fs != nil && hasFlags(fs) {
		fmt.Fprintf(&b, "\n%s\n", s.heading.Render("Flags"))
		writeFlags(&b, s, fs)
	}
	io.WriteString(w, b.String())
}

// usageLine is c's usage, with faint drawing the [flags] it has when
// flags is set.
func usageLine(c command, flags bool, faint lipgloss.Style) string {
	line := "looprail " + c.name
	if flags {
		line += " " + faint.Render("[flags]")
	}
	if c.args != "" {
		line += " " + c.args
	}
	return line
}

func hasFlags(fs *flag.FlagSet) bool {
	n := 0
	fs.VisitAll(func(*flag.Flag) { n++ })
	return n > 0
}

// writeFlags lists fs's flags.
func writeFlags(b *strings.Builder, s helpStyles, fs *flag.FlagSet) {
	type row struct{ flag, value, text string }
	var rows []row
	width := 0
	fs.VisitAll(func(f *flag.Flag) {
		value, text := flagUsage(f)
		if f.DefValue != "" && f.DefValue != "false" {
			text += s.faint.Render(" (default " + f.DefValue + ")")
		}
		r := row{"--" + f.Name, value, text}
		if optionalValue(f) {
			// The value goes after an = in the flag, never as the next
			// argument.
			r.flag += "[=" + value + "]"
			r.value = ""
		}
		width = max(width, len(r.flag)+1+len(r.value))
		rows = append(rows, r)
	})
	for _, r := range rows {
		gap := strings.Repeat(" ", width-len(r.flag)-len(r.value))
		fmt.Fprintf(b, "  %s %s%s  %s\n", s.name.Render(r.flag), s.faint.Render(r.value), gap, r.text)
	}
}

// flagUsage is the name of f's value and the text of its usage. A usage
// that starts with a `value` names the value and is left out of the text.
func flagUsage(f *flag.Flag) (value, text string) {
	value, text = flag.UnquoteUsage(f)
	if rest, ok := strings.CutPrefix(f.Usage, "`"); ok {
		value, text, _ = strings.Cut(rest, "`")
		text = strings.TrimSpace(text)
	}
	return value, text
}

// wrap fits text to the help's width. lipgloss pads every line to it, and
// a pasted help should not carry the spaces.
func wrap(s helpStyles, text string) string {
	lines := strings.Split(s.wrap.Render(text), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}

func pad(s string, width int) string {
	return s + strings.Repeat(" ", width-len(s))
}

// helpCmd prints the overview, or the help of the command args name. With
// --json anywhere in args, it prints them as JSON instead.
func helpCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if rest, asJSON := cutJSONFlag(args); asJSON {
		return helpJSON(ctx, rest, stdout)
	}
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}
	name := strings.Join(args, " ")
	if _, ok := findCommand(name); !ok {
		fmt.Fprintf(stderr, "looprail: %q is not a command\n\n", name)
		printUsage(stderr)
		return 2
	}
	// help itself is the command telemetry records, not the one it shows.
	dispatch(ctx, processEnviron(), append(args, "--help"), nil, io.Discard, stdout, &telemetry.CommandEvent{})
	return 0
}
