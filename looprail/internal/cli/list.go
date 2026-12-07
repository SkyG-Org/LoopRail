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
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

func init() {
	register(&node{
		name: "list", group: "Looprails", position: 10,
		summary: "List the project's and your home's looprails", example: "looprail list --global",
		details: []string{
			"Looks in the project's .agents/looprails, under --dir, and in your home's ~/.agents/looprails. --global lists only your home's.",
			"At a terminal, opens a table: space opens a row, / filters, f cycles the scope, s the sort, e edits the file and r reads them again. Piped, or with --json, it prints the list.",
			"Enter opens the run form in the row: the inputs, checked against their schemas, the run mode and --unattended. It shows the looprail run command it starts, and a run started detached comes back.",
			"Ctrl-O opens the overrides of one run: pin an agent's or a decision model's model, limits, an agent step's idle_limit and env, notify, --migrate and --dir. A secret env goes through a pipe.",
			"A file that does not load is listed with its errors and cannot start, and list still exits 0. A name more than one file has is marked as a clash, and starts by its path.",
			"--json gives each input of a looprail in the shape of a --std inputs field.",
		},
		values: map[string]value{"dir": {complete: completeFolder}},
		exits: []exitCode{
			{0, "Done, or the run the table started in the terminal UI or on the page passed, or started detached."},
			{1, "The run the table started failed."},
			{2, "The invocation was wrong, a folder that exists could not be read, or the run the table started could not start."},
			{130, "A person cancelled the run the table started, before any step."},
		},
		output: outputOf[catalog.Listing],
		flags:  func(fs *flag.FlagSet) { listFlags(fs) },
		run:    func(c *call) int { return listCmd(c.ctx, c.env, c.args, c.stdin, c.stdout, c.stderr) },
	})
}

// listFlags registers the flags of list on fs.
func listFlags(fs *flag.FlagSet) (asJSON *bool, dir *string, global *bool) {
	asJSON = fs.Bool("json", false, "print the list as JSON")
	dir = fs.String("dir", ".", "`path` the project")
	global = fs.Bool("global", false, "list only your home's looprails")
	return asJSON, dir, global
}

func listCmd(ctx context.Context, env environ, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlags("list", stderr)
	asJSON, dir, global := listFlags(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "looprail: list takes no arguments")
		return usageError(stderr, "list")
	}
	project, err := env.abs(*dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	home, err := env.home()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	res, err := catalog.List(project, home, *global)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if *asJSON {
		stdout.Write(res.JSON())
		return 0
	}
	in, out, ok := terminals(stdin, stdout)
	if !ok || len(res.Looprails) == 0 {
		res.WriteText(stdout)
		return 0
	}
	return browseLooprails(ctx, project, home, *global, env.get("NO_COLOR") == "", in, out, stderr)
}

// browseLooprails shows the looprails on screen until a person quits, or
// starts a run that takes the terminal. A run started detached, and a file
// edited, come back to the list. project is the project's absolute path,
// and color says whether to color the table.
func browseLooprails(ctx context.Context, project, home string, global, color bool, in, out *os.File, stderr io.Writer) int {
	load := func() ([]listEntry, []catalog.Clash, error) { return loadLooprails(project, home, global) }
	v := newListView(project, home, global, color, load)
	for {
		final, err := tea.NewProgram(v, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen()).Run()
		if err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
		v = final.(listView)
		v.done = false
		switch v.next {
		case listQuit:
			return 0
		case listEdit:
			if err := editFile(v.file, in, out, stderr); err != nil {
				v.note = "looprail: " + err.Error()
			}
			v.reload()
		case listStart:
			l := v.launch
			v.form = nil
			if !l.detach {
				return startListed(ctx, l, in, out, stderr)
			}
			var said, errs bytes.Buffer
			if code := startListed(ctx, l, in, &said, &errs); code != 0 {
				v.note = fmt.Sprintf("%s did not start: %s", l.name, strings.TrimSpace(errs.String()))
			} else {
				v.note = fmt.Sprintf("Started %s in the background: %s · looprail runs shows it", l.name, strings.TrimSpace(said.String()))
			}
			v.reload()
		}
	}
}

// startListed runs looprail run with the launch's arguments. The settings
// that hold a secret go through a pipe, as --set-file /dev/fd/<n>, so they
// are never in the arguments.
func startListed(ctx context.Context, l launch, stdin io.Reader, stdout, stderr io.Writer) int {
	args, done, err := pipeSecrets(l)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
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
