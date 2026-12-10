// Package attach is how a front end follows a run another process, the
// runner, runs: it reads the run's events.jsonl from the start, follows it
// while the runner holds run.lock, and appends the front end's replies to
// replies.jsonl. It gives the front end the content.Reader that reads what
// the events point to. A run folder an older looprail wrote has no
// events.jsonl: Attach makes its events from its record, and takes no
// replies.
package attach

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// Front is a front end that follows a run through its events.
type Front interface {
	// Mode names the front end in the replies it appends, as std.
	Mode() string
	// Attached gives the front end the function that appends a reply, one
	// JSON object, to the run's replies.jsonl, and the reader of what the
	// events point to, in the run folder they name. It is called before
	// the first event.
	Attached(reply func(reply []byte) error, reader *content.Reader)
	// Event takes one line of the run's events as it was written, without
	// its newline, and the line decoded, or the error decoding it gave.
	Event(raw []byte, line events.Line, err error)
}

// Replaying is a Front told, before Attached, that the run folder it
// attaches to is replayed from its record: its events are made from the
// run's state as it is read, so a step's event need not come before the
// records its logs hold, nor name the step's output.log.
type Replaying interface {
	Replaying()
}

// Option changes how Attach follows a run.
type Option func(*options)

type options struct {
	// replayPoll is how often a replay reads the record again while a
	// process holds the run folder.
	replayPoll time.Duration
}

// ReplayPoll has a replay read the record of a run folder with no
// events.jsonl again every d while a process holds it, in place of every
// 500ms. A d of zero or less keeps 500ms.
func ReplayPoll(d time.Duration) Option {
	return func(o *options) {
		if d > 0 {
			o.replayPoll = d
		}
	}
}

// optionsOf is what opts make of the defaults.
func optionsOf(opts []Option) options {
	o := options{replayPoll: replayPoll}
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// Attach hands front every event of the run in dir, from the first, until
// the runner is gone and every line is read, or ctx ends. When the runner
// started in a folder of its own and went on in the run folder, Attach goes
// on reading there, so front sees one stream. A run folder with no
// events.jsonl is replayed from its record, as replay says.
func Attach(ctx context.Context, dir string, front Front, opts ...Option) error {
	o := optionsOf(opts)
	reader := content.Open(dir)
	if legacy(ctx, dir) {
		if r, ok := front.(Replaying); ok {
			r.Replaying()
		}
		front.Attached(func([]byte) error { return ErrNoReplies }, reader)
		return replay(ctx, dir, front, o.replayPoll)
	}
	var mu sync.Mutex
	current := dir
	front.Attached(func(reply []byte) error {
		mu.Lock()
		at := current
		mu.Unlock()
		return rundir.AppendReply(at, front.Mode(), reply)
	}, reader)
	return each(ctx, dir, true, front.Event, func(moved string) {
		mu.Lock()
		current = moved
		mu.Unlock()
		reader.Move(moved)
	})
}

// each hands event every event of the run in dir, from the first, and
// moved each run folder the runner went on in. With live it waits for more
// while the runner lives; without, it stops at the end of what is written.
func each(ctx context.Context, dir string, live bool, event func(raw []byte, line events.Line, err error), moved func(dir string)) error {
	skip := 0
	for {
		if err := follow(ctx, dir, skip, live, event); err != nil {
			return err
		}
		m, ok, err := rundir.ReadMoved(dir)
		if err != nil || !ok {
			return err
		}
		dir, skip = m.Dir, m.Skip
		if moved != nil {
			moved(dir)
		}
	}
}

// follow hands event the events of dir after the first skip lines, while
// the runner there, when live, neither ended nor went on in another folder.
func follow(ctx context.Context, dir string, skip int, live bool, event func(raw []byte, line events.Line, err error)) error {
	r := rundir.ReadEvents(dir, func() bool {
		if !live || !rundir.Running(dir) {
			return false
		}
		_, moved, _ := rundir.ReadMoved(dir)
		return !moved
	})
	defer r.Close()
	for n := 0; ; n++ {
		raw, err := r.Next(ctx)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if n < skip {
			continue
		}
		line, err := events.Decode(raw)
		event(raw, line, err)
	}
}

// PassThrough is the front end that writes every line as it is, as run
// --std prints them.
type PassThrough struct {
	out      io.Writer
	mode     string
	attached chan struct{}
	reply    func([]byte) error
}

// NewPassThrough writes the lines to out, and names mode in its replies.
func NewPassThrough(out io.Writer, mode string) *PassThrough {
	return &PassThrough{out: out, mode: mode, attached: make(chan struct{})}
}

func (p *PassThrough) Mode() string { return p.mode }

func (p *PassThrough) Attached(reply func([]byte) error, _ *content.Reader) {
	p.reply = reply
	close(p.attached)
}

func (p *PassThrough) Event(raw []byte, _ events.Line, _ error) {
	p.out.Write(append(slices.Clip(raw), '\n'))
}

// Reply appends reply to the run's replies. It waits for Attach to begin.
func (p *PassThrough) Reply(reply []byte) error {
	<-p.attached
	return p.reply(reply)
}

// Read hands front every event of the run in dir written so far, from the
// first, as Attach does, and returns once it read them, whether the runner
// still writes more or not. A front end that goes on with Attach then
// skips the lines Read handed it. A run folder with no events.jsonl is
// replayed from its record as it is now, which a front end that goes on
// with Attach is handed again.
func Read(ctx context.Context, dir string, front Front) error {
	reader := content.Open(dir)
	if legacy(ctx, dir) {
		if r, ok := front.(Replaying); ok {
			r.Replaying()
		}
		front.Attached(func([]byte) error { return ErrNoReplies }, reader)
		return replayFrom(ctx, dir, front, replayPoll, false)
	}
	front.Attached(func([]byte) error { return ErrNoReplies }, reader)
	return each(ctx, dir, false, front.Event, reader.Move)
}
