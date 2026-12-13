package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

func init() {
	register(&node{
		name: "status", parent: "runs", position: 20, usage: "[--watch | --web] <run folder | run id>",
		summary: "Show a run's state, or follow it live", example: "looprail runs status --watch a-028aac4ddb2f",
		details: []string{
			"A run id is one looprail runs lists, under --project. It prints the operator's note under each step, and its latest status update: headline, estimate in words and confidence, or unknown.",
			"Under Waiting on you, it lists each question the run waits on: its id, step, ask and choices. A typed question, an agent's or a human step's, adds its kind, options or form fields and attachments.",
			"A failure's question also shows its error, summary and the operator's response, any fix whole. Each shows its answer command, and an agent's those that decline it or give the operator's proposal.",
			"Once the run ended, it lists the outputs, each value whole, of its passed steps if it failed, as get_looprail_status does. --watch and the web pages get them at the end, and a --detach run keeps them.",
			"--watch follows the run until it ends: at a terminal it redraws the steps and the questions waiting, otherwise it prints a line per step change. --web follows it on the pages run --web serves.",
			"--watch and --web exit 0 when the run passed and 1 when it failed or its process died, and then print how to continue it. Ctrl-C stops watching, never the run.",
		},
		arguments:  []argument{{name: "run", required: true, complete: completeRunID, about: "A run folder, or the id of a run under --project."}},
		values:     joinValues(projectValues, map[string]value{"addr": {complete: completeNone}}),
		deprecated: []string{"web2"},
		conflicts:  [][]string{{"json", "watch", "web"}},
		requires:   map[string][]string{"addr": {"web"}},
		exits: []exitCode{
			{0, "Printed the run, or with --watch or --web, the run passed."},
			{1, "With --watch or --web, the run failed or its process died."},
			{2, "The invocation was wrong, or the run folder could not be read."},
			{130, "Ctrl-C stopped watching. The run goes on."},
		},
		output:  outputOf[statusReport],
		aliases: []alias{{path: "status", until: "2027-06-04"}},
		flags:   func(fs *flag.FlagSet) { statusFlags(fs) },
		run: func(c *call) int {
			return statusCall{env: c.env, old: c.alias != nil}.run(c.ctx, c.args, c.stdin, c.stdout, c.stderr)
		},
	})
}

// statusOptions are the flags of runs status, and dir the run that the old
// status's deprecated --dir names.
type statusOptions struct {
	dir, project, addr       string
	asJSON, watch, web, web2 bool
}

// statusFlags registers the flags of runs status on fs.
func statusFlags(fs *flag.FlagSet) *statusOptions {
	o := &statusOptions{}
	fs.StringVar(&o.project, "project", ".", "`path` the project, whose runs folder (.tmp/agents/looprail/runs, or LOOPRAIL_RUN_DIR) holds the runs")
	fs.BoolVar(&o.asJSON, "json", false, "print the record and checkpoint as JSON, with the open questions in waiting and, once the run ended, its outputs in state.outputs")
	fs.BoolVar(&o.watch, "watch", false, "follow the run until it ends, with each typed question's kind, options under their groups, proposal and answer command, and exit 0 when it passed or 1 when it failed")
	fs.BoolVar(&o.web, "web", false, "follow the run on the Simple and Expert pages served on 127.0.0.1 until it ends, and exit as --watch does")
	fs.BoolVar(&o.web2, "web2", false, "deprecated: the old name of --web")
	fs.StringVar(&o.addr, "addr", "", "with --web, the loopback `address` or port to serve on (default a free port of 127.0.0.1)")
	return o
}

func statusCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return statusWith(ctx, args, stdin, stdout, stderr, 0, webHooks{})
}

// statusWith is runs status with poll, how often the watcher, the page or
// the screen reads the record of a run folder with no events.jsonl again
// while a process holds it, as attach.ReplayPoll says: zero keeps attach's
// 500ms. The events of any other run wake them, so nothing else polls.
func statusWith(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, poll time.Duration, h webHooks) int {
	return statusCall{env: processEnviron(), poll: poll, hooks: h}.run(ctx, args, stdin, stdout, stderr)
}

// statusCall is one call of runs status: the environment it draws by, old
// when it was called by its old name, status, whose deprecated --dir names
// the run, and the poll and hooks of statusWith.
type statusCall struct {
	env   environ
	old   bool
	poll  time.Duration
	hooks webHooks
}

func (s statusCall) run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	errs := ui.New(stderr, s.env.get)
	poll, h := s.poll, s.hooks
	fs := newFlags("runs status", stderr)
	o := statusFlags(fs)
	if s.old {
		fs.StringVar(&o.dir, "dir", "", "`path` deprecated: the run folder, or the id of a run under the project, which looprail runs status takes as its argument")
	}
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if o.dir == "" && len(pos) == 1 {
		o.dir = pos[0]
		pos = nil
	}
	if o.web2 {
		errs.Warning(web2Deprecated)
		o.web = true
	}
	if o.dir == "" || len(pos) > 0 || moreThanOne(o.watch, o.asJSON, o.web) || (o.addr != "" && !o.web) {
		recordError(telemetry.ClassInvalidInvocation, whereStatus)
		return usageTo(errs, "runs status")
	}
	found, ok := findRun(o.project, o.dir, whereStatus, errs)
	if !ok {
		return 2
	}
	if o.web {
		first, err := webFirstPage(s.env)
		if err != nil {
			errs.Error(err.Error())
			return 2
		}
		return statusWeb(ctx, found, o.addr, first, errs, poll, h)
	}
	if o.watch {
		screen := ui.New(stdout, s.env.get)
		w := &watcher{dir: found, out: stdout, live: screen.Live, screen: screen, poll: poll, wrap: h.front}
		return w.run(ctx)
	}
	if in, out, ok := terminals(stdin, stdout); ok && !o.asJSON {
		return statusTUI(ctx, found, in, out, stderr, poll, h.front)
	}
	st, err := rundir.Read(found)
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		errs.Error(err.Error())
		return 2
	}
	waiting, err := waitingOn(found, st)
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		errs.Error(err.Error())
		return 2
	}
	st.Pause = rundir.ShownPause(found, st.Exit, st.Pause)
	if o.asJSON {
		return statusJSON(found, st, waiting, stdout, errs)
	}
	var b bytes.Buffer
	rundir.Format(&b, st)
	if u, ok := recordedUpdate(st); ok {
		fmt.Fprintf(&b, "\n%s\n", updateLine(u, st.Exit != nil, time.Now()))
	}
	rundir.Waiting(&b, found, waiting)
	stdout.Write(b.Bytes())
	return 0
}

// waitingOn is the questions and the wait steps' waits the run in dir waits
// on: those its log has open while a looprail process runs it, and none
// once nothing can take an answer. A run whose exit code is recorded asks
// only its operator's question, about no step, until its runner exits.
func waitingOn(dir string, st rundir.State) ([]rundir.Question, error) {
	if _, err := rundir.Owner(dir); err != nil {
		return nil, nil
	}
	act, err := rundir.ReadNestedActivity(dir)
	if st.Exit != nil {
		act.Open = slices.DeleteFunc(act.Open, func(q rundir.Question) bool { return q.Step != "" })
	}
	return act.Open, err
}

func moreThanOne(flags ...bool) bool {
	n := 0
	for _, f := range flags {
		if f {
			n++
		}
	}
	return n > 1
}

// statusReport is what status --json prints: the record as state.json holds
// it, with its pause only while the run is live, as rundir.ShownPause says,
// the checkpoint, null when the folder has none, the questions and the
// wait steps' waits the run waits on while a looprail process runs it,
// and, once it stopped, the steps on until.signal that keep a signal.
type statusReport struct {
	Version    string                `json:"version"`
	State      rundir.State          `json:"state"`
	Checkpoint *checkpointReport     `json:"checkpoint"`
	Waiting    []rundir.Question     `json:"waiting"`
	Signals    []rundir.SignalKeeper `json:"signals,omitempty" jsonschema:"the steps and items on until.signal that were waiting when the run stopped, which keep a signal sent now and apply it once the run resumes; absent while the run goes, once it ended, or when none was waiting"`
}

type checkpointReport struct {
	Saved    time.Time `json:"saved"`
	Finished []string  `json:"finished"`
}

func statusJSON(dir string, st rundir.State, waiting []rundir.Question, stdout io.Writer, errs *ui.Out) int {
	report := statusReport{Version: version, State: st, Waiting: waiting, Signals: rundir.SignalKeepers(dir)}
	if report.Waiting == nil {
		report.Waiting = []rundir.Question{}
	}
	if report.State.Steps == nil {
		report.State.Steps = []engine.StepState{}
	}
	cp, err := rundir.ReadCheckpoint(dir)
	switch {
	case err == nil:
		finished := cp.Finished()
		if finished == nil {
			finished = []string{}
		}
		report.Checkpoint = &checkpointReport{Saved: cp.Saved, Finished: finished}
	case !errors.Is(err, os.ErrNotExist):
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		errs.Error(err.Error())
		return 2
	}
	b, err := json.Marshal(report)
	if err != nil {
		errs.Error(err.Error())
		return 2
	}
	stdout.Write(append(b, '\n'))
	return 0
}

// updateLine is the operator's status update u in one line, marked as its
// own: its headline, then its estimate in words from now with its
// confidence, unknown, or finished once the run ended, as ended says.
func updateLine(u events.Operator, ended bool, now time.Time) string {
	return "operator's update: " + u.Headline + "; " + term.Estimate(u, ended, now)
}

// recordedUpdate is the operator's latest status update in the record st,
// as the status event carries it, and false when it posted none.
func recordedUpdate(st rundir.State) (events.Operator, bool) {
	if st.Operator == nil || st.Operator.Status == nil {
		return events.Operator{}, false
	}
	u := st.Operator.Status
	ev := events.Operator{Kind: engine.OperatorStatus, Headline: u.Headline, Detail: u.Detail, Worries: u.Worries, Confidence: u.Confidence}
	if u.ETA != nil {
		eta := events.ETA(*u.ETA)
		ev.ETA = &eta
	}
	return ev, true
}
