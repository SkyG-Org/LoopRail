package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

func init() {
	register(&node{
		name: "list", group: "Looprails", position: 10,
		summary: "List the project's and your home's looprails", example: "looprail list --global",
		details: []string{
			"Looks in the project's .agents/looprails, under --project, and in your home's ~/.agents/looprails. --global lists only your home's.",
			"At a terminal, opens a table: space opens a row, / filters, f cycles the scope, s the sort, e edits the file and r reads them again. Piped, or with --json, it prints the list.",
			"Enter opens the run form in the row: the inputs, checked against their schemas, the run mode and --unattended. It shows the looprail run command it starts, and a run started detached comes back.",
			"Ctrl-O opens the overrides of one run: pin an agent's or a decision model's model, limits, an agent step's idle_limit and env, notify, --migrate and --dir. A secret env goes through a pipe.",
			"A file that does not load is listed with its errors and cannot start, and list still exits 0. A name more than one file has is marked as a clash, and starts by its path.",
			"A looprail with an MCP server to sign in to, or a harness found not signed in, says needs login or may need login; l signs in. --json gives each input as a --std inputs field, its login and harnesses.",
		},
		values:     map[string]value{"project": {complete: completeFolder}, "dir": {complete: completeFolder}},
		deprecated: []string{"dir"},
		exits: []exitCode{
			{0, "Done, or the run the table started in the terminal UI or on the page passed, or started detached."},
			{1, "The run the table started failed."},
			{2, "The invocation was wrong, a folder that exists could not be read, or the run the table started could not start."},
			{130, "A person cancelled the run the table started, before any step."},
		},
		output: outputOf[catalog.Listing],
		flags:  listFlags,
		run:    listCmd,
	})
}

// listOptions are the flags of list. --dir is the deprecated name of
// --project, and sets the same path.
type listOptions struct {
	asJSON, global bool
	project        string
}

func listFlags(fs *flag.FlagSet) any {
	o := &listOptions{}
	fs.BoolVar(&o.asJSON, "json", false, "print the list as JSON")
	fs.StringVar(&o.project, "project", ".", "`path` the project")
	fs.StringVar(&o.project, "dir", ".", "`path` deprecated: the old name of --project")
	fs.BoolVar(&o.global, "global", false, "list only your home's looprails")
	return o
}

func listCmd(c *call) int {
	ctx, env, stdin, stdout := c.ctx, c.env, c.stdin, c.stdout
	errOut, o := c.errs(), c.opts.(*listOptions)
	if len(c.pos) > 0 {
		errOut.Error("list takes no arguments")
		return c.usage()
	}
	project, err := env.abs(o.project)
	if err != nil {
		errOut.Error(err.Error())
		return 2
	}
	home, err := env.home()
	if err != nil {
		errOut.Error(err.Error())
		return 2
	}
	res, err := catalog.List(project, home, o.global)
	if err != nil {
		errOut.Error(err.Error())
		return 2
	}
	res.Logins(env.grants(), env.harnessRecords(), env.lookup)
	if o.asJSON {
		stdout.Write(res.JSON())
		return 0
	}
	in, out, ok := terminals(stdin, stdout)
	if !ok || len(res.Looprails) == 0 {
		writeListing(ui.New(stdout, env.get), res, project, home)
		return 0
	}
	return browseLooprails(ctx, env, project, home, o.global, ui.New(out, env.get), in, out, errOut)
}

// writeListing prints the list as text: the looprails that load as a table,
// each file that does not as a failed check with its errors, and the
// clashing names. A file shows under the project as a relative path, and
// under home after ~/.
func writeListing(o *ui.Out, res catalog.Listing, project, home string) {
	if len(res.Looprails) == 0 {
		o.Line("no looprails found")
		return
	}
	t := ui.Table{Columns: []ui.Column{
		{Name: "name"}, {Name: "scope"}, {Name: "inputs"}, {Name: "steps", Right: true},
		{Name: "description"}, {Name: "file", Drop: 1},
	}}
	var broken []ui.Check
	for _, l := range res.Looprails {
		file := shortPath(l.File, project, home)
		if l.Errors != nil {
			broken = append(broken, ui.Check{State: ui.Failed, Name: file, Detail: strings.Join(listErrorLines(l.Errors), "\n")})
			continue
		}
		name := l.Name
		if m := loginMarks[l.Login]; m != "" {
			name += " " + m + " " + loginWords[l.Login]
		}
		t.Rows = append(t.Rows, []string{name, l.Scope, inputsText(l), fmt.Sprint(len(l.Steps)), l.Description, file})
	}
	if len(t.Rows) > 0 {
		o.Table(t)
	}
	if len(broken) > 0 {
		if len(t.Rows) > 0 {
			o.Line("")
		}
		o.Heading("Not valid")
		o.Checks(broken...)
	}
	if len(res.Clashes) > 0 {
		o.Line("")
		o.Heading("Name clashes")
		for _, c := range res.Clashes {
			files := make([]string, len(c.Files))
			for i, f := range c.Files {
				files[i] = shortPath(f, project, home)
			}
			o.Text(2, c.Name+" is the name of "+strings.Join(files, " and ")+": run it by its path.")
		}
	}
}

// inputsText is how many inputs a looprail has, and how many are required.
func inputsText(l catalog.Listed) string {
	req := 0
	for _, in := range l.Inputs {
		if in.Default == nil {
			req++
		}
	}
	if len(l.Inputs) == 0 {
		return "none"
	}
	return fmt.Sprintf("%d, %d required", len(l.Inputs), req)
}

// shortPath is file relative to the project when it is under it, else after
// ~/ when it is under home, else as it is.
func shortPath(file, project, home string) string {
	for _, root := range []struct{ dir, lead string }{{project, ""}, {home, "~/"}} {
		if rel, err := filepath.Rel(root.dir, file); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return root.lead + rel
		}
	}
	return file
}

// browseLooprails shows the looprails on screen until a person quits, or
// starts a run that takes the terminal. A run started detached, and a file
// edited, come back to the list. project is the project's absolute path,
// screen draws on the terminal out, and errOut writes errors.
func browseLooprails(ctx context.Context, env environ, project, home string, global bool, screen *ui.Out, in, out *os.File, errOut *ui.Out) int {
	stderr := errOut.W
	mark := func(res *catalog.Listing) { res.Logins(env.grants(), env.harnessRecords(), env.lookup) }
	load := func() ([]listEntry, []catalog.Clash, error) { return loadLooprails(project, home, global, mark) }
	v := newListView(project, home, global, screen, load)
	acts := listActs{
		edit:  func(path string) error { return editFile(path, in, out, stderr) },
		start: func(l launch, stdout, stderr io.Writer) int { return startListed(ctx, l, in, stdout, stderr) },
		login: func(s signing) string { return signInListed(ctx, env, project, s, in, out) },
	}
	for {
		final, err := tea.NewProgram(v, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen()).Run()
		if err != nil {
			errOut.Error(err.Error())
			return 2
		}
		var code int
		var back bool
		if v, code, back = final.(listView).after(acts, out, stderr); !back {
			return code
		}
	}
}

// listActs is what the list does off its screen: edit a looprail file,
// start a run of a launch, writing to stdout and stderr, and sign in to
// the servers of a looprail.
type listActs struct {
	edit  func(path string) error
	start func(l launch, stdout, stderr io.Writer) int
	// login signs in to the servers of a looprail, and says what came of
	// it.
	login func(s signing) string
}

// after is what the list does once its screen ends, with acts. A file
// edited, or a run started detached, comes back to the list read again,
// with a note of how it went, and back true. A quit, or a run that takes
// the terminal, writing to stdout and stderr, ends the list with code.
func (v listView) after(acts listActs, stdout, stderr io.Writer) (_ listView, code int, back bool) {
	v.done = false
	switch v.next {
	case listEdit:
		if err := acts.edit(v.file); err != nil {
			v.note = "looprail: " + err.Error()
		}
	case listLogin:
		v.note = acts.login(v.signing)
	case listStart:
		l := v.launch
		v.form = nil
		if !l.detach {
			return v, acts.start(l, stdout, stderr), false
		}
		var said, errs bytes.Buffer
		if code := acts.start(l, &said, &errs); code != 0 {
			v.note = fmt.Sprintf("%s did not start: %s", l.name, strings.TrimSpace(errs.String()))
		} else {
			v.note = fmt.Sprintf("Started %s in the background: %s · looprail runs shows it", l.name, strings.TrimSpace(said.String()))
		}
	default:
		return v, 0, false
	}
	v.reload()
	return v, 0, true
}

// startListed runs looprail run with the launch's arguments. The settings
// that hold a secret go through a pipe, as --set-file /dev/fd/<n>, so they
// are never in the arguments.
func startListed(ctx context.Context, l launch, stdin io.Reader, stdout, stderr io.Writer) int {
	args, done, err := pipeSecrets(l)
	if err != nil {
		(&ui.Out{W: stderr}).Error(err.Error())
		return 2
	}
	defer done()
	return runCmd(ctx, args[1:], stdin, stdout, stderr)
}

// pipeSecrets is the launch's arguments with, when it has secrets, a
// --set-file of a pipe that holds them, and what closes the pipe.
func pipeSecrets(l launch) ([]string, func(), error) {
	args := slices.Clone(l.args)
	if len(l.secrets) == 0 {
		return args, func() {}, nil
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	data, _ := json.Marshal(l.secrets)
	go func() {
		w.Write(data)
		w.Close()
	}()
	return append(args, "--set-file", fmt.Sprintf("/dev/fd/%d", r.Fd())), func() { r.Close() }, nil
}

// editFile opens a looprail file in $VISUAL or $EDITOR, or vi.
func editFile(path string, in, out *os.File, stderr io.Writer) error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	cmd := exec.Command("sh", "-c", editor+` "$1"`, "sh", path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("editing %s with %s: %w", path, editor, err)
	}
	return nil
}
