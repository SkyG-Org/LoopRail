package rundir

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const CheckpointFile = "checkpoint.json"

// Checkpoint is checkpoint.json: what a run finished, and what it ran.
type Checkpoint struct {
	Looprail    string `json:"loop"`
	Hash        string `json:"hash"`
	SpecVersion string `json:"spec_version,omitempty"`
	// Files holds the hash of every looprail file the run references, by
	// the path it is referenced with, and SpecVersions the spec_version of
	// each that has one.
	Files        map[string]string `json:"files,omitempty"`
	SpecVersions map[string]string `json:"spec_versions,omitempty"`
	// Briefs is always written, so a nil map means an older build saved it.
	Briefs map[string]string `json:"briefs"`
	// Scripts holds the text of every script file the run read when it
	// loaded, by its resolved path, which a continued run runs in place of
	// what the file holds then (LRP-0047).
	Scripts map[string]string `json:"scripts,omitempty"`
	Inputs  map[string]any    `json:"inputs"`
	Saved   time.Time         `json:"saved"`
	engine.Checkpoint
}

// Head is what a run of f with these inputs records in its checkpoint
// besides its progress.
func Head(f *spec.File, inputs map[string]any) Checkpoint {
	versions := map[string]string{}
	childVersions(f, versions)
	return Checkpoint{
		Looprail: f.Name, Hash: f.Hash, SpecVersion: f.SpecVersion,
		Files: f.Files(), SpecVersions: versions, Briefs: f.Briefs(), Scripts: f.Scripts(), Inputs: inputs,
	}
}

func childVersions(f *spec.File, out map[string]string) {
	for _, s := range f.Steps {
		if s.Child == nil {
			continue
		}
		if s.Child.SpecVersion != "" {
			out[s.Looprail] = s.Child.SpecVersion
		}
		childVersions(s.Child, out)
	}
}

// ReadCheckpoint reads the checkpoint in a run folder. It returns an error
// satisfying errors.Is(err, fs.ErrNotExist) when there is none.
func ReadCheckpoint(dir string) (*Checkpoint, error) {
	path := filepath.Join(dir, CheckpointFile)
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var c Checkpoint
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for k, v := range c.Inputs {
		c.Inputs[k] = spec.Normalize(v)
	}
	if c.Steps == nil {
		c.Steps = map[string]*engine.StepCheckpoint{}
	}
	for k, v := range c.State {
		c.State[k] = spec.Normalize(v)
	}
	for _, s := range c.Steps {
		for k, v := range s.Outputs {
			s.Outputs[k] = spec.Normalize(v)
		}
		for i, v := range s.Entries {
			s.Entries[i] = spec.Normalize(v)
		}
		for k, it := range s.Items {
			for ok, ov := range it.Outputs {
				it.Outputs[ok] = spec.Normalize(ov)
			}
			s.Items[k] = it
		}
	}
	return &c, nil
}

// HasCheckpoint reports whether a run folder holds a checkpoint.
func HasCheckpoint(dir string) bool {
	return exists(filepath.Join(dir, CheckpointFile))
}

// Finished lists the steps the checkpoint marks finished.
func (c *Checkpoint) Finished() []string {
	var names []string
	for name, s := range c.Steps {
		if s.Finished() {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Mismatch says why a run cannot continue from the checkpoint: the
// looprail file, a referenced looprail file, a brief or the inputs differ
// from now, the Head of this run. It is empty when they all match.
func (c *Checkpoint) Mismatch(now Checkpoint) string {
	var why []string
	if c.Hash != now.Hash {
		why = append(why, mainChanged(c.SpecVersion, now.SpecVersion))
	}
	for _, path := range slices.Sorted(maps.Keys(now.Files)) {
		if c.Files[path] != now.Files[path] {
			why = append(why, fmt.Sprintf("the referenced looprail %s%s since the checkpoint", path, changed(c.SpecVersions[path], now.SpecVersions[path])))
		}
	}
	for _, path := range slices.Sorted(maps.Keys(c.Files)) {
		if _, ok := now.Files[path]; !ok {
			why = append(why, fmt.Sprintf("the looprail no longer references %s", path))
		}
	}
	briefs, saved := now.Briefs, resolvedKeys(c.Briefs)
	if saved == nil && len(briefs) > 0 {
		why = append(why, "the checkpoint was saved by an older looprail that did not record briefs, so use --fresh")
		briefs = nil
	}
	for _, path := range slices.Sorted(maps.Keys(briefs)) {
		switch h, ok := saved[path]; {
		case !ok:
			why = append(why, fmt.Sprintf("the checkpoint has no hash of the brief %s", path))
		case h != briefs[path]:
			why = append(why, fmt.Sprintf("the brief %s changed since the checkpoint", path))
		}
	}
	for _, path := range slices.Sorted(maps.Keys(saved)) {
		if _, ok := briefs[path]; !ok {
			why = append(why, fmt.Sprintf("the looprail no longer reads the brief %s", path))
		}
	}
	a, _ := json.Marshal(c.Inputs)
	b, _ := json.Marshal(now.Inputs)
	if !bytes.Equal(a, b) {
		why = append(why, fmt.Sprintf("the inputs differ from the checkpoint's: it has %s, this run has %s", a, b))
	}
	return strings.Join(why, "; ")
}

// resolvedKeys is briefs keyed by the spec.Resolved path of each key, so a
// checkpoint an older build keyed by filepath.Abs alone, through a symlink,
// still matches. Every build wrote absolute keys, and any other key stays
// as it is rather than be read against the working directory. It is nil for
// nil briefs.
func resolvedKeys(briefs map[string]string) map[string]string {
	if briefs == nil {
		return nil
	}
	out := make(map[string]string, len(briefs))
	for path, h := range briefs {
		if filepath.IsAbs(path) {
			path = spec.Resolved(path)
		}
		out[path] = h
	}
	return out
}

func mainChanged(was, is string) string {
	if m, ok := specMoved(was, is); ok {
		return "the looprail changed" + m + " since the checkpoint"
	}
	return "the looprail file changed since the checkpoint"
}

// changed says that a file changed, and how its spec version moved when
// specMoved knows.
func changed(was, is string) string {
	m, _ := specMoved(was, is)
	return " changed" + m
}

// specMoved says how a file's spec version moved, and whether it did: both
// versions are known and differ.
func specMoved(was, is string) (string, bool) {
	if was == is || was == "" || is == "" {
		return "", false
	}
	return " from spec " + was + " to " + is, true
}

// CheckpointWriter replaces checkpoint.json atomically each time the engine
// saves. It makes a run folder an engine.CheckpointSaver.
type CheckpointWriter struct {
	Dir  string
	Head Checkpoint
}

func (w *CheckpointWriter) Save(cp engine.Checkpoint) error {
	c := w.Head
	c.Checkpoint, c.Saved = cp, time.Now().UTC()
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return fsx.Replace(filepath.Join(w.Dir, CheckpointFile), append(b, '\n'), fsx.Options{Sync: true})
}

// RemoveCheckpoint removes the checkpoint of a run that passed, so running
// it again asks nothing.
func RemoveCheckpoint(dir string) error {
	err := os.Remove(filepath.Join(dir, CheckpointFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
