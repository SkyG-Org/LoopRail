package tui

import (
	"bytes"
	"context"
	"strings"
	"sync/atomic"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// Tail follows what the content reader reads into a viewport: the last
// lines kept, then each line written after them. A pane makes one for the
// log it shows, hands it every message, draws its View and Stops it when
// it shows something else. A viewport scrolled to the end stays there as
// lines come.
type Tail struct {
	id     int64
	keep   int
	lines  []string
	more   <-chan string
	stop   context.CancelFunc
	view   viewport.Model
	done   bool
	Err    error
	bottom bool
}

// tailMsg carries the lines a tail read, or says its source ended.
type tailMsg struct {
	id    int64
	lines []string
	ended bool
}

var tailIDs atomic.Int64

// newTail follows more, after the lines first, keeping the last keep.
func newTail(first []string, more <-chan string, stop context.CancelFunc, keep int) (*Tail, tea.Cmd) {
	t := &Tail{id: tailIDs.Add(1), keep: keep, more: more, stop: stop, view: viewport.New(0, 0), bottom: true}
	t.add(first)
	return t, t.wait()
}

// failedTail is a tail of nothing, that says why.
func failedTail(err error) *Tail {
	return &Tail{id: tailIDs.Add(1), done: true, Err: err, view: viewport.New(0, 0)}
}

// TailStep follows the step run's log folder log, as a step event names
// it: its last keep records, then each one written.
func TailStep(ctx context.Context, reader *content.Reader, log string, keep int) (*Tail, tea.Cmd) {
	ctx, stop := context.WithCancel(ctx)
	last, more, err := reader.FollowStep(ctx, log, keep)
	if err != nil {
		stop()
		return failedTail(err), nil
	}
	var first []string
	for _, rec := range last {
		first = append(first, recordLines(rec)...)
	}
	lines := make(chan string)
	go func() {
		defer close(lines)
		for rec := range more {
			for _, l := range recordLines(rec) {
				select {
				case lines <- l:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return newTail(first, lines, stop, keep)
}

// TailOutput follows a shell step's output.log, as a step event's
// output_log names it, from its start.
func TailOutput(ctx context.Context, reader *content.Reader, rel string, keep int) (*Tail, tea.Cmd) {
	ctx, stop := context.WithCancel(ctx)
	more, err := reader.FollowOutput(ctx, rel, 0)
	if err != nil {
		stop()
		return failedTail(err), nil
	}
	lines := make(chan string)
	go func() {
		defer close(lines)
		var part []byte
		for piece := range more {
			part = append(part, piece...)
			for {
				i := bytes.IndexByte(part, '\n')
				if i < 0 {
					break
				}
				select {
				case lines <- string(part[:i]):
				case <-ctx.Done():
					return
				}
				part = part[i+1:]
			}
		}
		if len(part) > 0 {
			select {
			case lines <- string(part):
			case <-ctx.Done():
			}
		}
	}()
	return newTail(nil, lines, stop, keep)
}

// recordLines are the lines of a log record's text.
func recordLines(rec logs.Record) []string {
	return strings.Split(strings.TrimRight(rec.Text, "\n"), "\n")
}

// wait reads the next lines: one, and those ready after it.
func (t *Tail) wait() tea.Cmd {
	if t.done || t.more == nil {
		return nil
	}
	id, more := t.id, t.more
	return func() tea.Msg {
		l, ok := <-more
		if !ok {
			return tailMsg{id: id, ended: true}
		}
		got := []string{l}
		for len(got) < 256 {
			select {
			case l, ok := <-more:
				if !ok {
					return tailMsg{id: id, lines: got}
				}
				got = append(got, l)
			default:
				return tailMsg{id: id, lines: got}
			}
		}
		return tailMsg{id: id, lines: got}
	}
}

func (t *Tail) add(lines []string) {
	t.lines = append(t.lines, lines...)
	if over := len(t.lines) - t.keep; t.keep > 0 && over > 0 {
		t.lines = append([]string(nil), t.lines[over:]...)
	}
	t.bottom = t.bottom || t.view.AtBottom()
	t.view.SetContent(strings.Join(t.lines, "\n"))
	if t.bottom {
		t.view.GotoBottom()
	}
}

// Update takes the tail's own lines, and keys and the mouse for its
// viewport.
func (t *Tail) Update(msg tea.Msg) tea.Cmd {
	if m, ok := msg.(tailMsg); ok {
		if m.id != t.id {
			return nil
		}
		if m.ended {
			t.done = true
			return nil
		}
		t.add(m.lines)
		return t.wait()
	}
	var cmd tea.Cmd
	t.view, cmd = t.view.Update(msg)
	t.bottom = t.view.AtBottom()
	return cmd
}

// scroll moves the viewport a page down, by 1, or up, by -1.
func (t *Tail) scroll(by int) {
	if by > 0 {
		t.view.PageDown()
	} else {
		t.view.PageUp()
	}
	t.bottom = t.view.AtBottom()
}

// Lines are the lines the tail keeps.
func (t *Tail) Lines() []string { return t.lines }

// View draws the tail in width by height, or why it has nothing.
func (t *Tail) View(width, height int) string {
	if t.Err != nil {
		return faint.Render(t.Err.Error())
	}
	if t.view.Width != width || t.view.Height != height {
		t.view.Width, t.view.Height = width, height
		if t.bottom {
			t.view.GotoBottom()
		}
	}
	return t.view.View()
}

// Stop ends the follow.
func (t *Tail) Stop() {
	if t.stop != nil {
		t.stop()
	}
}
