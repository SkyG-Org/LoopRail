package userconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// The older files, one per feature, whose settings move into the config
// file.
func telemetryJSON(home string) string {
	return filepath.Join(home, dirName, "telemetry", "config.json")
}

func notifyJSON(home string) string { return filepath.Join(home, dirName, "notify", "config.json") }

// MovedSuffix ends the name of an older notify file once it is moved. It is
// kept, and never read.
const MovedSuffix = ".migrated"

// legacyFiles are the older files that still have something to move.
type legacyFiles struct {
	// telemetry is telemetry/config.json holding off, not yet marked
	// migrated. The file stays, as telemetry's state.
	telemetry bool
	// notify is notify/config.json, which passed its owner and mode check.
	notify bool
	// badEvents is the events value of notify/config.json when it is not
	// valid, and why. It is never copied: as before, it keeps notifications
	// off.
	badEvents    string
	badEventsErr error
}

func (l legacyFiles) any() bool { return l.telemetry || l.notify }

// readLegacy reads the older files. Until one is moved its values count as
// the config file's, so nothing changes when the move cannot be written.
func (f *File) readLegacy() {
	f.readLegacyTelemetry()
	f.readLegacyNotify()
}

func (f *File) readLegacyTelemetry() {
	path := telemetryJSON(f.Home)
	shown := tilde(f.Home, path)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var c struct {
		Off      bool `json:"off"`
		Migrated bool `json:"migrated"`
	}
	switch {
	case err != nil, json.Unmarshal(data, &c) != nil:
		// A file that cannot be read keeps telemetry off rather than guess.
		f.legacy["telemetry.enabled"] = legacyValue{false, shown}
	case c.Off && !c.Migrated:
		f.legacy["telemetry.enabled"] = legacyValue{false, shown}
		f.pending.telemetry = true
	}
}

func (f *File) readLegacyNotify() {
	path := notifyJSON(f.Home)
	shown := tilde(f.Home, path)
	data, err := readOwnLegacy(path, shown)
	var insecure *insecureLegacyError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return
	case errors.As(err, &insecure):
		f.Warnings = append(f.Warnings, insecure.Error())
		return
	}
	var c struct {
		Off     bool    `json:"off"`
		Events  *string `json:"events"`
		Detail  bool    `json:"detail"`
		Command string  `json:"command"`
	}
	if err != nil || json.Unmarshal(data, &c) != nil {
		// As before, a file that cannot be read keeps notifications off.
		f.legacy["notify.enabled"] = legacyValue{false, shown}
		return
	}
	if c.Off {
		f.legacy["notify.enabled"] = legacyValue{false, shown}
	}
	if c.Events != nil {
		if err := checkEvents(*c.Events); err != nil {
			// As before, events that are not valid keep notifications off,
			// unless the config file names its own events.
			f.pending.badEvents, f.pending.badEventsErr = *c.Events, err
			if _, has := f.values["notify.events"]; !has {
				f.legacy["notify.enabled"] = legacyValue{false, shown}
			}
		} else {
			f.legacy["notify.events"] = legacyValue{*c.Events, shown}
		}
	}
	if c.Detail {
		f.legacy["notify.detail"] = legacyValue{true, shown}
	}
	if strings.TrimSpace(c.Command) != "" {
		f.legacy["notify.command"] = legacyValue{c.Command, shown}
	}
	f.pending.notify = true
}

// insecureLegacyError is an older notify file that is ignored, as it could
// name a command someone else wrote: why, and how to fix it.
type insecureLegacyError struct {
	path, why, fix string
}

func (e *insecureLegacyError) Error() string {
	return fmt.Sprintf("ignoring %s, so the default notification settings apply: it %s; %s", e.path, e.why, e.fix)
}

// readOwnLegacy reads path when it is a regular file, not a symbolic link,
// owned by this user and open to nobody else.
func readOwnLegacy(path, shown string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	const fix = "remove it, and set it again with looprail config set"
	if fi.Mode()&fs.ModeSymlink != 0 {
		return nil, &insecureLegacyError{shown, "is a symbolic link", fix}
	}
	fh, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	if fi, err = fh.Stat(); err != nil {
		return nil, err
	}
	switch {
	case !fi.Mode().IsRegular():
		return nil, &insecureLegacyError{shown, "is not a regular file", fix}
	case owner(fi) != os.Getuid():
		return nil, &insecureLegacyError{shown, fmt.Sprintf("is owned by user id %d, not by you", owner(fi)), fix}
	case fi.Mode().Perm()&0o077 != 0:
		return nil, &insecureLegacyError{shown, fmt.Sprintf("has mode %04o, open to other users", fi.Mode().Perm()), "run chmod 600 " + shown}
	}
	return io.ReadAll(fh)
}

// Open is Load for a command that loads settings: before any setting is
// read, it moves what the older files hold into the config file, under the
// lock, and says so once on stderr, then says the file's warnings. A move
// that cannot be written, as in a read-only home or with a managed file,
// changes nothing and says nothing: the older files still count.
func Open(home string, stderr io.Writer) (*File, error) {
	f, err := Load(home)
	if err != nil {
		return f, err
	}
	if f.pending.any() && !f.Managed && moveLegacy(home, stderr) {
		if again, err := Load(home); err == nil {
			f = again
		}
	}
	for _, w := range f.Warnings {
		fmt.Fprintf(stderr, "looprail: warning: %s\n", w)
	}
	return f, nil
}

// moveLegacy moves the older files into the config file. It is safe to run
// twice, and to stop between any two of its steps: the config file is
// written first, then telemetry's file is marked, then notify's renamed.
func moveLegacy(home string, stderr io.Writer) bool {
	unlock, err := Lock(home)
	if err != nil {
		return false
	}
	defer unlock()
	f, err := Load(home)
	if err != nil || f.Managed || !f.pending.any() {
		return false
	}
	changes := map[string]any{}
	var read, kept []string
	if f.pending.telemetry {
		read = append(read, f.legacy["telemetry.enabled"].path)
		switch cur, has := f.values["telemetry.enabled"]; {
		case !has:
			changes["telemetry.enabled"] = false
		case cur == true:
			changes["telemetry.enabled"] = false
			kept = append(kept, fmt.Sprintf("telemetry off from %s over telemetry.enabled = true, as off always wins", f.legacy["telemetry.enabled"].path))
		}
	}
	if f.pending.notify {
		read = append(read, tilde(home, notifyJSON(home)))
		for _, name := range []string{"notify.enabled", "notify.events", "notify.detail", "notify.command"} {
			l, ok := f.legacy[name]
			if !ok {
				continue
			}
			cur, has := f.values[name]
			if !has {
				changes[name] = l.value
				continue
			}
			if cur != l.value {
				kept = append(kept, fmt.Sprintf("%s = %s from %s over %s from %s", name, quoted(cur), f.Shown, quoted(l.value), l.path))
			}
		}
		if bad := f.pending.badEvents; bad != "" {
			path := tilde(home, notifyJSON(home))
			if cur, has := f.values["notify.events"]; has {
				kept = append(kept, fmt.Sprintf("notify.events = %s from %s over %s from %s, which is not valid: %v", quoted(cur), f.Shown, quoted(bad), path, f.pending.badEventsErr))
			} else {
				line := fmt.Sprintf("notify.events unset, as %s from %s is not valid: %v", quoted(bad), path, f.pending.badEventsErr)
				if changes["notify.enabled"] == false {
					line += "; notifications stay off until looprail config set notify.events <events> and looprail notify on"
				}
				kept = append(kept, line)
			}
		}
	}
	err = update(home, func(e *Editor) error {
		for _, k := range Keys {
			if v, ok := changes[k.Name]; ok {
				if err := e.Set(k.Name, v); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return false
	}
	if f.pending.telemetry && mirrorTelemetry(home, false) != nil {
		return false
	}
	if f.pending.notify && os.Rename(notifyJSON(home), notifyJSON(home)+MovedSuffix) != nil {
		return false
	}
	var wrote []string
	for _, k := range Keys {
		if v, ok := changes[k.Name]; ok {
			wrote = append(wrote, k.Name+" = "+quoted(v))
		}
	}
	text := "nothing new"
	if len(wrote) > 0 {
		text = strings.Join(wrote, ", ")
	}
	fmt.Fprintf(stderr, "looprail: moved your settings from %s into %s: %s\n", strings.Join(read, " and "), ShownPath, text)
	for _, k := range kept {
		fmt.Fprintf(stderr, "looprail: kept %s\n", k)
	}
	return true
}

func quoted(v any) string {
	if s, ok := v.(string); ok {
		return fmt.Sprintf("%q", s)
	}
	return Format(v)
}
