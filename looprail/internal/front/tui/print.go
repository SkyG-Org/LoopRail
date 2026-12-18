package tui

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Print follows the run in dir with nothing to draw on: it writes one
// line to out for each change a person would see on the screen, as status
// --watch does, until the run ends or ctx does.
func Print(ctx context.Context, dir string, out io.Writer) error {
	return attach.Attach(ctx, dir, attach.Adapt(newPrinter(out, time.Now)))
}

// printer is the attach.Viewer that writes a line per change.
type printer struct {
	out io.Writer
	now func() time.Time
	// seen is what the printer last wrote of each step, by name, and of
	// the run under keys no step name can be.
	seen  map[string]string
	asked map[string]bool
}

func newPrinter(out io.Writer, now func() time.Time) *printer {
	return &printer{out: out, now: now, seen: map[string]string{}, asked: map[string]bool{}}
}

func (p *printer) Mode() string { return Mode }

func (p *printer) Attached(func([]byte) error, *content.Reader) {}

func (p *printer) Changed(run *runmodel.Run, change runmodel.Change) {
	at := p.now().Format(time.TimeOnly)
	line := func(format string, args ...any) {
		fmt.Fprintf(p.out, at+"  "+format+"\n", args...)
	}
	if change.Run {
		if p.differs("\x00title", run.Title) && run.Title != "" {
			line("run  title: %s", run.Title)
		}
		if run.Exit == nil && p.differs("\x00state", run.State) {
			line("run  %s", run.State)
		}
		if run.Exit == nil && p.differs("\x00pause", run.Pause) {
			line("run  %s", cmp.Or(run.Pause, "resumed"))
		}
	}
	for _, name := range change.Steps {
		s := run.Step(name)
		if s == nil {
			continue
		}
		// A step no line named yet was waiting.
		was := cmp.Or(p.seen[name], runmodel.Pending)
		if p.seen[name] = s.Status; was == s.Status {
			continue
		}
		msg := fmt.Sprintf("%s  %s", name, stepWords[s.Status])
		if s.Started != nil && s.Finished != nil {
			msg += "  " + text.Elapsed(s.Started, s.Finished, time.Time{})
		}
		line("%s", msg)
	}
	if op := run.Operator; change.Operator && op != nil && op.Status != nil {
		s := op.Status
		if p.differs("\x00status", fmt.Sprint(s.Headline, "\x00", s.Detail, "\x00", s.ETA, "\x00", s.Confidence)) {
			line("%s", term.StatusLine(*s, run.Exit != nil, p.now(), 0, term.Painter(false)))
		}
	}
	if change.Requests {
		for _, r := range run.Requests {
			key := r.ID + "\x00" + r.Ask
			if p.asked[key] {
				continue
			}
			p.asked[key] = true
			line("%s", requestLine(r))
		}
	}
	if change.Waits {
		for _, w := range run.Waits {
			if key := "\x00wait " + w.ID; !p.asked[key] {
				p.asked[key] = true
				name := w.Step
				if w.Item != nil {
					name += fmt.Sprintf("[%d]", *w.Item)
				}
				line("%s  %s", name, waitText(w))
			}
		}
	}
	if change.Run && run.Exit != nil {
		over := fmt.Sprintf("run over: exit %d, %s", *run.Exit, verdict(run))
		if run.Resume != "" {
			over += "; to continue it, run " + run.Resume
		}
		if kept := run.KeptSignalsText(); kept != "" {
			over += ". " + kept
		}
		if p.differs("\x00exit", over) {
			line("%s", over)
		}
	}
}

// differs notes value under key and says it is not what was noted before.
func (p *printer) differs(key, value string) bool {
	was, ok := p.seen[key]
	p.seen[key] = value
	return !ok && value != "" || ok && was != value
}

// requestLine says what the run waits for a person to answer.
func requestLine(r *runmodel.Request) string {
	switch r.Kind {
	case runmodel.KindMigrate:
		return "run  offers to update " + offerFiles(r.Migrate) + ": " + offerCounts(r.Migrate)
	case runmodel.KindConfirm:
		return "run  waits for its confirmation; start it with --yes to skip it"
	case runmodel.KindInputs:
		return "run  waits for its inputs"
	case runmodel.KindCheckpoint:
		return "run  asks whether to continue from its checkpoint"
	case runmodel.KindProceed:
		return "run  asks whether to go on: " + text.FirstLine(r.Why)
	case runmodel.KindAuthorize:
		return authorizeLine(r.Authorize)
	}
	return fmt.Sprintf("%s asks: %s", cmp.Or(r.Step, "run"), text.FirstLine(r.Ask))
}

// authorizeLine says what the sign-in form waits for: the link of the
// server or harness open, or why one failed.
func authorizeLine(a *events.Authorize) string {
	s, i := a.Acting()
	who := cmp.Or(a.Step, "run")
	if len(a.Harnesses) > 0 {
		return harnessLine(a, who)
	}
	switch {
	case i < 0:
		return who + "  waits for a sign-in to its MCP servers"
	case s.State == events.AuthorizeOpen:
		return who + "  waits for a sign-in to " + s.Name + ": open " + s.Link
	case s.State == events.AuthorizeFailed:
		return who + "  sign-in to " + s.Name + " failed: " + text.FirstLine(s.Error)
	}
	return who + "  waits for a sign-in to " + s.Name
}

// harnessLine says what a form of harnesses waits for, said by who.
func harnessLine(a *events.Authorize, who string) string {
	h, i := a.ActingHarness()
	switch {
	case i < 0:
		return who + "  waits for a sign-in to its agent harnesses"
	case h.State == events.AuthorizeOpen && h.Link != "":
		return who + "  waits for a sign-in to " + h.Name + ": open " + h.Link
	case h.State == events.AuthorizeChoose:
		return who + "  waits for a pick of how to sign in to " + h.Name
	case h.State == events.AuthorizeFailed:
		return who + "  sign-in to " + h.Name + " failed: " + text.FirstLine(h.Error)
	}
	return who + "  waits for a sign-in to " + h.Name
}
