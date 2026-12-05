package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

func listCmd(ctx context.Context, env environ, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlags("list", stderr)
	asJSON := fs.Bool("json", false, "print the list as JSON")
	dir := fs.String("dir", ".", "`path` the project")
	global := fs.Bool("global", false, "list only your home's looprails")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "looprail: list takes no arguments: looprail list [--json] [--dir d] [--global]")
		return 2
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
