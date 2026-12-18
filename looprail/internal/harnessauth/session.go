package harnessauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/procpty"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// StateUnknown is a harness a check could not tell of: it did not start,
// offers no way to sign in, or failed another way. Its step goes on, and
// fails as it starts if it must.
const StateUnknown = "unknown"

// checkWait bounds one check of a harness.
const checkWait = time.Minute

// terminalLines is how many of a terminal method's last lines the form
// shows.
const terminalLines = 12

// Options are what a Session checks and signs in with.
type Options struct {
	Store Store
	// Ask shows the authorize form. Nil, nobody can be asked: a sign-in
	// fails with a NeedError.
	Ask Asker
	// File says, on the form, whose harnesses these are.
	File string
	// Env is the environment the harnesses start with, nil for
	// looprail's. Cwd is where they start, "" for the current folder.
	Env []string
	Cwd string
	// Recheck checks each harness, also one whose record is fresh, and
	// one that offers no way to sign in.
	Recheck bool
}

// Status is what a check found of a harness.
type Status struct {
	Harness
	// State is StateSignedIn, StateNeeded, StateUnconfirmed or
	// StateUnknown.
	State string
	// Methods are the ways it offers to sign in, once it was started.
	Methods []harness.AuthMethod
	// Agent and Version are what it gave in initialize, once started.
	Agent, Version string
	// Err is why the state is unknown.
	Err error
}

// NeedError is a sign-in nobody can be asked for.
type NeedError struct {
	// Harnesses names each harness, with its agents.
	Harnesses []string
}

func (e *NeedError) Error() string {
	return e.Reason() + ": sign in with looprail login, or run it attended"
}

// Reason says which harnesses need a sign-in nobody can give.
func (e *NeedError) Reason() string {
	return "nobody can sign in to " + strings.Join(e.Harnesses, ", ")
}

var (
	errRetry  = errors.New("a sign-in again was asked for")
	errSkip   = errors.New("the harness was skipped")
	errPicked = errors.New("a method was picked")
)

// askError is an Asker that could not ask: nobody answers the form.
type askError = mcpauth.AskError

// failure is a sign-in that ended with the harness still not signed in,
// which the form says plainly.
type failure struct{ msg string }

func (e *failure) Error() string { return e.msg }

// Session is the checks and sign-ins of the harnesses of one run, and of
// the looprails it runs.
type Session struct {
	opts Options
	*shared
}

// shared is what the sessions With makes share: what each check found,
// the harnesses skipped, and the one form that shows at a time.
type shared struct {
	mu      sync.Mutex
	checked map[string]Status
	skipped map[string]bool
	// forms lets one form show at a time: a harness two steps found
	// refusing is signed in to once.
	forms sync.Mutex
}

// New is a Session with opts.
func New(opts Options) *Session {
	return &Session{opts: opts, shared: &shared{checked: map[string]Status{}, skipped: map[string]bool{}}}
}

// With is a session that asks with ask, for the file file, and shares
// what s found and was told, as a looprail step's run does its parent's.
func (s *Session) With(ask Asker, file string) *Session {
	opts := s.opts
	opts.Ask, opts.File = ask, file
	return &Session{opts: opts, shared: s.shared}
}

// Asks says the session has a person to ask.
func (s *Session) Asks() bool { return s.opts.Ask != nil }

func (s *Session) env() []string {
	if s.opts.Env != nil {
		return s.opts.Env
	}
	return os.Environ()
}

// Skipped says a person skipped the harness argv starts in this session:
// its agents run on their other rows.
func (s *Session) Skipped(argv []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.skipped[Key(argv)]
}

// Check checks each harness at once: one whose record is fresh is signed
// in with no start, and each other is started to see whether it takes a
// session. The session remembers what it found.
func (s *Session) Check(ctx context.Context, hs []Harness) []Status {
	out := make([]Status, len(hs))
	var wg sync.WaitGroup
	for i, h := range hs {
		wg.Go(func() { out[i] = s.check(ctx, h) })
	}
	wg.Wait()
	return out
}

func (s *Session) check(ctx context.Context, h Harness) Status {
	key := h.Key()
	s.mu.Lock()
	st, ok := s.checked[key]
	s.mu.Unlock()
	if ok {
		st.Harness = h
		return st
	}
	rec, _ := s.opts.Store.Load(key)
	if !s.opts.Recheck && rec.Fresh(time.Now()) {
		st = Status{Harness: h, State: rec.State, Agent: rec.Agent, Version: rec.Version}
	} else {
		st = s.probe(ctx, h, s.opts.Recheck)
	}
	s.mu.Lock()
	s.checked[key] = st
	s.mu.Unlock()
	return st
}

// probe starts h to sign in, and opens a session to see whether it takes
// one, unless it offers no way to sign in and always is not set: looprail
// can do nothing for it then. A session it takes proves it signed in only
// as Store.Opened says: a harness that tells only at a prompt is
// unconfirmed. What it finds is noted in h's record.
func (s *Session) probe(ctx context.Context, h Harness, always bool) Status {
	st := Status{Harness: h, State: StateUnknown}
	ctx, cancel := context.WithTimeout(ctx, checkWait)
	defer cancel()
	sess, err := harness.Start(ctx, harness.Spec{Command: h.Command, Env: s.env(), Cwd: s.opts.Cwd, AuthOnly: true})
	if err != nil {
		st.Err = err
		return st
	}
	defer sess.Close()
	st.Methods, st.Agent, st.Version = Usable(sess.AuthMethods), sess.Agent, sess.Version
	if len(st.Methods) == 0 && !always {
		st.Err = errors.New("the harness offers no way to sign in")
		return st
	}
	err = sess.CheckSession(ctx)
	switch {
	case err == nil:
		st.State, err = s.opts.Store.Opened(h.Command, st.Agent, st.Version, len(st.Methods) == 0)
		if err != nil {
			st.State = StateUnconfirmed
		}
	case harness.IsAuthRequired(err):
		st.State = StateNeeded
		s.opts.Store.Refused(h.Command, st.Agent, st.Version)
	default:
		st.Err = err
	}
	return st
}

// Refused notes that the harness argv starts refused a step's session or
// prompt for want of a sign-in, so a check finds it needed until it is
// signed in again.
func (s *Session) Refused(argv []string) {
	s.Forget(argv)
	s.opts.Store.Note(argv, StateNeeded, "", "")
}

// Forget drops what the session found of the harness argv starts, so the
// next check starts it again.
func (s *Session) Forget(argv []string) {
	s.mu.Lock()
	delete(s.checked, Key(argv))
	s.mu.Unlock()
}

// Logout signs the harness out, through ACP's logout where it offers one,
// and forgets its record. It says whether the harness offered logout.
func (s *Session) Logout(ctx context.Context, h Harness) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, checkWait)
	defer cancel()
	sess, err := harness.Start(ctx, harness.Spec{Command: h.Command, Env: s.env(), Cwd: s.opts.Cwd, AuthOnly: true})
	if err != nil {
		return false, err
	}
	defer sess.Close()
	offered := sess.CanLogout
	if offered {
		if err := sess.Logout(ctx); err != nil {
			return true, err
		}
	}
	s.Forget(h.Command)
	return offered, s.opts.Store.Remove(h.Key())
}

// formIDs numbers the forms of the process.
var formIDs atomic.Int64

// SignIn asks a person to sign in to each of hs, one at a time, on one
// form, which step names: "" before the steps. A harness another sign-in
// of this process or another one signed in to meanwhile is left out. It
// returns nil once each is signed in or skipped; Skipped says which.
func (s *Session) SignIn(ctx context.Context, hs []Harness, step string) error {
	if s.opts.Ask == nil {
		names := make([]string, len(hs))
		for i, h := range hs {
			names[i] = h.Label()
		}
		return &NeedError{Harnesses: names}
	}
	asked := time.Now()
	s.forms.Lock()
	defer s.forms.Unlock()
	var need []*entry
	for _, h := range hs {
		if s.Skipped(h.Command) || s.signedInSince(h, asked) {
			continue
		}
		need = append(need, &entry{h: h})
	}
	if len(need) == 0 {
		return nil
	}
	f := &liveForm{started: asked}
	f.form = events.Authorize{Event: "authorize", ID: fmt.Sprintf("authorize-harness-%d", formIDs.Add(1)), File: s.opts.File, Step: step, Servers: []events.AuthorizeServer{}}
	for _, e := range need {
		f.form.Harnesses = append(f.form.Harnesses, events.AuthorizeHarness{Name: e.h.Name, Command: e.h.Command, Agents: e.h.Agents, State: events.AuthorizePending, Hint: Hint(e.h.Command), Skippable: e.h.Skippable})
	}
	in, err := newIntake(f.take)
	if err != nil {
		return err
	}
	defer in.close()
	f.form.Intake = in.addr
	p := present(ctx, s.opts.Ask, f.snapshot())
	f.p = p
	defer s.opts.Ask.Authorized(f.form.ID)
	defer p.stop()
	for i, e := range need {
		if err := s.signInEntry(ctx, f, i, e); err != nil {
			return err
		}
	}
	return nil
}

// signedInSince says the record of h says it was signed in after t.
func (s *Session) signedInSince(h Harness, t time.Time) bool {
	rec, _ := s.opts.Store.Load(h.Key())
	return rec != nil && rec.State == StateSignedIn && rec.SignedIn.After(t)
}

// signInEntry signs in to e until it is signed in or skipped, the form
// staying on a failure until the person tries again, skips or cancels.
func (s *Session) signInEntry(ctx context.Context, f *liveForm, i int, e *entry) error {
	err := s.signInOne(ctx, f, i, e)
	for {
		var cannot *askError
		switch {
		case err == nil:
			f.settle(i, events.AuthorizeSignedIn, "")
			s.mu.Lock()
			s.checked[e.h.Key()] = Status{Harness: e.h, State: StateSignedIn}
			s.mu.Unlock()
			return nil
		case errors.Is(err, errSkip):
			f.settle(i, events.AuthorizeSkipped, "")
			s.mu.Lock()
			s.skipped[e.h.Key()] = true
			s.mu.Unlock()
			return nil
		case errors.Is(err, ErrDeclined), errors.As(err, &cannot), ctx.Err() != nil:
			return err
		case errors.Is(err, errRetry), errors.Is(err, errPicked):
			err = s.signInOne(ctx, f, i, e)
			continue
		}
		f.settle(i, events.AuthorizeFailed, say(e, err))
		err = s.while(ctx, f, e, func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}, nil)
	}
}

// say is why e's sign-in failed, as the form shows it.
func say(e *entry, err error) string {
	var f *failure
	if errors.As(err, &f) {
		return f.msg
	}
	return err.Error() + ". Or sign in outside looprail: " + Hint(e.h.Command)
}

// entry is one harness of a form, and the method a person picked for it.
type entry struct {
	h       Harness
	method  string
	methods []harness.AuthMethod
	// tries counts the sign-ins started: one after the first may find the
	// harness signed in another way, as in a terminal of its own.
	tries int
}

// signInOne signs in to e once, under its record's lock: a sign-in another
// process ended meanwhile ends it once the harness takes a session.
func (s *Session) signInOne(ctx context.Context, f *liveForm, i int, e *entry) error {
	var unlock func()
	err := s.while(ctx, f, e, func(ctx context.Context) error {
		var err error
		unlock, err = s.opts.Store.Lock(ctx, e.h.Key(), func() {
			f.settle(i, events.AuthorizeWaiting, "another looprail process signs in to this harness; this run waits for it")
		})
		return err
	}, nil)
	if unlock != nil {
		defer unlock()
	}
	if err != nil {
		return err
	}
	e.tries++
	if e.tries > 1 || s.signedInSince(e.h, f.started) {
		s.Forget(e.h.Command)
		if st := s.probe(ctx, e.h, true); st.State == StateSignedIn {
			return nil
		}
	}
	f.settle(i, events.AuthorizeOpen, "")
	sh, err := newShim()
	if err != nil {
		return err
	}
	defer sh.close()
	env := sh.env(s.env())
	var stderr lockedBuffer
	sess, err := harness.Start(ctx, harness.Spec{Command: e.h.Command, Env: env, Cwd: s.opts.Cwd, AuthOnly: true, Stderr: &stderr})
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if done {
			sess.Close()
		} else {
			sess.Kill()
		}
	}()
	e.methods = Usable(sess.AuthMethods)
	f.methods(i, e.methods)
	if len(e.methods) == 0 {
		return &failure{msg: "the harness offers no way to sign in that looprail can run. Sign in outside looprail: " + Hint(e.h.Command)}
	}
	m, err := s.pick(ctx, f, i, e)
	if err != nil {
		return err
	}
	f.open(i, m.ID)
	switch m.Type {
	case harness.AuthAgent:
		err = s.agentMethod(ctx, f, i, e, sess, m, sh, &stderr)
	default:
		err = s.terminalMethod(ctx, f, i, e, m, sh, env)
	}
	if err != nil {
		return err
	}
	if m.Type == harness.AuthAgent {
		err = sess.CheckSession(ctx)
	} else {
		// The login command ended well. A session the harness then takes
		// is all looprail can see of it: one that tells only at a prompt,
		// unconfirmed, counts as signed in by the sign-in.
		s.Forget(e.h.Command)
		st := s.probe(ctx, e.h, true)
		err = st.Err
		if st.State == StateNeeded {
			err = &harness.AuthRequiredError{Err: errors.New("session/new refused")}
		}
	}
	if harness.IsAuthRequired(err) {
		return &failure{msg: notTaken(m) + " Sign in outside looprail: " + Hint(e.h.Command)}
	}
	if err != nil {
		return err
	}
	done = true
	now := time.Now().UTC()
	return s.opts.Store.Save(&Record{Command: e.h.Command, Agent: sess.Agent, Version: sess.Version, Method: m.ID, State: StateSignedIn, SignedIn: now, Checked: now})
}

// notTaken says a method ended with the harness still refusing a session.
func notTaken(m harness.AuthMethod) string {
	what := m.Name
	if m.Description != "" {
		what = m.Description
	}
	return fmt.Sprintf("The harness still refuses a session after %q, so it signed nothing in.", what)
}

// pick is the method e signs in with: the one picked, the only one, else
// the one a person picks on the form.
func (s *Session) pick(ctx context.Context, f *liveForm, i int, e *entry) (harness.AuthMethod, error) {
	for {
		if j := slices.IndexFunc(e.methods, func(m harness.AuthMethod) bool { return m.ID == e.method }); j >= 0 {
			return e.methods[j], nil
		}
		if len(e.methods) == 1 {
			return e.methods[0], nil
		}
		f.settle(i, events.AuthorizeChoose, "")
		err := s.while(ctx, f, e, func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}, nil)
		if !errors.Is(err, errPicked) {
			return harness.AuthMethod{}, err
		}
	}
}

// agentMethod signs in with an agent method: authenticate, while the link
// the harness opens or prints shows on the form.
func (s *Session) agentMethod(ctx context.Context, f *liveForm, i int, e *entry, sess *harness.Session, m harness.AuthMethod, sh *shim, stderr *lockedBuffer) error {
	look := func() {
		links := append(sh.links(), findLinks(stderr.String())...)
		if len(links) > 0 {
			f.link(i, links[0], nil)
		}
	}
	err := s.while(ctx, f, e, func(ctx context.Context) error {
		return sess.Authenticate(ctx, m.ID)
	}, look)
	if err != nil && !isAnswer(err) && ctx.Err() == nil {
		return fmt.Errorf("the harness's sign-in failed: %w", err)
	}
	return err
}

// terminalMethod signs in with a terminal method: its command runs in a
// pseudo-terminal whose last lines show on the form, and into which an
// input is typed.
func (s *Session) terminalMethod(ctx context.Context, f *liveForm, i int, e *entry, m harness.AuthMethod, sh *shim, env []string) error {
	proc, err := procpty.Start(m.TerminalArgv(e.h.Command), m.TerminalEnv(env), s.opts.Cwd)
	if err != nil {
		return fmt.Errorf("running the harness's login command: %w", err)
	}
	f.setPTY(proc)
	defer f.setPTY(nil)
	defer proc.Kill()
	look := func() {
		lines := proc.Tail(terminalLines)
		links := append(append(sh.links(), proc.Links()...), findLinks(strings.Join(lines, "\n"))...)
		link := ""
		if len(links) > 0 {
			link = links[0]
		}
		f.link(i, link, lines)
	}
	err = s.while(ctx, f, e, func(ctx context.Context) error {
		select {
		case <-proc.Done():
			return proc.Err()
		case <-ctx.Done():
			return ctx.Err()
		}
	}, look)
	if err != nil && !isAnswer(err) && ctx.Err() == nil {
		return fmt.Errorf("the harness's login command failed (%w)", err)
	}
	return err
}

func isAnswer(err error) bool {
	var cannot *askError
	return errors.Is(err, ErrDeclined) || errors.Is(err, errRetry) || errors.Is(err, errSkip) || errors.Is(err, errPicked) || errors.As(err, &cannot)
}

// while runs work while the form takes the person's answers, calling tick
// now and then and once work ends. An answer that ends the sign-in, a
// cancel, retry, skip or method, stops work and is its error.
func (s *Session) while(ctx context.Context, f *liveForm, e *entry, work func(ctx context.Context) error, tick func()) error {
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- work(wctx) }()
	t := time.NewTicker(150 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case err := <-done:
			if tick != nil {
				tick()
			}
			return err
		case <-t.C:
			if tick != nil {
				tick()
			}
		case c := <-f.p.answers:
			if err := f.answered(ctx, e, c); err != nil {
				cancel()
				<-done
				return err
			}
		case err := <-f.p.cannot:
			cancel()
			<-done
			return err
		}
	}
}

// lockedBuffer keeps a harness's output, which arrives from more than one
// goroutine.
type lockedBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len() > 1<<20 {
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

var _ io.Writer = (*lockedBuffer)(nil)
