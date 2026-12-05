package userconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
)

// header opens a config file looprail writes first.
const header = `# Your own LoopRail settings. Must be readable and writable by you alone (mode 0600).
# Order for every setting: flag > environment variable > this file > built-in default.
# Change it by hand, or with: looprail config set <key> <value>
`

// Editor changes the text of the config file, key by key, so its comments
// and the order of its keys stay as they were.
type Editor struct {
	doc     *migrate.Doc
	touched []string
}

// Set gives name the value v, adding its table when the file has none.
func (e *Editor) Set(name string, v any) error {
	k, ok := Lookup(name)
	if !ok {
		return UnknownKey(name)
	}
	if n, isInt := v.(int); isInt {
		v = int64(n)
	}
	if err := k.Check(v); err != nil {
		return err
	}
	table := migrate.Key{k.Section()}
	if !e.doc.Has(table) {
		if err := e.doc.InsertTable(table); err != nil {
			return err
		}
	}
	if err := e.doc.Set(table.Add(k.Field()), v); err != nil {
		return err
	}
	e.touched = append(e.touched, name)
	return nil
}

// Unset takes name out of the file, when it is there.
func (e *Editor) Unset(name string) error {
	k, ok := Lookup(name)
	if !ok {
		return UnknownKey(name)
	}
	p := migrate.Key{k.Section(), k.Field()}
	if !e.doc.Has(p) {
		return nil
	}
	if err := e.doc.Remove(p); err != nil {
		return err
	}
	e.touched = append(e.touched, name)
	return nil
}

// Get is the value the file now gives name.
func (e *Editor) Get(name string) (any, bool) {
	k, ok := Lookup(name)
	if !ok {
		return nil, false
	}
	return e.doc.Get(migrate.Key{k.Section(), k.Field()})
}

// Update changes home's config file with change, holding the lock on
// ~/.looprail/config.lock, and returns the file as written. It never writes
// a file that fails the owner and mode check, does not parse, or is
// managed, and writes the change into the file a link leads to, so the
// link stays.
func Update(home string, change func(*Editor) error) (*File, error) {
	if home == "" {
		return nil, errors.New("there is no home folder to keep the config file in")
	}
	unlock, err := Lock(home)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", filepath.Join(home, dirName, lockName), err)
	}
	defer unlock()
	if err := update(home, change); err != nil {
		return nil, err
	}
	return Load(home)
}

// Create makes home's config file, with its header and at mode 0600, when
// there is none, so an editor opens a file only its owner can read. It
// refuses a managed file as Update does.
func Create(home string) (*File, error) {
	if home == "" {
		return nil, errors.New("there is no home folder to keep the config file in")
	}
	unlock, err := Lock(home)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", filepath.Join(home, dirName, lockName), err)
	}
	defer unlock()
	f, err := Load(home)
	switch {
	case err != nil:
		return f, err
	case f.Managed:
		return f, managedError(f)
	case !f.Exists:
		if err := checkNew(f); err != nil {
			return f, err
		}
		if err := writeAtomic(f.Resolved, []byte(header)); err != nil {
			return f, err
		}
		return Load(home)
	}
	return f, nil
}

// managedError says a managed file is never written.
func managedError(f *File) error {
	return &Error{Path: f.Shown, Problem: "is managed and read-only: root owns it, and looprail never writes it", Fix: "change it where it is managed, such as your nix configuration"}
}

// update is Update with the lock held.
func update(home string, change func(*Editor) error) error {
	f, err := Load(home)
	if err != nil {
		return err
	}
	if f.Managed {
		return managedError(f)
	}
	src := f.src
	if !f.Exists {
		src = []byte(header)
	}
	doc, err := migrate.Parse(fileName, src)
	if err != nil {
		return &Error{Path: f.Shown, Problem: err.Error()}
	}
	e := &Editor{doc: doc}
	if err := change(e); err != nil {
		return err
	}
	if len(e.touched) == 0 {
		return nil
	}
	if err := checkNew(f); err != nil {
		return err
	}
	out := doc.Bytes()
	values, err := decode(f.Shown, out)
	if err != nil {
		return fmt.Errorf("the change would break the file, so it was not written: %w", err)
	}
	if err := writeAtomic(f.Resolved, out); err != nil {
		return err
	}
	if slices.Contains(e.touched, "telemetry.enabled") {
		enabled, set := values["telemetry.enabled"].(bool)
		if err := mirrorTelemetry(home, !set || enabled); err != nil {
			// An older file telemetry cannot read keeps it off, so say so
			// rather than report a change that does not hold.
			shown := tilde(home, telemetryJSON(home))
			return &Error{Path: shown, Problem: "cannot be updated, so telemetry stays as it was: " + err.Error(), Fix: "rm " + shown + ", then run this again"}
		}
	}
	return nil
}

// Lock takes the lock every writer of the config file holds, and of
// telemetry's state file, which the move and the setter rewrite. It makes
// ~/.looprail when there is none. The returned func lets it go.
func Lock(home string) (func(), error) {
	dir := filepath.Join(home, dirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	fh, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(fh.Fd()), syscall.LOCK_EX); err != nil {
		fh.Close()
		return nil, err
	}
	return func() { fh.Close() }, nil
}

// writeAtomic replaces path whole: a temp file in its folder, at mode 0600
// before any content, synced, then renamed over it.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	err = tmp.Chmod(0o600)
	if err == nil {
		_, err = tmp.Write(data)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		os.Remove(name)
	}
	return err
}

// mirrorTelemetry keeps off in telemetry's state file the same as
// telemetry.enabled, so an older looprail stays off, and marks the file
// moved. A file that does not parse is written anew, as telemetry on did
// before the config file, so the setter can repair it.
func mirrorTelemetry(home string, enabled bool) error {
	path := telemetryJSON(home)
	state := map[string]any{}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if enabled {
			return nil
		}
	case err != nil:
		return err
	default:
		if json.Unmarshal(data, &state) != nil || state == nil {
			state = map[string]any{}
		}
	}
	state["off"] = !enabled
	state["migrated"] = true
	out, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(out, '\n'))
}
