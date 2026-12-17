package flow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	protocol "github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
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
