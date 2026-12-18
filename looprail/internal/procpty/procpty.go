// Package procpty runs a command in a pseudo-terminal, as a harness's
// terminal sign-in needs: it keeps the last lines the command printed,
// stripped of terminal escapes, writes one line to it at a time, and
// reports its exit.
//
// The command leads a session and a process group of its own, whose
// terminal is the pseudo-terminal: Kill ends the whole group, and when
// looprail dies the terminal hangs up, which ends it too.
//
// It imports nothing of looprail's.
package procpty

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/creack/pty"
)

// The size of the terminal: wide, so a link the command prints is not
// wrapped.
const (
	Cols = 400
	Rows = 60
)

// keep is how many lines a Proc keeps.
const keep = 200

// word is how many runes a typed line has at least for Tail to hide it
// inside other text too: a shorter one, such as the 1 of a menu, is hidden
// only where it stands as a word of its own.
const word = 4

// typed is a line WriteLine typed, and the number of the line of output it
// was typed on, counted from the command's first.
type typed struct {
	text string
	from int
}

// Proc is a command running in a pseudo-terminal.
type Proc struct {
	cmd *exec.Cmd
	tty *os.File

	mu      sync.Mutex
	lines   []string
	gone    int
	partial string
	cr      bool
	links   []string
	hide    []typed
	changed chan struct{}

	done chan struct{}
	err  error
}

// Start runs argv in dir with env, its stdin, stdout and stderr the
// terminal.
func Start(argv, env []string, dir string) (*Proc, error) {
	if len(argv) == 0 {
		return nil, errors.New("no command to run")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env, cmd.Dir = env, dir
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: Cols, Rows: Rows})
	if err != nil {
		return nil, err
	}
	p := &Proc{cmd: cmd, tty: tty, changed: make(chan struct{}, 1), done: make(chan struct{})}
	read := make(chan struct{})
	go func() {
		defer close(read)
		p.read()
	}()
	go func() {
		p.err = cmd.Wait()
		// The terminal reads to its end once the command and what it
		// started have let it go; a child left holding it is not waited
		// for long.
		select {
		case <-read:
		case <-time.After(time.Second):
		}
		close(p.done)
		p.notify()
	}()
	return p, nil
}

func (p *Proc) read() {
	buf := make([]byte, 4096)
	var s stripper
	for {
		n, err := p.tty.Read(buf)
		if n > 0 {
			text, links := s.write(buf[:n])
			p.add(text, links)
		}
		if err != nil {
			return
		}
	}
}

func (p *Proc) add(text string, links []string) {
	p.mu.Lock()
	for _, r := range text {
		switch r {
		case '\n':
			p.lines = append(p.lines, p.partial)
			p.partial, p.cr = "", false
		case '\r':
			// A carriage return the command does not follow with a line
			// feed redraws the line: what comes next replaces it.
			p.cr = true
		case '\b':
			if p.partial != "" {
				p.partial = p.partial[:len(p.partial)-1]
			}
		default:
			if p.cr {
				p.partial, p.cr = "", false
			}
			p.partial += string(r)
		}
	}
	if len(p.lines) > keep {
		p.gone += len(p.lines) - keep
		p.lines = p.lines[len(p.lines)-keep:]
	}
	p.links = append(p.links, links...)
	p.mu.Unlock()
	p.notify()
}

func (p *Proc) notify() {
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

// Changed has a value each time the command printed since it was last
// read, and once it exited.
func (p *Proc) Changed() <-chan struct{} { return p.changed }

// Tail is the last n lines the command printed, the line it is printing
// last, each with what WriteLine typed replaced by *** from the line it was
// typed on: lines printed before it, such as the prompt's link, stay whole.
func (p *Proc) Tail(n int) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	all := append([]string(nil), p.lines...)
	if strings.TrimSpace(p.partial) != "" {
		all = append(all, p.partial)
	}
	first := p.gone
	for len(all) > 0 && strings.TrimSpace(all[0]) == "" {
		all, first = all[1:], first+1
	}
	if len(all) > n {
		first += len(all) - n
		all = all[len(all)-n:]
	}
	for i, l := range all {
		all[i] = p.hidden(l, first+i)
	}
	return all
}

// Links are the links the command printed as terminal hyperlinks, which
// Tail leaves out.
func (p *Proc) Links() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.links...)
}

// hidden is line number at of the output, with each line typed on it or
// before it replaced by ***.
func (p *Proc) hidden(l string, at int) string {
	for _, h := range p.hide {
		if at >= h.from {
			l = hide(l, h.text)
		}
	}
	return l
}

// hide is l with each h in it replaced by ***: everywhere for an h of at
// least word runes, and only where it stands as a word of its own for a
// shorter one.
func hide(l, h string) string {
	if utf8.RuneCountInString(h) >= word {
		return strings.ReplaceAll(l, h, "***")
	}
	var b strings.Builder
	for {
		i := strings.Index(l, h)
		if i < 0 {
			break
		}
		before, _ := utf8.DecodeLastRuneInString(l[:i])
		after, _ := utf8.DecodeRuneInString(l[i+len(h):])
		b.WriteString(l[:i])
		if apart(before) && apart(after) {
			b.WriteString("***")
		} else {
			b.WriteString(h)
		}
		l = l[i+len(h):]
	}
	return b.String() + l
}

// apart says r, the rune next to a typed line, or RuneError at the line's
// end, does not run on into it as a letter or a digit would.
func apart(r rune) bool {
	return r == utf8.RuneError || !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// WriteLine types line, and Enter, into the terminal. The terminal may
// echo it, and the command print it again: Tail shows it as *** on the
// line it was typed on and every line after.
func (p *Proc) WriteLine(line string) error {
	line = strings.TrimRight(line, "\r\n")
	p.mu.Lock()
	if strings.TrimSpace(line) != "" {
		p.hide = append(p.hide, typed{text: line, from: p.gone + len(p.lines)})
	}
	p.mu.Unlock()
	_, err := io.WriteString(p.tty, line+"\r")
	return err
}

// Done is closed once the command exited.
func (p *Proc) Done() <-chan struct{} { return p.done }

// Err is how the command exited, once Done is closed: nil for 0.
func (p *Proc) Err() error {
	<-p.done
	return p.err
}

// Kill ends the command's process group, and lets the terminal go.
func (p *Proc) Kill() {
	if p.cmd.Process != nil {
		syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
	}
	p.tty.Close()
}

// stripper drops the terminal escapes of a stream, which may split one
// across writes, and keeps the targets of its hyperlinks.
type stripper struct {
	pending []byte
}

var (
	csi   = regexp.MustCompile(`^\x1b\[[0-?]*[ -/]*[@-~]`)
	osc   = regexp.MustCompile(`^\x1b\]([^\x07\x1b]*)(\x07|\x1b\\)`)
	other = regexp.MustCompile(`^\x1b[ -/]*[0-~]`)
)

func (s *stripper) write(b []byte) (string, []string) {
	in := append(s.pending, b...)
	s.pending = nil
	var out strings.Builder
	var links []string
	for i := 0; i < len(in); {
		if in[i] != 0x1b {
			if in[i] >= 0x20 || in[i] == '\n' || in[i] == '\r' || in[i] == '\b' || in[i] == '\t' {
				out.WriteByte(in[i])
			}
			i++
			continue
		}
		rest := in[i:]
		if m := osc.FindSubmatch(rest); m != nil {
			if target, ok := strings.CutPrefix(string(m[1]), "8;"); ok {
				if _, url, _ := strings.Cut(target, ";"); url != "" {
					links = append(links, url)
				}
			}
			i += len(m[0])
			continue
		}
		if m := csi.Find(rest); m != nil {
			i += len(m)
			continue
		}
		if m := other.Find(rest); m != nil {
			i += len(m)
			continue
		}
		if len(rest) < 4096 && incomplete(rest) {
			s.pending = append([]byte(nil), rest...)
			break
		}
		i++
	}
	return out.String(), links
}

// incomplete says b, which starts with an escape, may be one cut short.
func incomplete(b []byte) bool {
	if len(b) < 2 {
		return true
	}
	switch b[1] {
	case '[':
		return !csi.Match(b)
	case ']':
		return !osc.Match(b)
	}
	return false
}

// Strip is text with its terminal escapes dropped.
func Strip(text string) string {
	var s stripper
	out, _ := s.write([]byte(text))
	return out
}
