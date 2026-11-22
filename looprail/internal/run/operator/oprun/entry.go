package oprun

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// ReflectNote is what a reflection's caller says after it.
const ReflectNote = "A change it proposes to the looprail or its briefs takes a new run: a resume is refused once the file changed."

// askPoll is how often AskRun looks for the reply of the process running
// the run.
const askPoll = 50 * time.Millisecond

// AskRun puts question to the operator of the run in dir, and returns its
// answer and the operator/answers/<n>.md it is in. While a process runs the
// run, the question goes to it through the run folder and its operator
// answers in its own session; otherwise, or when the run ends first, the
// operator is opened on the folder here. self is the command that starts
// looprail, for the tool server; nil is this binary.
func AskRun(ctx context.Context, dir, question string, self []string) (answer, path string, err error) {
	st, f, err := runFile(dir)
	if err != nil {
		return "", "", err
	}
	if _, owned := rundir.Owner(dir); owned == nil {
		answered, ended, err := askOwner(ctx, dir, question)
		if err != nil {
			return "", "", err
		}
		if !ended {
			return written(answered)
		}
	}
	o, err := Open(Config{Dir: dir, File: f, Self: self, Cwd: st.Project})
	if err != nil {
		return "", "", err
	}
	if _, path, err = o.Ask(ctx, question); err != nil {
		return "", "", err
	}
	return written(path)
}

// written is the text of the file the operator wrote at path, which is what
// every caller shows.
func written(path string) (string, string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	return string(b), path, nil
}

// askOwner sends question to the process running the run in dir and waits
// for its operator's answer file. ended says that process ended, or its
// run did, before its operator answered.
func askOwner(ctx context.Context, dir, question string) (path string, ended bool, err error) {
	reply, err := rundir.ControlAsk(dir, question)
	if err != nil {
		if _, gone := rundir.Owner(dir); gone != nil {
			return "", true, nil
		}
		return "", false, err
	}
	tick := time.NewTicker(askPoll)
	defer tick.Stop()
	for {
		out, ok, err := rundir.AskReply(dir, reply)
		switch {
		case err != nil:
			return "", false, err
		case ok && out.Ended:
			return "", true, nil
		case ok && out.Error != "":
			return "", false, fmt.Errorf("the operator gave no answer: %s", out.Error)
		case ok:
			return out.Path, false, nil
		}
		if _, err := rundir.Owner(dir); err != nil {
			if out, ok, err := rundir.AskReply(dir, reply); err == nil && ok && !out.Ended && out.Error == "" {
				return out.Path, false, nil
			}
			return "", true, nil
		}
		select {
		case <-ctx.Done():
			return "", false, ctx.Err()
		case <-tick.C:
		}
	}
}

// ReflectRun has the operator of the run in dir, which ended, look back at
// it, and returns the reflection and the operator/reflection.md it is in.
// It is refused while a process runs the run.
func ReflectRun(ctx context.Context, dir string, self []string) (reflection, path string, err error) {
	st, f, err := runFile(dir)
	if err != nil {
		return "", "", err
	}
	if _, err := rundir.Owner(dir); err == nil && st.Finished == nil {
		return "", "", errLive
	}
	o, err := Open(Config{Dir: dir, File: f, Self: self, Cwd: st.Project})
	if err != nil {
		return "", "", err
	}
	if _, path, err = o.Reflect(ctx); err != nil {
		return "", "", err
	}
	return written(path)
}

// runFile reads the record of the run in dir and loads its looprail, which
// must enable an operator.
func runFile(dir string) (rundir.State, *spec.File, error) {
	st, err := rundir.Read(dir)
	if err != nil {
		return st, nil, err
	}
	if st.File == "" {
		return st, nil, fmt.Errorf("the run in %s records no looprail file, so its operator cannot be opened", dir)
	}
	path := st.File
	if !filepath.IsAbs(path) {
		path = filepath.Join(st.Project, path)
	}
	f, err := spec.Load(path)
	if err != nil {
		return st, nil, fmt.Errorf("loading the run's looprail: %w", err)
	}
	if !f.OperatorEnabled() {
		return st, nil, fmt.Errorf("the looprail %s has no enabled operator: add an [operator] table to ask it or have it reflect", path)
	}
	return st, f, nil
}
