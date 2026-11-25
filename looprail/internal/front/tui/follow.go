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

// Attacher hands front every event of the run in dir, as attach.Attach
// does: the call the screen gets the run's events through.
type Attacher func(ctx context.Context, dir string, front attach.Front) error

// Follow shows the run in dir on the terminal in and out, from its first
// event, as through hands them on, and follows it until a person leaves
// with q or Ctrl-C, or ctx ends. Leaving stops only the screen: the run
// goes on.
func Follow(ctx context.Context, dir string, in io.Reader, out io.Writer, version string, through Attacher) (Followed, error) {
	return follow(ctx, dir, panes, version, through, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen())
}

func follow(ctx context.Context, dir string, reg *Registry, version string, through Attacher, opts ...tea.ProgramOption) (Followed, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a := newApp(reg, version)
	p := tea.NewProgram(a, append(opts, tea.WithContext(ctx))...)
	attached := make(chan struct{})
	go func() {
		defer close(attached)
		err := through(ctx, dir, attach.Adapt(viewer{send: p.Send}))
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
