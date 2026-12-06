package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

func statusCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return statusWith(ctx, args, stdin, stdout, stderr, 0, webHooks{})
}

// statusWith is status with poll, how often the watcher, the page or the
// screen reads the record of a run folder with no events.jsonl again while
// a process holds it, as attach.ReplayPoll says: zero keeps attach's 500ms.
// The events of any other run wake them, so nothing else polls.
func statusWith(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, poll time.Duration, h webHooks) int {
	fs := newFlags("status", stderr)
	dir := fs.String("dir", "", "`path` the run folder, or the id of a run under the project")
	project := fs.String("project", ".", "`path` the project, whose runs folder (.tmp/agents/looprail/runs, or LOOPRAIL_RUN_DIR) holds the runs")
	asJSON := fs.Bool("json", false, "print the record and checkpoint as JSON, with the open questions in waiting and, once the run ended, its outputs in state.outputs")
	watch := fs.Bool("watch", false, "follow the run until it ends, with each question's kind, options, proposal and answer command, and exit 0 when it passed or 1 when it failed")
	inWeb := fs.Bool("web", false, "follow the run on a page served on 127.0.0.1 until it ends, and exit as --watch does")
	inWeb2 := fs.Bool("web2", false, "follow the run on the new, simpler page (a preview) as --web does, with the page of --web beside it as Expert")
	addr := fs.String("addr", "", "with --web or --web2, the loopback `address` or port to serve on (default a free port of 127.0.0.1)")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if *dir == "" && len(pos) == 1 {
		*dir = pos[0]
		pos = nil
	}
	if *dir == "" || len(pos) > 0 || moreThanOne(*watch, *asJSON, *inWeb, *inWeb2) || (*addr != "" && !*inWeb && !*inWeb2) {
		recordError(telemetry.ClassInvalidInvocation, whereStatus)
		fmt.Fprintln(stderr, "looprail: usage: looprail status [--json | --watch | --web | --web2 [--addr address]] [--project path] [--dir] <run folder | run id>")
		return 2
	}
	found, err := rundir.Find(*project, *dir)
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if *inWeb || *inWeb2 {
		return statusWeb(ctx, found, *addr, *inWeb2, stderr, poll, h)
	}
	if *watch {
		f, ok := stdout.(*os.File)
		w := &watcher{dir: found, out: stdout, live: ok && term.IsTerminal(f), poll: poll, wrap: h.front}
		return w.run(ctx)
	}
	if in, out, ok := terminals(stdin, stdout); ok && !*asJSON {
		return statusTUI(ctx, found, in, out, stderr, poll, h.front)
	}
	st, err := rundir.Read(found)
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	waiting, err := waitingOn(found, st)
	if err != nil {
		recordError(telemetry.ClassRunDirUnreadable, whereStatus)
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if *asJSON {
		return statusJSON(found, st, waiting, stdout, stderr)
	}
	var b bytes.Buffer
	rundir.Format(&b, st)
	if u, ok := recordedUpdate(st); ok {
		fmt.Fprintf(&b, "\n%s\n", updateLine(u, time.Now()))
	}
	rundir.Waiting(&b, found, waiting)
	stdout.Write(b.Bytes())
	return 0
}

// waitingOn is the questions the run in dir waits on: those its log has
// open while a looprail process runs it, and none once nothing can take an
// answer. A run whose exit code is recorded asks only its operator's
// question, about no step, until its runner exits.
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
// it, the checkpoint, null when the folder has none, and the questions the
// run waits on while a looprail process runs it.
type statusReport struct {
	Version    string            `json:"version"`
	State      rundir.State      `json:"state"`
	Checkpoint *checkpointReport `json:"checkpoint"`
	Waiting    []rundir.Question `json:"waiting"`
}

type checkpointReport struct {
	Saved    time.Time `json:"saved"`
	Finished []string  `json:"finished"`
}

func statusJSON(dir string, st rundir.State, waiting []rundir.Question, stdout, stderr io.Writer) int {
	report := statusReport{Version: version, State: st, Waiting: waiting}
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
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	b, err := json.Marshal(report)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	stdout.Write(append(b, '\n'))
	return 0
}

// updateLine is the operator's status update u in one line, marked as its
// own: its headline, then its estimate in words from now with its
// confidence, or unknown.
func updateLine(u events.Operator, now time.Time) string {
	words := model.ETAWords(u, now)
	if u.ETA != nil && u.Confidence != "" {
		words += " (" + u.Confidence + " confidence)"
	}
	return "operator's update: " + u.Headline + "; " + words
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
		ev.ETA = &events.ETA{From: u.ETA.From, To: u.ETA.To, Basis: u.ETA.Basis}
	}
	return ev, true
}
