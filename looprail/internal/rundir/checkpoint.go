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

	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

const CheckpointFile = "checkpoint.json"

// Checkpoint is checkpoint.json: what a run finished, and what it ran.
type Checkpoint struct {
	Looprail string `json:"workflow"`
	Hash     string `json:"hash"`
	// Files holds the hash of every looprail file the run references, by
	// the path it is referenced with.
	Files map[string]string `json:"files,omitempty"`
	// Briefs is always written, so a nil map means an older build saved it.
	Briefs map[string]string `json:"briefs"`
	Inputs map[string]any    `json:"inputs"`
	Saved  time.Time         `json:"saved"`
	engine.Checkpoint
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
		c.Inputs[k] = looprail.Normalize(v)
	}
	if c.Steps == nil {
		c.Steps = map[string]*engine.StepCheckpoint{}
	}
	for _, s := range c.Steps {
		for k, v := range s.Outputs {
			s.Outputs[k] = looprail.Normalize(v)
		}
		for i, v := range s.Entries {
			s.Entries[i] = looprail.Normalize(v)
		}
		for k, it := range s.Items {
			for ok, ov := range it.Outputs {
				it.Outputs[ok] = looprail.Normalize(ov)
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
// looprail file, a referenced looprail file, a brief or the inputs differ.
// It is empty when they all match.
func (c *Checkpoint) Mismatch(hash string, files, briefs map[string]string, inputs map[string]any) string {
	var why []string
	if c.Hash != hash {
		why = append(why, "the looprail file changed since the checkpoint")
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		h := files[path]
		if c.Files[path] != h {
			why = append(why, fmt.Sprintf("the referenced looprail %s changed since the checkpoint", path))
		}
	}
	for _, path := range slices.Sorted(maps.Keys(c.Files)) {
		if _, ok := files[path]; !ok {
			why = append(why, fmt.Sprintf("the looprail no longer references %s", path))
		}
	}
	if c.Briefs == nil && len(briefs) > 0 {
		why = append(why, "the checkpoint was saved by an older looprail that did not record briefs, so use --fresh")
		briefs = nil
	}
	for _, path := range slices.Sorted(maps.Keys(briefs)) {
		switch h, ok := c.Briefs[path]; {
		case !ok:
			why = append(why, fmt.Sprintf("the checkpoint has no hash of the brief %s", path))
		case h != briefs[path]:
			why = append(why, fmt.Sprintf("the brief %s changed since the checkpoint", path))
		}
	}
	for _, path := range slices.Sorted(maps.Keys(c.Briefs)) {
		if _, ok := briefs[path]; !ok {
			why = append(why, fmt.Sprintf("the looprail no longer reads the brief %s", path))
		}
	}
	a, _ := json.Marshal(c.Inputs)
	b, _ := json.Marshal(inputs)
	if !bytes.Equal(a, b) {
		why = append(why, fmt.Sprintf("the inputs differ from the checkpoint's: it has %s, this run has %s", a, b))
	}
	return strings.Join(why, "; ")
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
	return writeAtomic(filepath.Join(w.Dir, CheckpointFile), append(b, '\n'))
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
