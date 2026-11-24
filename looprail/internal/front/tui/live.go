package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

const (
	liveLines = 10
	liveEvery = 100 * time.Millisecond
)

// live is what one running unit did last: the end of what its agent thought
// and said, or the command it runs and the last lines that command wrote.
type live struct {
	step string
	item *int
	// says holds the last lines the agent thought or said, in the order they
	// came, and partial the line still streaming, of kind partialKind.
	says        []string
	partial     string
	partialKind engine.LiveKind
	// heading says whether the last chunk was thinking or saying.
	heading string
	command string
	logs    []string
	seq     uint64
}

// detail is the pane under the step list for the running unit heard from
// last.
type detail struct {
	name    string
	heading string
	lines   []string
	// wrap folds a long line instead of cutting it, for an agent's prose.
	wrap bool
}

func liveName(step string, item *int) string {
	if item == nil {
		return step
	}
	return fmt.Sprintf("%s[%d]", step, *item)
}

// Live keeps what a running unit does, for the pane under the step list. It
// makes TUI an engine.LiveObserver. A line from a unit that already ended is
// dropped.
func (t *TUI) Live(step string, item *int, kind engine.LiveKind, text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	name := liveName(step, item)
	l := t.live[name]
	if t.ended(step) {
		delete(t.live, name)
		return
	}
	if l == nil {
		if t.live == nil {
			t.live = map[string]*live{}
		}
		l = &live{step: step, item: item}
		t.live[name] = l
	}
	switch kind {
	case engine.LiveThought, engine.LiveMessage:
		l.say(kind, text)
	case engine.LiveCommand:
		l.command, l.logs = text, nil
	case engine.LiveLog, engine.LiveTool:
		if text != "" {
			l.logs = keep(append(l.logs, term.Cut(text)))
		}
	case engine.LiveFile:
		path, _, _ := strings.Cut(text, "\n")
		l.logs = keep(append(l.logs, term.Cut("file: "+path)))
	}
	l.trim()
	t.seq++
	l.seq = t.seq
	if t.prog != nil && time.Since(t.liveAt) >= liveEvery {
		t.liveAt = time.Now()
		t.refresh()
	}
}

var headings = map[engine.LiveKind]string{engine.LiveThought: "thinking", engine.LiveMessage: "saying"}

// say adds a chunk of what the agent thought or said. Switching between the
// two ends the line being streamed, so the lines stay in the order they came.
func (l *live) say(kind engine.LiveKind, text string) {
	if l.partial != "" && kind != l.partialKind {
		l.add(l.partial)
		l.partial = ""
	}
	l.partialKind, l.heading = kind, headings[kind]
	parts := strings.Split(l.partial+text, "\n")
	l.partial = parts[len(parts)-1]
	for _, p := range parts[:len(parts)-1] {
		l.add(p)
	}
}

func (l *live) add(line string) {
	if line = strings.TrimRight(line, "\r "); line != "" {
		l.says = keep(append(l.says, line))
	}
}

// trim holds the unit to the lines its pane shows, at most liveLines: what
// the agent thought and said once it has, which hides the command's logs,
// and the line still streaming among them.
func (l *live) trim() {
	if len(l.says) == 0 && l.partial == "" {
		return
	}
	l.logs = nil
	n := liveLines
	if l.partial != "" {
		n--
	}
	if len(l.says) > n {
		l.says = l.says[len(l.says)-n:]
	}
}

func keep(lines []string) []string {
	if len(lines) > liveLines {
		return lines[len(lines)-liveLines:]
	}
	return lines
}

// running says whether the unit is still running, in the step list or among
// a child run's steps.
func (t *TUI) running(l *live) bool {
	for _, s := range t.steps {
		if s.Name != l.step {
			continue
		}
		if l.item == nil {
			return s.Status == engine.Running
		}
		return *l.item < len(s.Items) && s.Items[*l.item].Status == engine.Running
	}
	for _, c := range t.children {
		if c.Step == l.step {
			return c.Status == engine.Running
		}
	}
	return false
}

// ended says whether the step of a unit, or the child run's step, is known
// and settled: not pending and not running. A step starts running before
// its units write anything, so a line after that is late.
func (t *TUI) ended(step string) bool {
	settled := func(status string) bool { return status != engine.Pending && status != engine.Running }
	for _, s := range t.steps {
		if s.Name == step {
			return settled(s.Status)
		}
	}
	for _, c := range t.children {
		if c.Step == step {
			return settled(c.Status)
		}
	}
	return false
}

// prune forgets the units that no longer run.
func (t *TUI) prune() {
	for name, l := range t.live {
		if !t.running(l) {
			delete(t.live, name)
		}
	}
}

// detail is the pane for the running unit heard from last, if any.
func (t *TUI) detail() *detail {
	var last *live
	for _, l := range t.live {
		if t.running(l) && (last == nil || l.seq > last.seq) {
			last = l
		}
	}
	if last == nil {
		return nil
	}
	d := &detail{name: liveName(last.step, last.item)}
	switch {
	case len(last.says) > 0 || last.partial != "":
		d.heading, d.wrap = last.heading, true
		d.lines = append(d.lines, last.says...)
		if strings.TrimSpace(last.partial) != "" {
			d.lines = append(d.lines, last.partial)
		}
	case last.command != "":
		d.heading = "$ " + strings.ReplaceAll(last.command, "\n", " ")
		d.lines = append(d.lines, last.logs...)
	default:
		d.lines = append(d.lines, last.logs...)
	}
	return d
}

// pane is what shows under everything else: the running unit heard from
// last, or the lines the run itself wrote when no unit is running, such as
// while the harnesses are checked before the first step.
func (s snapshot) pane() *detail {
	if s.detail != nil {
		return s.detail
	}
	if len(s.tail) > 0 {
		return &detail{name: "output", lines: s.tail}
	}
	return nil
}

// render is the pane as lines, fitted to width columns when width is above
// 0, with at most liveLines lines under its heading.
func (d *detail) render(width int, paint func(code, s string) string) []string {
	head := "▸ " + d.name
	if d.heading != "" {
		head += " — " + d.heading
	}
	out := []string{"", paint(cyan+bold, term.Fit(head, width))}
	var body []string
	for _, l := range d.lines {
		if d.wrap {
			body = append(body, term.Wrap(l, max(width-2, 0))...)
			continue
		}
		body = append(body, l)
	}
	for _, l := range keep(body) {
		out = append(out, paint(dim, term.Fit("  "+l, width)))
	}
	return out
}
