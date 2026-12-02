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

type command struct {
	name, args, summary, about string
}

type commandGroup struct {
	title    string
	commands []command
}

var commandGroups = []commandGroup{
	{"Run", []command{
		{"run", "[looprail] [inputs-json]", "Run a looprail",
			"The looprail is a file path or a bare name, such as checks, found in the project's or your home's looprails folder; when both have it, run asks which, and --std fails. With no mode flag, at a terminal, run asks how to follow the run: 1 on the web page, as with --web, which Enter alone picks, 2 in the terminal UI, as with --tui, or 3 detached, as with --detach; anything else, end of input or Ctrl-C exits 2 and starts nothing. With CI set, or when stdin or stdout is not a terminal, it asks nothing and opens the terminal UI. --web, --tui, --std and --detach each pick the mode without asking, and a call passes at most one. --tui opens a terminal UI, which closes once the run is over and prints how it ended. With --std, events go to stdout and answers come from stdin, one JSON object per line, and the looprail comes from stdin when no file is given. With --web, serves the run on 127.0.0.1 (--addr picks the address or port) and opens it in the browser: render's page of the looprail, with each step's progress as it happens and a form for whatever the run asks. It needs no terminal, and exits when the run ends. A new run in --web or the terminal UI first shows its inputs, the models of its agents and its limits, filled in as they resolve, and starts only when a person confirms them, once any are edited; --yes skips that, for a script, and a cancel there exits 130 before any step. A run that continues from a checkpoint, --std and --detach never ask. Every mode runs it in a background process of its own. At a terminal, q or Ctrl-C in the terminal UI asks on its screen whether the run keeps going, and Ctrl-C with --std asks Should the run keep going? [y/N], where only y or yes keeps it; a run kept prints the status command that follows it again. In the terminal UI, what the run asks takes the keys in a box, Enter confirms, Tab cycles the views, ? lists every key and Ctrl-P every action. With --detach, starts the run in the background, prints its run id and returns, and the run goes on until it ends; it takes every other flag of run, and shows nothing. With --unattended, in any mode, nobody watches the run, as in CI or cron, and it asks nobody: a failed step that would ask a person stops the run with its failure, a human step stops it, and an agent's ask_human question stops it at that step, while a step with failover = \"agent\" is still handed to its agent. Inputs it was not given, and a checkpoint with neither --continue nor --fresh, exit 2 rather than ask, and nothing asks for a confirmation. looprail status then names the step that asked, shows its question whole, and gives the command that continues the run with a person to ask. It holds for this invocation only, and the command a run prints to continue it never carries it. A looprail of an older spec major, or one it runs, gets the offer to update it before any step with --web, in the terminal UI, or at the prompt with no mode flag. With --std it gets the offer as a migrate event only with --offer-migrate, for a program that has a person to answer it, and otherwise fails, as --detach, --yes and --unattended do; --migrate updates the files without asking."},
		{"runs", "", "List the project's runs, and at a terminal act on one",
			"At a terminal, opens the runs, newest first, with how many there are in the title: ↑/↓ (or k/j) move, enter opens a run and q, Esc or Ctrl-C quits. / searches forward and ? backward as you type, Enter keeps the match and Esc goes back; n and N go to the next and previous match, wrapping around the list. A search looks in each run's id, looprail, file, state and full input values, ignoring case unless it has an uppercase letter. f cycles the state filter (all, unfinished, passed, failed, resumable), s the sort (started, looprail, state, run) and S flips its direction. u rereads the runs, keeping the filter, sort, selection and search. The table shows each input on its own line, its value cut to 100 characters. A run's page shows its file, project, state, steps, inputs, checkpoint and whether a looprail process is running it, with the actions (r)esume, (d)elete, (w)atch, (s)top and (c)ancel, picked by letter or with the arrows and enter. Resume continues the run as looprail runs resume does, once it is not live. Delete asks y/n and removes the run's folder, never a live run's. Watch follows a live run as status --watch does, or prints a finished run's status. Stop asks a live run to stop as Ctrl-C would, keeping its checkpoint. Cancel goes back to the list. An action the run does not allow is dimmed, with a line saying why. Otherwise, or with --json, prints the runs table or JSON. Run looprail runs resume to continue one."},
		{"runs resume", "[--web | --tui | --std | --detach] [run]", "Continue a run from its checkpoint",
			"Picks the run by name or prefix or, at a terminal, from the runs table, which / and ? search as the runs list does. Then, with no mode flag, asks how to follow it as run does; --web, --tui, --std and --detach go to run as they are, and so does --unattended, for this resume only."},
		{"status", "[--watch | --web] [run folder | run id]", "Show a run's state, or follow it live",
			"A run id is one looprail runs lists, under --project. Under each step it prints the operator's note on it, and after the steps, under Waiting on you, each question the run waits on: its id, step, ask and choices, a step's agent's question's kind, options or form fields, attachments and the operator's proposal, the failure's error and summary, the operator's response with the whole command or brief of a fix it proposes, and the looprail answer command that answers it, and for an agent's question the one that declines it and the one that gives the proposal. --watch rereads the run every second until it ends: at a terminal it redraws the steps table and the questions waiting for an answer, otherwise it prints a line per step status change. --web follows it instead on run --web's page, where you can inspect questions and pause, resume or kill an active run. Answer questions where the run started. Each exits 0 when the run passed and 1 when it failed or its process died, and then prints how to continue it. Ctrl-C stops watching, never the run."},
		{"answer", "<run folder | run id> <action> [text]", "Answer a question a running run waits on",
			"Answers from another terminal a question a looprail process runs, such as one started with run --std, with no MCP server: through the run folder, which the process running the run reads. The action is one of the question's choices, such as retry, skip, stop, feedback or fix, and text goes with it: a retry's or feedback's text, or the edited command or brief of the fix the operator proposed. --text alone gives a text answer. A step's agent's question, which looprail status shows with its kind, its options and the operator's proposal, also takes the action decline, which leaves the answer to the agent: answer a text question with --text, a confirm question with yes or no, a choice question with an option id, and a multi_choice or form question with --value and a JSON list of option ids or a JSON object of its fields; --value takes any kind's JSON value, --text beside it is a note, and each --file copies a file into the run folder for the agent. With one open question --id may be left out. It waits until the run records the answer, and exits 1, changing nothing, when no process runs the run, nothing waits, the id is not open, the question does not offer the action, or the run refuses the value, saying why; the question then still waits."},
		{"ask", "<run folder | run id> <question>", "Ask a run's operator a question",
			"Puts a question to the operator of a running or ended run, through the run folder, so it needs no MCP server. While a looprail process runs the run, such as one started with run --std, its operator answers in a session of its own, beside its notes and investigations; once the run ended, ask opens the operator on the folder and starts a session of its own, one turn at a time across processes. Either way the turn keeps the operator's budget and its writes to its own folder. Prints the answer, which is also written to operator/answers/<n>.md, and exits 1 when the run's looprail has no enabled operator or the operator gave no answer."},
		{"reflect", "<run folder | run id>", "Have a run's operator look back at the run",
			"On a run that ended and whose folder still exists, opens its operator on the folder for one reflection: a table per step, what went well, what was slow or broke, the changes it proposes to the looprail and its briefs as a diff, and the fix steps worth keeping in the file. Prints it, writes it to operator/reflection.md and records operator.reflect in the run's log. It needs no git and opens no pull request, and a change it proposes takes a new run, since a resume is refused once the file changed. Exits 1, starting nothing, while a process runs the run or when its looprail has no enabled operator."},
	}},
	{"Looprails", []command{
		{"list", "", "List the project's and your home's looprails", "Looks in .agents/looprails."},
		{"validate", "looprail", "Check a looprail and every looprail it runs",
			"Names the field for each error, and exits 2 when the looprail is not valid. --set takes run's settings, @<agent> ones included, and checks them against the looprail. At a terminal, without --json, a looprail of an older spec major, or one it runs, gets the offer to update it, as looprail migrate --write does, and is checked again once updated."},
		{"render", "[looprail|folder]", "Draw a looprail, or a folder's looprails, as one HTML page", "The page has a Line view that draws each looprail top to bottom, with a shape for each step and links for its retry paths. Open a step for details or switch to Setup to see the agents, models and limits. A folder page lists its .toml and .json looprails in a chooser and shows errors for files that could not load. With no argument, renders the project's .agents/looprails folder in the current directory, and fails when there is none. Writes the page to the temp dir and opens it with $BROWSER, or xdg-open or open; when no browser opens, serves it on 127.0.0.1 until Ctrl-C. --raw prints it to stdout and --out writes it to a file, and neither opens anything. At a terminal, without --raw or --out, a looprail of an older spec major, or one it runs, gets the offer to update it, as looprail migrate --write does, and is drawn once updated."},
		{"doctor", "[looprail]", "Check the harnesses a looprail uses",
			"Starts each harness and applies its model. With no looprail, reports the harnesses on PATH. Also says whether nix and nix-shell are on PATH, which never fails it. At a terminal, without --json, a looprail of an older spec major, or one it runs, gets the offer to update it, as looprail migrate --write does, and is checked once updated."},
		{"migrate", "<looprail | folder>", "Update a looprail of an older spec, and the looprails it runs",
			"With no flag it changes nothing: it prints the diff of the automatic steps of each file, and the steps left by hand with their file, line and the migration guide's step. A folder brings every looprail file under it, and a file the files its looprail steps run. --write rewrites each file in place, whole or not at all: a file git tracks is left to git to undo, and any other first gets a copy beside it, <file>.<version>.bak, which it names. --to picks the spec version to update to, the one this looprail reads by default. --json prints the plan, and what --write did, as JSON. validate, doctor and render offer the same update at a terminal, for a file that does not load because it is of an older major."},
		{"spec", "[page]", "Print the looprail file format", "With no page, the index, which names every page; with a page, such as kinds/api, that page; with --all, every page as one document. A page that does not exist exits 2, naming the pages. --json prints the format as a JSON Schema instead."},
	}},
	{"Setup", []command{
		{"install", "", "Add the skill and MCP server to your agents",
			"Registers looprail mcp for Claude Code, Codex, Grok, goose and pi, in the project or, with --global, in your home. For Claude Code it also adds the progress hook and, when none is set, the status line to .claude/settings.json."},
		{"mcp", "", "Serve the MCP tools on stdin and stdout", "Each run is a child looprail run --std."},
		{"statusline", "", "Print the active runs for Claude Code's status line",
			"Reads the JSON Claude Code passes a status line on stdin and prints one line for the project's active runs: with one, its looprail, steps done, the step running with its model and elapsed time, and its tokens; with several, each one's steps done; with none, nothing. It reads only the run folders, and on any error prints nothing and exits 0. looprail install sets it as the status line when none is set."},
		{"hook post-tool-use", "", "Show a run's progress after a looprail tool call in Claude Code",
			"A Claude Code PostToolUse hook for start_looprail, get_looprail_status and provide_looprail_input. Reads the hook's JSON on stdin and prints a systemMessage with the run's state and a short line per step (status, name, elapsed time, model), or a line per active run when the call named none. On any error it prints nothing and exits 0. looprail install adds it to Claude Code's settings."},
		{"telemetry", "<off|on|status|show>", "Turn anonymous usage data off or on, or see what it sends",
			"off turns telemetry off in ~/.looprail/telemetry/config.json until on turns it back on; each prints the resulting state, and on says when another switch, such as a dev build, LOOPRAIL_TELEMETRY=off or DO_NOT_TRACK=1, still keeps it off. status prints whether it is on, which switch decided that, and the install's ID. show prints the queued events exactly as they would be sent."},
		{"notify", "<on [events] | off | detail on|off | status | test>", "Turn desktop notifications off or on, or see where they go",
			"A run notifies the desktop when it needs a person, fails or ends, on Linux over the freedesktop notification server, and on by default. on turns them on in ~/.looprail/notify/config.json, with the events a list names (event keys, the groups needs-input, error and done, default, all and -key), or the default ones; off turns them off. detail on adds the first line of a question or an error to each notification, and detail off takes it away again. status prints whether they are on, which switch decided that (default, config, LOOPRAIL_NOTIFY or test_binary), the events, detail, and the notification server found; --json prints it as JSON. test sends one sample notification, or says why it could not. run --notify and --no-notify, and LOOPRAIL_NOTIFY, win over the file."},
		{"version", "", "Print the version", ""},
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
	if c.about != "" {
		fmt.Fprintf(&b, "\n%s\n", wrap(s, c.about))
	}
	fmt.Fprintf(&b, "\n%s %s\n", s.heading.Render("Usage:"), usageLine(c, fs != nil && hasFlags(fs), s.faint))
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
	if name == "version" {
		printCommandHelp(stdout, name, nil)
		return 0
	}
	// help itself is the command telemetry records, not the one it shows.
	dispatch(ctx, append(args, "--help"), nil, io.Discard, stdout, &telemetry.CommandEvent{})
	return 0
}
