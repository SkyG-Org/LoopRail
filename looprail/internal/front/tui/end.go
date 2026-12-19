package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/muesli/termenv"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// robot is what the banner draws, the LoopRail logo: an orange head under a
// grey cap, with one big eye. parts marks what each of its columns is, for
// robotCodes to paint: c the cap, h the head, e the eye's ring and p its
// pupil. message is what the box beside it says, a letter apart so it reads
// large.
var (
	robot = []string{
		".----------.",
		"|''---...__|",
		"|    .--.  |",
		"|   (o   ) |",
		"|    '--'  |",
		"'----------'",
	}
	parts = []string{
		"cccccccccccc",
		"hccccccccccc",
		"h    eeee  h",
		"h   ep   e h",
		"h    eeee  h",
		"hhhhhhhhhhhh",
	}
	message = []string{"S U C C E S S F U L L Y", "F I N I S H E D"}
)

// Ended reads every event of the run in dir, whose runner is gone, into a
// model of the run, which End writes the end of. A run that ended at the
// offer to update the files, cancelled or with steps left by hand, keeps
// the offer open in the model, which the end of a run, or the migrated
// event, otherwise closes, so End can say so.
func Ended(ctx context.Context, dir string) (*runmodel.Run, error) {
	var run *runmodel.Run
	keep := func(r *runmodel.Run) {
		if run == nil {
			run = r
			return
		}
		stopped := r.Exit != nil || r.Migrated != nil && r.Migrated.ByHand > 0
		if offer := run.Request(runmodel.KindMigrate); offer != nil && stopped && r.Request(runmodel.KindMigrate) == nil {
			r.Requests = append(r.Requests, offer)
		}
		run = r
	}
	err := attach.Attach(ctx, dir, attach.Adapt(ender{keep: keep}))
	if run == nil {
		run = runmodel.New()
	}
	return run, err
}

// ender is the attach.Viewer that keeps the model.
type ender struct{ keep func(*runmodel.Run) }

func (ender) Mode() string { return Mode }

func (ender) Attached(func([]byte) error, *content.Reader) {}

func (e ender) Changed(run *runmodel.Run, _ runmodel.Change) { e.keep(run.Clone()) }

// End writes to out what looprail run ends with once the screen is gone:
// each step and how it ended, the error of each that failed and of the
// run, the exit code, the looprail's outputs (every step's, for a run that
// passed and declares none) and, for a run that passed, the
// banner. exit is the runner's exit code. Without color the words are
// plain; with it, the output package decides whether out is painted, as it
// does for the screen.
func End(out io.Writer, run *runmodel.Run, exit int, color bool) {
	color = color && colours(out)
	paint := term.Painter(color)
	var b strings.Builder
	if lines := endSteps(run, paint); len(lines) > 0 {
		b.WriteString("\n" + strings.Join(lines, "\n") + "\n")
	}
	if r := run.Request(runmodel.KindMigrate); r != nil && r.Migrate != nil {
		b.WriteString(endOffer(r.Migrate, exit, paint))
	}
	for _, e := range run.Errors {
		b.WriteString(paint(term.Red, "looprail: "+runError(e)) + "\n")
	}
	verdict := "every step passed or was skipped"
	switch exit {
	case 1:
		verdict = "a step failed"
	case 2:
		verdict = "the run could not start"
	}
	fmt.Fprintf(&b, "\nlooprail: exit %d, %s\n", exit, verdict)
	// The looprail's own outputs come first, a failed run's too: those of
	// its passed steps. A looprail that declares none shows, as it always
	// has, every step's outputs when it passed.
	if lines := term.Outputs(run.Outputs, color); len(lines) > 0 {
		b.WriteString("\n" + strings.Join(lines, "\n") + "\n")
	} else if exit == 0 {
		if rows := outputRows(run); len(rows) > 0 {
			lines, _ := term.Grid(rows, color)
			b.WriteString("\n" + paint(term.Bold, "  Outputs") + "\n" + strings.Join(lines, "\n") + "\n")
		}
	}
	if exit == 0 {
		b.WriteString("\n" + strings.Join(banner(paint, robotCodes(termenv.NewOutput(out).Profile)), "\n") + "\n")
	}
	io.WriteString(out, b.String())
}

// endSteps is a line per step, as the steps pane lists them, and under
// each that failed the errors its runs ended with.
func endSteps(run *runmodel.Run, paint func(code, text string) string) []string {
	codes := map[string]string{runmodel.Passed: term.Green, runmodel.Failed: term.Red, runmodel.Skipped: term.Dim, runmodel.Running: term.Yellow, runmodel.Asking: term.Yellow, runmodel.Waiting: term.Dim}
	var out []string
	for _, r := range stepRows(run) {
		status := run.Status(r.path)
		name := r.path[strings.LastIndex(r.path, "/")+1:]
		out = append(out, fmt.Sprintf("  %s %s%s", paint(codes[status], fmt.Sprintf("%-11s", stepWords[status])), strings.Repeat("  ", r.depth), name))
		if status != runmodel.Failed {
			continue
		}
		for _, s := range run.Executions(r.path) {
			if s.Status == runmodel.Failed && s.Error != "" {
				out = append(out, fmt.Sprintf("  %-11s %s  %s", "", strings.Repeat("  ", r.depth), paint(term.Red, term.Cut(s.Error))))
			}
		}
	}
	return out
}

// cancelledExit is the exit code of a run a person cancelled at the offer
// to update the files, or at the confirmation: runner.CancelledExit.
const cancelledExit = 130

// endOffer says the run ended at the offer to update the files: cancelled,
// with nothing written, stopped with steps left by hand, each place named
// with its step of the guide, or ended another way before the update was
// confirmed. The event keeps no reply, so only a cancel's exit says that
// nothing was written. exit is the runner's exit code.
func endOffer(m *events.Migrate, exit int, paint func(code, text string) string) string {
	if !m.ByHand() {
		if exit == cancelledExit {
			return "\n" + paint(term.Yellow, "looprail: the offer to update "+offerFiles(m)+" was cancelled: nothing was written and no step ran") + "\n"
		}
		return "\n" + paint(term.Yellow, "looprail: the run ended at the offer to update "+offerFiles(m)+" before the update was confirmed; check the files") + "\n"
	}
	var b strings.Builder
	b.WriteString("\n" + paint(term.Yellow, "looprail: the run ended at the offer to update "+offerFiles(m)+": no step ran, and these places are left by hand:") + "\n")
	for _, f := range m.Files {
		for _, pl := range f.Places {
			b.WriteString("  " + f.Path + ": " + placeText(pl) + "\n")
		}
	}
	return b.String()
}

// runError says what an error event of the run says.
func runError(e events.Error) string {
	text := e.Error
	if e.Field != "" {
		text += " (" + e.Field + ")"
	}
	if e.Message != "" {
		text += ": " + e.Message
	}
	return text
}

// banner is the robot, painted by its parts with codes, with the message
// boxed beside it, green and the message bold.
func banner(paint func(code, text string) string, codes map[byte]string) []string {
	wide := 0
	for _, m := range message {
		wide = max(wide, len([]rune(m)))
	}
	bar := paint(term.Green, "+"+strings.Repeat("-", wide+4)+"+")
	box := []string{bar}
	for _, m := range message {
		box = append(box, paint(term.Green, "|  ")+paint(term.Green+term.Bold, m)+paint(term.Green, strings.Repeat(" ", wide-len([]rune(m)))+"  |"))
	}
	box = append(box, bar)
	out := make([]string, 0, len(robot))
	for i, l := range robot {
		if i >= len(box) {
			out = append(out, paintRobot(strings.TrimRight(l, " "), parts[i], paint, codes))
			continue
		}
		out = append(out, paintRobot(l, parts[i], paint, codes)+" "+box[i])
	}
	return out
}

// paintRobot paints each run of line's columns that mask marks as one part
// with that part's code, and leaves the spaces between them plain.
func paintRobot(line, mask string, paint func(code, text string) string, codes map[byte]string) string {
	var b strings.Builder
	for i := 0; i < len(line); {
		j := i + 1
		for j < len(line) && mask[j] == mask[i] {
			j++
		}
		b.WriteString(paint(codes[mask[i]], line[i:j]))
		i = j
	}
	return b.String()
}

// The logo's colours, grey #a9a7ab and orange #f2742b, in each tier.
const (
	greyTrue   = "\x1b[38;2;169;167;171m"
	orangeTrue = "\x1b[38;2;242;116;43m"
	grey256    = "\x1b[38;5;248m"
	orange256  = "\x1b[38;5;208m"
	grey16     = "\x1b[37m"
	orange16   = "\x1b[33m"
)

// robotCodes is the code each part of the robot is painted with, in the
// colours the terminal's profile p can show. A profile without colour is
// one the output package paints anyway, as FORCE_COLOR does off a terminal,
// so it gets the ANSI-16 codes.
func robotCodes(p termenv.Profile) map[byte]string {
	grey, orange := grey16, orange16
	switch p {
	case termenv.TrueColor:
		grey, orange = greyTrue, orangeTrue
	case termenv.ANSI256:
		grey, orange = grey256, orange256
	}
	return map[byte]string{'c': grey, 'h': orange, 'e': term.Bold, 'p': orange}
}

// outputRows is the outputs table: a row per output, and per item of a
// for_each step, with the step's own rows first.
func outputRows(run *runmodel.Run) [][]term.Cell {
	var rows [][]term.Cell
	for _, s := range run.Steps {
		for _, name := range slices.Sorted(maps.Keys(s.Outputs)) {
			rows = append(rows, outputRow(s.Name, name, s.Outputs[name]))
		}
		for _, it := range s.Items {
			for _, name := range slices.Sorted(maps.Keys(it.Outputs)) {
				rows = append(rows, outputRow(fmt.Sprintf("%s[%d]", s.Name, it.Index), name, it.Outputs[name]))
			}
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return append([][]term.Cell{{{Text: "STEP", Code: term.Bold}, {Text: "OUTPUT", Code: term.Bold}, {Text: "VALUE", Code: term.Bold}}}, rows...)
}

func outputRow(step, name string, value any) []term.Cell {
	return []term.Cell{{Text: step}, {Text: name, Code: term.Cyan}, {Text: valueText(value), Code: term.Green}}
}

// valueText writes an output on one line: a string as it is, anything else
// as the JSON it came from.
func valueText(v any) string {
	if s, ok := v.(string); ok {
		return term.Cut(s)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return term.Cut(fmt.Sprint(v))
	}
	return term.Cut(string(data))
}
