package flow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	protocol "github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// signIn resolves the servers with auth the file's steps name, with the
// run's inputs, and has a person sign in to each with no grant that covers
// its scopes, through the front end's authorize form, before any step
// starts (LRP-0046). It returns nil for a file with none. Where nobody can
// be asked, a sign-in it needs fails the run, naming each server.
func signIn(ctx context.Context, cfg Config, inputs map[string]any) (*mcpauth.Session, error) {
	f := cfg.File
	if len(f.AuthServers()) == 0 {
		return nil, nil
	}
	servers, err := mcpauth.Resolve(f, inputs, os.LookupEnv)
	if err != nil {
		return nil, &SetupError{Err: fmt.Errorf("%s: %w", f.Path, err)}
	}
	var ask mcpauth.Asker
	if !cfg.Unattended && !cfg.NoSignIn {
		ask = askerOf(cfg.Front)
	}
	s, err := mcpauth.Open(ctx, servers, mcpauth.Options{Store: mcpauth.Store{Dir: authDir(cfg)}, Redirect: cfg.redirect, Ask: ask, File: f.Path})
	switch {
	case errors.Is(err, mcpauth.ErrDeclined):
		return nil, &SetupError{Err: protocol.ErrAuthorizeDeclined}
	case err != nil:
		return nil, &SetupError{Err: fmt.Errorf("signing in to the servers of %s: %w", f.Path, err)}
	}
	return s, nil
}

// askerOf is the front end that shows the authorize form, nil when there
// is none: a looprail step's run shows it through its parent's.
func askerOf(f Front) mcpauth.Asker {
	switch f := f.(type) {
	case prefixed:
		if askerOf(f.f) == nil {
			return nil
		}
		return f
	case mcpauth.Asker:
		return f
	}
	return nil
}

// authDir is where the run keeps its grants.
func authDir(cfg Config) string {
	if cfg.AuthDir != "" {
		return cfg.AuthDir
	}
	return mcpauth.Dir(rundir.SharedRunsDir())
}

// Authorize shows a child run's authorize form under the looprail step,
// as Ask does its questions.
func (p prefixed) Authorize(ctx context.Context, form protocol.Authorize) (protocol.AuthorizeChoice, error) {
	a := askerOf(p.f)
	if a == nil {
		<-ctx.Done()
		return protocol.AuthorizeChoice{}, ctx.Err()
	}
	form.Step = strings.TrimSuffix(p.prefix+form.Step, "/")
	return a.Authorize(ctx, form)
}

func (p prefixed) Authorized(id string) {
	if a := askerOf(p.f); a != nil {
		a.Authorized(id)
	}
}

// harnessSignIn checks each harness the file's agents run on, its
// operator's too, at once, and has a person sign in to each that refuses a
// session for want of a sign-in, through the front end's authorize form,
// before any step starts. A looprail step's run shares its parent's
// session, and asks under its step. Where nobody can be asked, it fails
// the run only when a named agent has no row on a harness that is not
// known to need a sign-in: the others move to their next row as their
// steps start.
func harnessSignIn(ctx context.Context, cfg Config) (*harnessauth.Session, error) {
	f := cfg.File
	var ask harnessauth.Asker
	if !cfg.Unattended && !cfg.NoSignIn {
		ask = askerOf(cfg.Front)
	}
	s := cfg.harnesses
	if s == nil {
		s = harnessauth.New(harnessauth.Options{Store: harnessauth.StoreIn(authDir(cfg))})
	}
	s = s.With(ask, f.Path)
	hs := harnessauth.Of(f)
	if len(hs) == 0 || cfg.runners[spec.KindAgent] != nil || cfg.runners[spec.KindAgentGate] != nil {
		return s, nil
	}
	var need []harnessauth.Harness
	statuses := s.Check(ctx, hs)
	for _, st := range statuses {
		if st.State == harnessauth.StateNeeded {
			need = append(need, st.Harness)
		}
	}
	if len(need) == 0 {
		return s, nil
	}
	if !s.Asks() {
		if stranded := strandedAgents(statuses); len(stranded) > 0 {
			return s, &SetupError{Err: fmt.Errorf("%s: %s, so no row of %s can run; sign in with looprail login %s, or run it attended", f.Path, (&harnessauth.NeedError{Harnesses: labels(need)}).Reason(), strings.Join(stranded, ", "), f.Path)}
		}
		return s, nil
	}
	err := s.SignIn(ctx, need, "")
	switch {
	case errors.Is(err, harnessauth.ErrDeclined):
		return s, &SetupError{Err: protocol.ErrAuthorizeDeclined}
	case err != nil:
		return s, &SetupError{Err: fmt.Errorf("signing in to the agent harnesses of %s: %w", f.Path, err)}
	}
	return s, nil
}

func labels(hs []harnessauth.Harness) []string {
	out := make([]string, len(hs))
	for i, h := range hs {
		out[i] = h.Label()
	}
	return out
}

// strandedAgents are the agents whose every row runs on a harness a check
// found needs a sign-in.
func strandedAgents(statuses []harnessauth.Status) []string {
	var agents []string
	ready := map[string]bool{}
	for _, st := range statuses {
		for _, a := range st.Agents {
			if !slices.Contains(agents, a) {
				agents = append(agents, a)
			}
			if st.State != harnessauth.StateNeeded {
				ready[a] = true
			}
		}
	}
	return slices.DeleteFunc(agents, func(a string) bool { return ready[a] })
}

// harnessAuth signs in, mid-run, to a harness that refused a step, as
// engine.HarnessAuth says.
type harnessAuth struct {
	s *harnessauth.Session
}

func (h harnessAuth) SignIn(ctx context.Context, r engine.Harness, step string) error {
	h.s.Refused(r.Command)
	return h.s.SignIn(ctx, []harnessauth.Harness{{Name: r.Name, Command: r.Command, Agents: []string{r.Agent}, Skippable: r.Skippable}}, step)
}

func (h harnessAuth) Skipped(command []string) bool { return h.s.Skipped(command) }
