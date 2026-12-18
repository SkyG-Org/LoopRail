package harnessauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
)

// DirName is the folder of the records, in the auth folder beside the
// grants.
const DirName = "harnesses"

// Dir is the records folder of the auth folder auth, as mcpauth.Dir names
// it.
func Dir(auth string) string {
	return filepath.Join(auth, DirName)
}

// The states of a record.
const (
	// StateSignedIn is a harness that took a session when it was checked.
	StateSignedIn = "signed-in"
	// StateNeeded is a harness that refused one for want of a sign-in.
	StateNeeded = "needed"
	// StateUnconfirmed is a harness that took a session, though that
	// proves no sign-in: it offers ways to sign in, was never seen to
	// refuse a session, and looprail did not sign it in. Such a harness,
	// as claude-agent-acp, tells only at a prompt whether it is signed in.
	StateUnconfirmed = "unconfirmed"
)

// FreshFor is how long a check that found a harness signed in, or took a
// session it cannot confirm, counts: a run checks it again after that.
const FreshFor = 12 * time.Hour

// Record is what looprail knows of a harness's sign-in: never a token,
// which stays in the harness's own store.
type Record struct {
	Command []string `json:"command"`
	// Agent and Version are the name and version the harness gave in
	// initialize.
	Agent   string `json:"agent,omitempty"`
	Version string `json:"version,omitempty"`
	// Method is the id of the method it was last signed in with through
	// looprail.
	Method   string    `json:"method,omitempty"`
	State    string    `json:"state"`
	SignedIn time.Time `json:"signed_in,omitzero"`
	Checked  time.Time `json:"checked,omitzero"`
	// RefusesSession says the harness was once seen to refuse a session
	// for want of a sign-in: it tells at session/new, so a session it
	// takes proves it signed in.
	RefusesSession bool `json:"refuses_session,omitempty"`
}

// Fresh says r found the harness signed in, or taking a session it cannot
// confirm, within FreshFor of now: a run need not start it to check.
func (r *Record) Fresh(now time.Time) bool {
	return r != nil && (r.State == StateSignedIn || r.State == StateUnconfirmed) && now.Sub(r.Checked) < FreshFor
}

// proves says a session the harness takes proves it signed in: it refused
// one before, or looprail signed it in and nothing refused it since.
func (r *Record) proves() bool {
	return r != nil && (r.RefusesSession || r.State == StateSignedIn && r.Method != "")
}

// Key is the record of the harness argv starts: one per command.
func Key(argv []string) string {
	sum := sha256.Sum256([]byte(strings.Join(argv, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// Store is the records folder: one file per harness, readable by the owner
// only.
type Store struct {
	Dir string
}

// StoreIn is the store of the auth folder auth.
func StoreIn(auth string) Store {
	return Store{Dir: Dir(auth)}
}

// path is the file of the record key, named as the grants' are.
func (s Store) path(key string) string { return mcpauth.Store{Dir: s.Dir}.File(key) }

// Load reads the record key, nil when there is none.
func (s Store) Load(key string) (*Record, error) {
	b, err := os.ReadFile(s.path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r Record
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("the record in %s: %w", s.path(key), err)
	}
	return &r, nil
}

// Save keeps r as the record of its command.
func (s Store) Save(r *Record) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(s.Dir, 0o700); err != nil {
		return err
	}
	return fsx.Replace(s.path(Key(r.Command)), append(b, '\n'), fsx.Options{Mode: 0o600, Sync: true})
}

// Note keeps what a check found of the harness argv starts: state, and the
// agent and version it gave. A harness found signed in keeps when it was
// signed in, or takes now when it was not before.
func (s Store) Note(argv []string, state, agent, version string) error {
	return s.note(argv, state, agent, version, nil)
}

// Refused notes that the harness argv starts refused a session for want of
// a sign-in, as session/new, so a session it takes later proves it signed
// in.
func (s Store) Refused(argv []string, agent, version string) error {
	return s.note(argv, StateNeeded, agent, version, func(r *Record) { r.RefusesSession = true })
}

// Opened notes that the harness argv starts took a session, and is the
// state that proves: signed in when proved says the session proves it, as
// for a harness that offers no way to sign in, or the record does, else
// unconfirmed.
func (s Store) Opened(argv []string, agent, version string, proved bool) (string, error) {
	state := StateUnconfirmed
	err := s.note(argv, "", agent, version, func(r *Record) {
		if proved || r.proves() {
			state = StateSignedIn
		}
		r.State = state
		if state == StateSignedIn && r.SignedIn.IsZero() {
			r.SignedIn = r.Checked
		}
	})
	return state, err
}

func (s Store) note(argv []string, state, agent, version string, also func(*Record)) error {
	now := time.Now().UTC()
	r, err := s.Load(Key(argv))
	if err != nil || r == nil {
		r = &Record{}
	}
	r.Command, r.Checked = slices.Clone(argv), now
	if state != "" {
		r.State = state
	}
	if agent != "" {
		r.Agent, r.Version = agent, version
	}
	if state == StateSignedIn && r.SignedIn.IsZero() {
		r.SignedIn = now
	}
	if also != nil {
		also(r)
	}
	if r.State != StateSignedIn {
		r.SignedIn = time.Time{}
	}
	return s.Save(r)
}

// Remove forgets the record key.
func (s Store) Remove(key string) error {
	err := os.Remove(s.path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// All are the records kept, sorted by command.
func (s Store) All() ([]Record, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, e := range entries {
		key, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		r, err := s.Load(key)
		if err != nil || r == nil {
			continue
		}
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b Record) int {
		return strings.Compare(strings.Join(a.Command, " "), strings.Join(b.Command, " "))
	})
	return out, nil
}

// Lock takes the lock of the harness key, so one sign-in to it runs at a
// time across looprail processes, as mcpauth.Store.Lock does for a grant.
func (s Store) Lock(ctx context.Context, key string, busy func()) (func(), error) {
	return mcpauth.Store{Dir: s.Dir}.Lock(ctx, key, busy)
}
