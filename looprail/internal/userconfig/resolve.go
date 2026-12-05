package userconfig

import (
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
)

// SourceKind is what decided a setting.
type SourceKind string

// The sources, from the first to rank to the last.
const (
	SourceForced  SourceKind = "forced"
	SourceFlag    SourceKind = "flag"
	SourceEnv     SourceKind = "env"
	SourceFile    SourceKind = "file"
	SourceLegacy  SourceKind = "legacy"
	SourceDefault SourceKind = "default"
)

// Source is what decided a setting: its kind, and the variable, switch or
// older file it names.
type Source struct {
	Kind SourceKind `json:"kind"`
	Name string     `json:"name,omitempty"`
}

func (s Source) String() string {
	if s.Name == "" {
		return string(s.Kind)
	}
	return string(s.Kind) + " " + s.Name
}

// The switches that force a setting, whatever the file says.
const (
	ForcedNotRelease = "not a release build"
	ForcedTestBinary = "a test binary"
)

// Environment is what can outrank the file.
type Environment struct {
	// Getenv reads a variable; empty is unset.
	Getenv func(string) string
	// Release is whether this build is a release, which telemetry and the
	// update check need.
	Release bool
}

// Setting is one setting as it stands.
type Setting struct {
	Key Key `json:"-"`
	// Value is the value in force; nil is the default.
	Value  any    `json:"value"`
	Source Source `json:"source"`
	// File is the file's own value, when something outranks it.
	File       any     `json:"file,omitempty"`
	FileSource *Source `json:"file_source,omitempty"`
}

// Text is the value as a person reads it, the default's text for nil.
func (s Setting) Text() string {
	if s.Value == nil {
		return s.Key.Default
	}
	return Format(s.Value)
}

// Settings are every setting as it stands in e, in the order of Keys.
func (f *File) Settings(e Environment) []Setting {
	out := make([]Setting, len(Keys))
	for i, k := range Keys {
		out[i] = f.Setting(k, e)
	}
	return out
}

// Setting is the setting k as it stands in e: forced, from the
// environment, from the file or the default, in that order.
func (f *File) Setting(k Key, e Environment) Setting {
	s := Setting{Key: k, Source: Source{Kind: SourceDefault}}
	fileValue, fileSource, inFile := f.Value(k.Name)
	if v, src, ok := outranking(k, e, fileValue, inFile); ok {
		s.Value, s.Source = v, src
		if inFile {
			s.File, s.FileSource = fileValue, &fileSource
		}
		return s
	}
	if inFile {
		s.Value, s.Source = fileValue, fileSource
	}
	return s
}

// outranking is the value that outranks the file for k, if any.
func outranking(k Key, e Environment, fileValue any, inFile bool) (any, Source, bool) {
	get := func(name string) string {
		if e.Getenv == nil {
			return ""
		}
		return strings.TrimSpace(e.Getenv(name))
	}
	forced := func(name string) (any, Source, bool) { return false, Source{Kind: SourceForced, Name: name}, true }
	env := func(v any) (any, Source, bool) { return v, Source{Kind: SourceEnv, Name: k.Env}, true }
	doNotTrack := DoNotTrack(get(EnvDoNotTrack))
	switch k.Name {
	case "telemetry.enabled":
		switch {
		case !e.Release:
			return forced(ForcedNotRelease)
		case EnvOff(get(EnvTelemetry)):
			return env(false)
		case doNotTrack:
			return forced(EnvDoNotTrack)
		case inFile && fileValue == false:
		case testing.Testing() && get("LOOPRAIL_TELEMETRY_URL") == "":
			return forced(ForcedTestBinary)
		}
	case "update.check":
		v := get(EnvUpdate)
		switch on, ok := ParseBool(v); {
		case !e.Release:
			return forced(ForcedNotRelease)
		case ok && !on:
			return env(false)
		case doNotTrack:
			return forced(EnvDoNotTrack)
		case ok:
			return env(true)
		}
	case "notify.enabled", "notify.events":
		if testing.Testing() && get(notify.EnvTestSink) == "" && k.Name == "notify.enabled" {
			return forced(ForcedTestBinary)
		}
		v := get(notify.EnvNotify)
		switch {
		case v == "":
		case k.Name == "notify.enabled":
			return env(!EnvOff(v))
		case !EnvOff(v):
			return env(v)
		}
	default:
		if k.Env != "" {
			if v := get(k.Env); v != "" {
				return env(v)
			}
		}
	}
	return nil, Source{}, false
}

// EnvOff says whether a switch variable's value turns its feature off.
func EnvOff(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "false":
		return true
	}
	return false
}

// DoNotTrack says whether DO_NOT_TRACK's value asks for no tracking.
func DoNotTrack(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "1" || v == "true"
}

// Order is the order of the sources of k, first to last, as looprail config
// get --verbose prints it.
func (k Key) Order() string {
	var parts []string
	if k.Flag != "" {
		parts = append(parts, "flag "+k.Flag)
	}
	if k.Env != "" {
		parts = append(parts, "env "+k.Env)
	}
	return strings.Join(append(parts, "file", "default"), " > ")
}
