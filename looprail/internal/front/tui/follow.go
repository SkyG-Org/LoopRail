// Package tui is the terminal front end. It follows a run through its
// events, as front/attach hands them to a front/model of the run, draws
// the panes of the run on the screen, and answers the run with replies to
// its runner. looprail run shows the run it starts with it, and looprail
// status a run that exists.
package tui

import (
	"context"
	"errors"
	"io"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// Mode names the screen in the replies it appends.
const Mode = "tui"

// Followed is how following a run on the screen ended.
type Followed struct {
	// Left says a person left while a runner still ran the run; Exit is the run's
	// exit code once it ended, nil before.
	Left bool
	Exit *int
}

// Follow shows the run in dir on the terminal in and out, from its first
// event, and follows it until a person leaves with q or Ctrl-C, or ctx
// ends. Leaving stops only the screen: the run goes on.
func Follow(ctx context.Context, dir string, in io.Reader, out io.Writer, version string) (Followed, error) {
	return follow(ctx, dir, panes, version, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen())
}

// Run shows the run a runner started in dir on the terminal in and out,
// as Follow does, for looprail run: the screen ends by itself once the run
// is over and its runner gone, or when a person leaves with q or Ctrl-C.
// It takes no signal: the caller hands them to the runner.
func Run(ctx context.Context, dir string, in io.Reader, out io.Writer, version string) (Followed, error) {
	a := newApp(panes, version)
	a.untilOver = true
	return followIn(ctx, dir, a, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen(), tea.WithoutSignalHandler())
}

func follow(ctx context.Context, dir string, reg *Registry, version string, opts ...tea.ProgramOption) (Followed, error) {
	return followIn(ctx, dir, newApp(reg, version), opts...)
}

// followIn follows the run in dir with the program a.
func followIn(ctx context.Context, dir string, a *app, opts ...tea.ProgramOption) (Followed, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p := tea.NewProgram(a, append(opts, tea.WithContext(ctx))...)
	attached := make(chan struct{})
	go func() {
		defer close(attached)
		err := attach.Attach(ctx, dir, attach.Adapt(viewer{send: p.Send}))
		if ctx.Err() == nil {
			p.Send(overMsg{err: err})
		}
	}()
	final, err := p.Run()
	cancel()
	<-attached
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		err = nil
	}
	if err != nil {
		return Followed{}, err
	}
	if a, _ = final.(*app); a == nil {
		return Followed{}, nil
	}
	return Followed{Left: a.left && a.st.Run.Exit == nil && !a.st.Over, Exit: a.st.Run.Exit}, a.err
}

// viewer is the attach.Viewer that hands the program each change.
type viewer struct{ send func(tea.Msg) }

func (s viewer) Mode() string { return Mode }

func (s viewer) Attached(reply func([]byte) error, reader *content.Reader) {
	s.send(attachedMsg{reader: reader, reply: reply})
}

func (s viewer) Changed(run *runmodel.Run, change runmodel.Change) {
	s.send(changedMsg{run: run.Clone(), change: change})
}
