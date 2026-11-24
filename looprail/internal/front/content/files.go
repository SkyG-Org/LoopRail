package content

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

// File is a file of the run folder, rel relative to it, as an event names
// one, such as checkpoint.json.
func (r *Reader) File(rel string) ([]byte, error) {
	p, err := r.path(rel)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	return b, gone(rel, err)
}

// Brief is the brief of the agent step step's event names.
func (r *Reader) Brief(step events.Step) ([]byte, error) {
	if step.Brief == "" {
		return nil, fmt.Errorf("step %s names no brief", step.Step)
	}
	return r.StepFile(step, step.Brief)
}

// StepFile is a file step's event names: its brief, or one its agents read
// or edited. The step names a file outside the run folder, in the folder it
// works in, so StepFile reads only one the event names, and refuses any
// other. A relative name is read in the run's project folder, which a step
// works in unless its looprail gives it a cwd of its own.
func (r *Reader) StepFile(step events.Step, name string) ([]byte, error) {
	named := name != "" && name == step.Brief
	if f := step.Files; f != nil && !named {
		named = slices.Contains(f.Read, name) || slices.Contains(f.Edited, name)
	}
	if !named {
		return nil, fmt.Errorf("%q: step %s names no such file, and a step's files are read only by the names it gives", name, step.Step)
	}
	p := name
	if !filepath.IsAbs(p) {
		project, err := r.project()
		if err != nil {
			return nil, err
		}
		p = filepath.Join(project, p)
	}
	// The file is the project's, not the run folder's, so its being gone
	// says nothing of what the run folder keeps.
	return os.ReadFile(p)
}
