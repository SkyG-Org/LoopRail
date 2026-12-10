package cli

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// whereSignal is the command an error event of looprail runs signal names.
const whereSignal = "runs_signal"

// The sorts of signal runs signal sends.
const (
	signalRelease = "release"
	signalFail    = "fail"
)

// earlyExit is the exit code of a signal refused as it came before its
// step waits, which a sender sends again.
const earlyExit = 3

func init() {
	register(&node{
		name: "signal", parent: "runs", position: 35, usage: "<run folder | run id> <step> [release | fail] [message]",
		summary: "Send a signal to a wait step on until.signal, to release it or fail it", example: "looprail runs signal a-028aac4ddb2f ci fail 'The tests failed.'",
		details: []string{
			"Sends a signal (LRP-0044) to a wait step on until.signal from another terminal or a script, through the run folder. Any front end may have started the run, run --std included.",
			"Name an item of a for_each step as <step>[<index>]. release, the default, passes the step; fail fails it, with the message, one line, as its reason.",
			"A running run takes it only while the step waits, and the first signal settles it. Anything else is refused with why, and changes nothing.",
			"A stopped run keeps it for a step that was waiting when the run stopped, and applies it once the run resumes; a later one replaces it. It is reported as kept, not yet applied, or as replaced.",
			"A signal that came before the step waits is not kept, and exits 3. A sender that may be early sends it again while it exits 3, and ends with its last try's status, 0 taken or 1 refused for good:",
			"until looprail runs signal \"$run\" ci; rc=$?; [ $rc -ne 3 ]; do sleep 10; done; exit $rc",
		},
		arguments: []argument{
			{name: "run", required: true, complete: completeRunID, about: "A run folder, or the id of a run under --project."},
			{name: "step", required: true, complete: completeNone, about: "The wait step on until.signal, or <step>[<index>] for an item of a for_each step."},
			{name: "sort", choices: []string{signalRelease, signalFail}, complete: completeChoices, about: "release, the default, which passes the step, or fail, which fails it."},
			{name: "message", complete: completeNone, about: "One line the signal carries: for a failure, the step's reason."},
		},
		values: projectValues,
		exits: []exitCode{
			{0, "The run took the signal, or, stopped, kept it."},
			{1, "The run refused the signal, saying why, or could not be reached. Nothing changed."},
			{2, "The invocation was wrong, or the run folder could not be found or read."},
			{earlyExit, "The signal came before the step waits for it, and is not kept: send it again."},
		},
		output: outputOf[signalReport],
		flags:  func(fs *flag.FlagSet) { signalFlags(fs) },
		run:    func(c *call) int { return signalCmd(c.ctx, c.env, c.args, c.stdout, c.stderr) },
	})
}

// signalOptions are the flags of runs signal.
type signalOptions struct {
	project string
	asJSON  bool
}

// signalFlags registers the flags of runs signal on fs.
func signalFlags(fs *flag.FlagSet) *signalOptions {
	o := &signalOptions{}
	fs.StringVar(&o.project, "project", ".", "`path` the project, whose runs folder (.tmp/agents/looprail/runs, or LOOPRAIL_RUN_DIR) holds the runs")
	fs.BoolVar(&o.asJSON, "json", false, "print what became of the signal as JSON, a refused one too, and exit as without it")
	return o
}

// signalReport is what runs signal --json prints.
type signalReport struct {
	Dir     string `json:"dir" jsonschema:"the run folder"`
	Signal  string `json:"signal" jsonschema:"the step the signal named, or <step>[<index>]"`
	Fail    bool   `json:"fail" jsonschema:"true for a failure, false for a release"`
	Message string `json:"message,omitempty" jsonschema:"the line the signal carried"`
	Outcome string `json:"outcome" jsonschema:"taken, kept, replaced or refused"`
	Reason  string `json:"reason,omitempty" jsonschema:"why the run refused the signal; for one kept, what went wrong as it was kept, such as run events that do not show it"`
	Early   bool   `json:"early,omitempty" jsonschema:"true when the signal was refused as it came before the step waits: send it again"`
	Text    string `json:"text" jsonschema:"what became of the signal, as the command prints it without --json"`
}

func signalCmd(ctx context.Context, env environ, args []string, stdout, stderr io.Writer) int {
	errs := ui.New(stderr, env.get)
	fs := newFlags("runs signal", stderr)
	o := signalFlags(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	sort, message := signalRelease, ""
	if len(pos) > 2 {
		sort = pos[2]
	}
	if len(pos) > 3 {
		message = pos[3]
	}
	if len(pos) < 2 || len(pos) > 4 || sort != signalRelease && sort != signalFail {
		recordError(telemetry.ClassInvalidInvocation, whereSignal)
		return usageTo(errs, "runs signal")
	}
	dir, ok := findRun(o.project, pos[0], whereSignal, errs)
	if !ok {
		return 2
	}
	fail := sort == signalFail
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	a, err := attach.Signal(ctx, dir, replyMode, pos[1], fail, message)
	if err != nil {
		errs.Error(err.Error())
		return 1
	}
	place := attach.SignalName(pos[1])
	text := attach.SignalText(place, fail, a)
	code := 0
	switch {
	case a.Outcome != engine.SignalRefused:
	case a.Early:
		code = earlyExit
	default:
		code = 1
	}
	if o.asJSON {
		return printJSON(stdout, signalReport{Dir: dir, Signal: place, Fail: fail, Message: message,
			Outcome: string(a.Outcome), Reason: a.Reason, Early: a.Early, Text: text}, code)
	}
	if code != 0 {
		errs.Error(text)
		return code
	}
	fmt.Fprintln(stdout, text)
	return 0
}
