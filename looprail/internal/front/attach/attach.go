// Package attach is how a front end follows a run another process, the
// runner, runs: it reads the run's events.jsonl from the start, follows it
// while the runner holds run.lock, and appends the front end's replies to
// replies.jsonl. It gives the front end the content.Reader that reads what
// the events point to. A run folder an older looprail wrote has no
// events.jsonl, and Attach refuses it.
//
// A front end that follows a runner wraps itself in an Adapter, which
// applies each event to a front/model Run and hands the model, the change
// and the content reader on. The Adapter lives here, so the model never
// reaches internal/run/ through front/content.
package attach

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// ErrNoEvents is what Attach fails with on a run folder an older looprail
// wrote: one that holds a state.json and no events.jsonl.
var ErrNoEvents = errors.New("an older looprail wrote this run folder; it has no events.jsonl")

// moveWait is how long Attach waits for the events of a run folder a
// runner holds that has a state.json and no events.jsonl yet: the runner
// writes its record a moment before it moves its events in.
const moveWait = 2 * time.Second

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

// Option changes how Attach follows a run.
type Option func(*options)

type options struct {
	caught func()
}

// Caught has Attach call f once, as soon as front was handed every event
// written so far: when it waits for the runner's next line, or once it
// read the last. An Attach that fails before it caught up never calls f,
// so its caller learns of the end, and why, only from what Attach returns.
func Caught(f func()) Option {
	return func(o *options) { o.caught = f }
}

// optionsOf is what opts make of the defaults.
func optionsOf(opts []Option) options {
	o := options{caught: func() {}}
	for _, opt := range opts {
		opt(&o)
	}
	o.caught = sync.OnceFunc(o.caught)
	return o
}

// Attach hands front every event of the run in dir, from the first, until
// the runner is gone and every line is read, or ctx ends. When the runner
// started in a folder of its own and went on in the run folder, Attach goes
// on reading there, so front sees one stream. A run folder an older
// looprail wrote, with a state.json and no events.jsonl, fails at once.
func Attach(ctx context.Context, dir string, front Front, opts ...Option) (err error) {
	o := optionsOf(opts)
	defer func() {
		if err == nil {
			o.caught()
		}
	}()
	if err = hasEvents(ctx, dir); err != nil {
		return err
	}
	reader := content.Open(dir)
	var mu sync.Mutex
	current := dir
	front.Attached(func(reply []byte) error {
		mu.Lock()
		at := current
		mu.Unlock()
		return rundir.AppendReply(at, front.Mode(), reply)
	}, reader)
	return each(ctx, dir, true, front.Event, o.caught, func(moved string) {
		mu.Lock()
		current = moved
		mu.Unlock()
		reader.Move(moved)
	})
}

// hasEvents fails with ErrNoEvents when dir holds a state.json and no
// events.jsonl. While a runner holds dir it waits up to moveWait for the
// runner to move its events in; else it fails at once.
func hasEvents(ctx context.Context, dir string) error {
	if !isFile(filepath.Join(dir, rundir.StateFile)) {
		return nil
	}
	deadline := time.Now().Add(moveWait)
	for !isFile(filepath.Join(dir, rundir.EventsFile)) {
		if !rundir.Running(dir) || time.Now().After(deadline) {
			return ErrNoEvents
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return nil
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// each hands event every event of the run in dir, from the first, and
// moved each run folder the runner went on in. With live it waits for more
// while the runner lives, and calls idle, unless it is nil, each time it
// read every line written; without, it stops at the end of what is written.
func each(ctx context.Context, dir string, live bool, event func(raw []byte, line events.Line, err error), idle func(), moved func(dir string)) error {
	skip := 0
	for {
		if err := follow(ctx, dir, skip, live, event, idle); err != nil {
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
func follow(ctx context.Context, dir string, skip int, live bool, event func(raw []byte, line events.Line, err error), idle func()) error {
	r := rundir.ReadEvents(dir, func() bool {
		if !live || !rundir.Running(dir) {
			return false
		}
		_, moved, _ := rundir.ReadMoved(dir)
		return !moved
	})
	r.Idle = idle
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
