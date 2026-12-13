package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
)

// leaveWait is how long the question of leaving waits for an answer.
const leaveWait = 30 * time.Second

// keepQuestion is the question a person leaving a front end run started
// answers.
const keepQuestion = "Should the run keep going? [y/N] "

// leaving is a person leaving a front end that run started, while its
// runner still runs the run.
type leaving struct {
	// dir is a folder the runner holds, the one it started in: the keep
	// marker goes there, and its run.lock names the runner.
	dir string
	// runDir is the run folder, "" while the run knows none.
	runDir func() string
	// flag is the flag of runs status that attaches in the same mode, as --web.
	flag string
	// reply appends a reply to the run's replies.
	reply func(reply []byte) error
	// ended is closed once the runner is gone.
	ended <-chan struct{}
	// answers holds what the person types, a line at a time. Closed, it
	// says nothing more will come.
	answers <-chan string
	out     io.Writer
	// wait is how long the question waits, and killAfter how long a killed
	// run has to end before its runner is killed: leaveWait and
	// ownerKillAfter unless a test shortens them.
	wait, killAfter time.Duration
}

// leave says the run is still going and asks whether to keep it. Only y or
// yes keeps it: the keep marker is written and the command that attaches
// again printed. Anything else, a bare Enter or no answer in time included,
// kills it. It returns whether the run goes on.
func (l leaving) leave() bool {
	wait := cmp.Or(l.wait, leaveWait)
	fmt.Fprintln(l.out, "The run is still going in the background.")
	fmt.Fprint(l.out, keepQuestion)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	var answer string
	select {
	case <-l.ended:
		fmt.Fprintln(l.out)
		fmt.Fprintln(l.out, "The run ended.")
		return false
	case answer = <-l.answers:
	case <-timer.C:
		fmt.Fprintln(l.out)
		fmt.Fprintf(l.out, "No answer in %s.\n", wait)
	}
	return l.decided(keeps(answer))
}

// decided keeps the run going, writing the keep marker and the command that
// attaches again, or kills it. It returns whether the run goes on.
func (l leaving) decided(keep bool) bool {
	if keep {
		err := rundir.Keep(l.dir)
		if err == nil {
			fmt.Fprintln(l.out, l.attachAgain())
			return true
		}
		fmt.Fprintf(l.out, "looprail: keeping the run: %v\n", err)
	}
	fmt.Fprintln(l.out, "Killing the run.")
	l.kill()
	return false
}

// keeps says whether answer keeps the run: y or yes, whatever its case.
func keeps(answer string) bool {
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true
	}
	return false
}

// kill appends a control kill and waits for the runner to end. One that
// has not ended killAfter later is killed with SIGKILL.
func (l leaving) kill() {
	reply, _ := json.Marshal(events.ControlReply{Control: events.ControlKill})
	if err := l.reply(reply); err != nil {
		select {
		case <-l.ended:
			return
		default:
		}
	}
	after := cmp.Or(l.killAfter, ownerKillAfter)
	timer := time.NewTimer(after)
	defer timer.Stop()
	select {
	case <-l.ended:
		return
	case <-timer.C:
	}
	fmt.Fprintf(l.out, "The run did not end %s after the kill; killing its runner.\n", after)
	if err := rundir.KillOwner(l.dir); err != nil {
		fmt.Fprintf(l.out, "looprail: %v\n", err)
		return
	}
	<-l.ended
}

// attachAgain says the run keeps going, and the command that attaches to
// it again.
func (l leaving) attachAgain() string {
	ref := "<run-id>"
	if l.runDir != nil && l.runDir() != "" {
		ref = runRef(l.runDir())
	}
	cmd := "looprail runs status " + ref
	if l.flag != "" {
		cmd += " " + l.flag
	}
	if ref == "<run-id>" {
		return "The run keeps going. It has no run folder yet: once it has one, looprail runs lists it, and " + cmd + " attaches to it again."
	}
	return "The run keeps going. Attach to it again with: " + cmd
}

// runRef names the run folder dir as runs status takes it: its run id when it
// is under the runs folder, else the folder itself.
func runRef(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	if runs, err := filepath.Abs(rundir.RunsDir(".")); err == nil && filepath.Dir(abs) == runs {
		return filepath.Base(abs)
	}
	return runner.ShellQuote(abs)
}
