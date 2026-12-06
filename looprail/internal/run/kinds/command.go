package kinds

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/procgroup"
)

// shellCommand is the command a shell step runs line with.
func shellCommand(ctx context.Context, line string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", line)
}

// RunEnv is looprail's environment as a shell step of the run in the run
// folder runDir gets it, with no file of a step's own: no
// StateUpdatesEnv, not even one looprail inherited, and CurrentRunDirEnv.
func RunEnv(runDir string) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, StateUpdatesEnv+"=") })
	return append(env, CurrentRunDirEnv+"="+runDir)
}

// RunLine runs line as a shell step runs a command, in dir with env, its
// output to out. It runs in a process group, which dies with looprail and
// is killed once ctx ends. It returns the exit code, -1 when the command
// did not exit by itself, and the error that kept it from running or
// ended it.
func RunLine(ctx context.Context, line, dir string, env []string, out io.Writer) (int, error) {
	group, err := procgroup.New()
	if err != nil {
		return -1, err
	}
	defer group.Release()
	cmd := shellCommand(ctx, line)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, out, out
	cmd.Cancel = group.Kill
	cmd.WaitDelay = killWait
	group.Join(cmd)
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return -1, ctx.Err()
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return exit.ExitCode(), nil
	case err != nil:
		return -1, err
	}
	return 0, nil
}
