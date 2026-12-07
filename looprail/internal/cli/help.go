package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
)

func init() {
	register(&node{
		name: "help", group: "Setup", position: 100, usage: "[command]",
		summary: "Print the overview, or a command's help",
		example: "looprail help runs resume",
		details: []string{
			"With no command, prints the overview: every command by group, with what it does. With one, such as runs resume, prints its help, as looprail <command> --help does.",
			"A command's help says what it does, its usage, an example, its commands, its arguments, its flags and its exit codes.",
			"--json prints every command, or the one named, as JSON: its arguments, its flags with the flags each conflicts with or needs, its exit codes and the schema of its own --json output.",
		},
		arguments: []argument{{name: "command", variadic: true, complete: completeNone, about: "The command whose help to print, its words as typed, such as runs resume. The overview when left out."}},
		exits: []exitCode{
			{0, "Printed."},
			{1, "With --json, a command's --json output could not be described."},
			{2, "No such command."},
		},
		output: outputOf[HelpDoc],
		flags:  func(fs *flag.FlagSet) { helpFlags(fs) },
		run:    helpCmd,
	})
}

// helpOut is the Out help draws on w, under the environment getenv reads.
func helpOut(w io.Writer, getenv func(string) string) *ui.Out { return ui.New(w, getenv) }

// printUsage prints the overview: every command, by group. Its callers
// have no environ to hand, so it draws under the process's.
func printUsage(w io.Writer) { drawOverview(helpOut(w, os.Getenv)) }

// drawOverview draws the overview on o.
func drawOverview(o *ui.Out) {
	o.Title("", "runs looprail files")
	o.Line("")
	o.Heading("Usage")
	o.Line("  " + o.Command("looprail <command>") + " " + o.Faint("[flags] [args]"))
	cmds := listedCommands()
	width := 0
	for _, c := range cmds {
		width = max(width, len(c.path))
	}
	group := ""
	var rows []ui.KV
	flush := func() {
		if len(rows) > 0 {
			o.Line("")
			o.Heading(group)
			o.Terms(rows...)
		}
		rows = nil
	}
	for _, c := range cmds {
		if g := c.groupName(); g != group {
			flush()
			group = g
		}
		// Padded to the widest path, so every group's summaries line up.
		key := o.Command(c.path) + strings.Repeat(" ", width-len(c.path))
		rows = append(rows, ui.KV{Key: key, Value: c.summary})
	}
	flush()
	o.Line("")
	o.Text(0, "Run `looprail help <command>` for a command's help, and `looprail help --json` for every command as JSON.")
}

// newFlags makes the flag set of the command path names, on which its run
// function registers its node's flags. The flag package calls Usage both
// for --help and after it prints a parse error, so the output notes whether
// an error came first: then the error gets one line pointing at the help
// rather than all of it. Dispatch prints the help for --help before the
// command runs, so Usage prints it only for a --help dispatch did not see.
func newFlags(path string, out io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(path, flag.ContinueOnError)
	o := &flagOutput{o: helpOut(out, os.Getenv)}
	fs.SetOutput(o)
	fs.Usage = func() {
		if o.failed {
			o.o.Text(0, fmt.Sprintf("Run `looprail help %s` for its flags.", path))
			return
		}
		if n := commandNode(path); n != nil {
			drawCommandHelp(o.o, n)
		}
	}
	return fs
}

// flagOutput is where the flag package writes a parse error, which it
// draws as an error.
type flagOutput struct {
	o      *ui.Out
	failed bool
}

func (o *flagOutput) Write(p []byte) (int, error) {
	o.failed = true
	o.o.Error(string(p))
	return len(p), nil
}

// printCommandHelp prints n's help, which help <command> and <command>
// --help both print. Its callers have no environ to hand, so it draws
// under the process's.
func printCommandHelp(w io.Writer, n *node) { drawCommandHelp(helpOut(w, os.Getenv), n) }

// drawCommandHelp draws n's help on o: its title and summary, its details,
// its usage, its example, its commands, its arguments, its flags and its
// exit codes.
func drawCommandHelp(o *ui.Out, n *node) {
	if ui.Width("looprail "+n.path+" - "+n.summary) <= o.Width {
		o.Title(n.path, n.summary)
	} else {
		o.Title(n.path, "")
		o.Text(0, n.summary)
	}
	for _, d := range n.details {
		o.Line("")
		o.Text(0, d)
	}
	section := func(title string) {
		o.Line("")
		o.Heading(title)
	}
	section("Usage")
	drawWords(o, usageWords(o, n))
	if n.example != "" {
		section("Example")
		var words []string
		for _, w := range strings.Split(n.example, " ") {
			words = append(words, o.Command(w))
		}
		drawWords(o, words)
	}
	var children []ui.KV
	for _, c := range n.children {
		if !c.hidden || n.hidden {
			children = append(children, ui.KV{Key: o.Command(c.path), Value: c.summary})
		}
	}
	if len(children) > 0 {
		section("Commands")
		o.Terms(children...)
	}
	if len(n.arguments) > 0 {
		section("Arguments")
		o.Terms(argumentRows(o, n.arguments)...)
	}
	if fs := n.flagSet(); fs != nil {
		section("Flags")
		o.Terms(flagRows(o, fs)...)
	}
	if len(n.exits) > 0 {
		section("Exit codes")
		var rows []ui.KV
		for _, e := range n.exits {
			rows = append(rows, ui.KV{Key: strconv.Itoa(e.code), Value: e.meaning})
		}
		o.Terms(rows...)
	}
}

// drawWords writes words, each drawn as given, indented two spaces and
// wrapped to o's width between words, the lines after the first indented
// two more.
func drawWords(o *ui.Out, words []string) {
	line := strings.Join(words, " ")
	if ui.Width(line) <= o.Width-2 {
		o.Line("  " + line)
		return
	}
	for i, l := range ui.Wrap(line, o.Width-4) {
		if i > 0 {
			l = "  " + l
		}
		o.Line("  " + l)
	}
}

// usageWords are the words of n's usage line, each drawn: the command and
// the flags a person types as commands, [flags] and the values faint.
func usageWords(o *ui.Out, n *node) []string {
	var words []string
	for _, w := range strings.Fields("looprail " + n.path) {
		words = append(words, o.Command(w))
	}
	flags, args := usageParts(n)
	if flags {
		words = append(words, o.Faint("[flags]"))
	}
	for _, w := range strings.Split(args, " ") {
		if strings.HasPrefix(strings.TrimLeft(w, "[<("), "-") {
			words = append(words, o.Command(w))
		} else if w != "" {
			words = append(words, o.Faint(w))
		}
	}
	return words
}

// usageParts says whether n's usage shows [flags], and the arguments it
// shows after them. A node that only holds its children names them.
func usageParts(n *node) (flags bool, args string) {
	args = n.usage
	if args == "" && n.run == nil && len(n.children) > 0 {
		var names []string
		for _, c := range n.children {
			names = append(names, c.name)
		}
		args = strings.Join(names, " | ")
	}
	return n.flagSet() != nil, args
}

// usageLine is n's usage, as usage errors and help --json give it.
func usageLine(n *node) string {
	line := "looprail " + n.path
	flags, args := usageParts(n)
	if flags {
		line += " [flags]"
	}
	if args != "" {
		line += " " + args
	}
	return line
}

// usageError prints the usage line of the command path names, as
// looprail: usage: <line>, and is the exit code of a wrong invocation.
func usageError(stderr io.Writer, path string) int {
	if n := commandNode(path); n != nil {
		helpOut(stderr, os.Getenv).Usage(usageLine(n))
	}
	return 2
}

func hasFlags(fs *flag.FlagSet) bool {
	n := 0
	fs.VisitAll(func(*flag.Flag) { n++ })
	return n > 0
}

// wantsHelp says whether args, the arguments after n's path, ask for its
// help: --help, -h or -help where n's flags would take a flag.
func wantsHelp(n *node, args []string) bool {
	if n.rawArgs {
		return false
	}
	fs := flag.NewFlagSet(n.path, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	if n.flags != nil {
		n.flags(fs)
	}
	if fs.Lookup(setName) != nil {
		if paired, err := pairSets(args); err == nil {
			args = paired
		}
	}
	_, err := scanFlags(fs, args)
	return errors.Is(err, flag.ErrHelp)
}

// isHelpFlag says whether arg asks for help.
func isHelpFlag(arg string) bool {
	return arg == "-h" || arg == "-help" || arg == "--help"
}

// argumentRows are the help's rows of args: each name, faint, whether it is
// required, and what it is, with the values it takes.
func argumentRows(o *ui.Out, args []argument) []ui.KV {
	name := func(a argument) string {
		if a.variadic {
			return a.name + "..."
		}
		return a.name
	}
	width := 0
	for _, a := range args {
		width = max(width, len(name(a)))
	}
	var rows []ui.KV
	for _, a := range args {
		need := "optional"
		if a.required {
			need = "required"
		}
		text := a.about
		if len(a.choices) > 0 {
			var choices []string
			for i, c := range a.choices {
				if i < len(a.choices)-1 {
					c += ","
				}
				choices = append(choices, o.Command(c))
			}
			text = strings.TrimSpace(text + " One of " + strings.Join(choices, " ") + ".")
		}
		key := o.Faint(name(a)) + strings.Repeat(" ", width-len(name(a))) + "  " + need
		rows = append(rows, ui.KV{Key: key, Value: text})
	}
	return rows
}

// flagRows are the help's rows of fs's flags: each flag, as a command, with
// its value's name and its default faint.
func flagRows(o *ui.Out, fs *flag.FlagSet) []ui.KV {
	var rows []ui.KV
	fs.VisitAll(func(f *flag.Flag) {
		value, text := flagUsage(f)
		if f.DefValue != "" && f.DefValue != "false" {
			text += " " + faintWords(o, "(default "+f.DefValue+")")
		}
		key := o.Command("--" + f.Name)
		switch {
		case optionalValue(f):
			// The value goes after an = in the flag, never as the next
			// argument.
			key += o.Faint("[=" + value + "]")
		case value != "":
			key += " " + faintWords(o, value)
		}
		rows = append(rows, ui.KV{Key: key, Value: strings.TrimSpace(text)})
	})
	return rows
}

// faintWords draws each word of s faint, so a line broken between them
// carries no style into the next.
func faintWords(o *ui.Out, s string) string {
	words := strings.Split(s, " ")
	for i, w := range words {
		words[i] = o.Faint(w)
	}
	return strings.Join(words, " ")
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

// helpTarget is the node args names whole, nil for none.
func helpTarget(args []string) *node {
	n, depth, _ := lookup(args)
	if n == nil || depth < len(args) {
		return nil
	}
	return n
}

// helpFlags registers the flags of help on fs.
func helpFlags(fs *flag.FlagSet) (asJSON *bool) {
	return fs.Bool("json", false, "print every command, or the one named, as JSON")
}

// helpCmd prints the overview, or the help of the command its arguments
// name. With --json, it prints them as JSON instead.
func helpCmd(c *call) int {
	fs := newFlags("help", c.stderr)
	asJSON := helpFlags(fs)
	args, err := parseFlags(fs, c.args)
	if err != nil {
		return 2
	}
	if *asJSON {
		return helpJSON(args, c.stdout)
	}
	if len(args) == 0 {
		drawOverview(helpOut(c.stdout, c.env.get))
		return 0
	}
	n := helpTarget(args)
	if n == nil {
		o := helpOut(c.stderr, c.env.get)
		o.Error(fmt.Sprintf("%q is not a command", strings.Join(args, " ")))
		o.Line("")
		drawOverview(o)
		return 2
	}
	drawCommandHelp(helpOut(c.stdout, c.env.get), n)
	return 0
}
