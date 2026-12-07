package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func init() {
	register(&node{
		name: "help", group: "Setup", position: 100, usage: "[command]",
		summary: "Print the overview, or a command's help",
		example: "looprail help runs resume",
		details: []string{
			"With no command, prints the overview: every command by group, with what it does. With one, such as runs resume, prints its help, as looprail <command> --help does.",
			"A command's help says what it does, its usage, an example and its flags.",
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

// printUsage prints the overview: every command, by group.
func printUsage(w io.Writer) {
	s := stylesFor(w)
	var b strings.Builder
	fmt.Fprintf(&b, "%s runs looprail files.\n\n", s.title.Render("looprail"))
	fmt.Fprintf(&b, "%s looprail %s %s\n", s.heading.Render("Usage:"), s.name.Render("<command>"), s.faint.Render("[flags] [args]"))
	cmds := listedCommands()
	width := 0
	for _, c := range cmds {
		width = max(width, len(c.path))
	}
	group := ""
	for _, c := range cmds {
		if g := c.groupName(); g != group {
			group = g
			fmt.Fprintf(&b, "\n%s\n", s.heading.Render(group))
		}
		fmt.Fprintf(&b, "  %s  %s\n", s.name.Render(pad(c.path, width)), c.summary)
	}
	fmt.Fprintf(&b, "\nRun %s for a command's flags, and %s for every command as JSON.\n", s.name.Render("looprail help <command>"), s.name.Render("looprail help --json"))
	io.WriteString(w, b.String())
}

// newFlags makes the flag set of the command path names, on which its run
// function registers its node's flags. The flag package calls Usage both
// for --help and after it prints a parse error, so the output notes whether
// an error came first: then the error gets one line pointing at the help
// rather than all of it. Dispatch prints the help for --help before the
// command runs, so Usage prints it only for a --help dispatch did not see.
func newFlags(path string, out io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(path, flag.ContinueOnError)
	o := &flagOutput{w: out}
	fs.SetOutput(o)
	fs.Usage = func() {
		if o.failed {
			fmt.Fprintf(out, "Run looprail help %s for its flags.\n", path)
			return
		}
		if n := commandNode(path); n != nil {
			printCommandHelp(out, n)
		}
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

// printCommandHelp prints n's help, which help <command> and <command>
// --help both print.
func printCommandHelp(w io.Writer, n *node) {
	fs := n.flagSet()
	s := stylesFor(w)
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", s.title.Render("looprail "+n.path), n.summary)
	for _, d := range n.details {
		fmt.Fprintf(&b, "\n%s\n", wrap(s, d))
	}
	fmt.Fprintf(&b, "\n%s %s\n", s.heading.Render("Usage:"), usageLine(n, s.faint))
	if n.example != "" {
		fmt.Fprintf(&b, "%s %s\n", s.heading.Render("Example:"), n.example)
	}
	if fs != nil {
		fmt.Fprintf(&b, "\n%s\n", s.heading.Render("Flags"))
		writeFlags(&b, s, fs)
	}
	io.WriteString(w, b.String())
}

// usageLine is n's usage, with faint drawing the [flags] it has. A node
// that only holds its children names them.
func usageLine(n *node, faint lipgloss.Style) string {
	line := "looprail " + n.path
	if n.flagSet() != nil {
		line += " " + faint.Render("[flags]")
	}
	args := n.usage
	if args == "" && n.run == nil && len(n.children) > 0 {
		var names []string
		for _, c := range n.children {
			names = append(names, c.name)
		}
		args = strings.Join(names, " | ")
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
		fmt.Fprintf(stderr, "looprail: usage: %s\n", usageLine(n, lipgloss.NewStyle()))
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
		printUsage(c.stdout)
		return 0
	}
	n := helpTarget(args)
	if n == nil {
		fmt.Fprintf(c.stderr, "looprail: %q is not a command\n\n", strings.Join(args, " "))
		printUsage(c.stderr)
		return 2
	}
	printCommandHelp(c.stdout, n)
	return 0
}
