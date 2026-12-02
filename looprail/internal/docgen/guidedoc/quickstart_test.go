package guidedoc

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// stdSample is the json block under a heading of a Markdown page, one line
// per element.
func stdSample(t *testing.T, path, heading string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(b), "\n"+heading+"\n")
	if !ok {
		t.Fatalf("%s has no heading %q", path, heading)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	_, block, ok := strings.Cut(section, "\n```json\n")
	if !ok {
		t.Fatalf("%s: %q has no json block", path, heading)
	}
	block, _, ok = strings.Cut(block, "\n```")
	if !ok {
		t.Fatalf("%s: the json block under %q has no end", path, heading)
	}
	return strings.Split(block, "\n")
}

// The quickstart's --std sample is lines --std writes for tidy: each one an
// event with no field its type lacks, naming tidy's steps, and ending with a
// done that passed.
func TestTheQuickstartsStdSampleIsTheProtocol(t *testing.T) {
	t.Chdir("../../..")
	file, err := spec.Load("../docs/examples/tidy/tidy.toml")
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	for _, st := range file.Steps {
		steps = append(steps, st.Name)
	}
	statuses := []string{"pending", "running", "passed", "failed", "skipped"}
	lines := stdSample(t, "../docs/guide/quickstart.md", "## Run it as a program")
	named := map[string]bool{}
	var last events.Line
	for i, text := range lines {
		line, err := events.Decode([]byte(text))
		if err != nil {
			t.Errorf("line %d: %v: %s", i+1, err, text)
			continue
		}
		if line.Direction != events.DirEvent {
			t.Errorf("line %d is a reply, not an event: %s", i+1, text)
		}
		strict := reflect.New(reflect.TypeOf(line.Value).Elem())
		dec := json.NewDecoder(bytes.NewReader([]byte(text)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(strict.Interface()); err != nil {
			t.Errorf("line %d: %s %v: %s", i+1, line.Name, err, text)
		}
		if st, ok := line.Value.(*events.Step); ok {
			named[st.Step] = true
			if !slices.Contains(steps, st.Step) {
				t.Errorf("line %d names the step %q, which tidy.toml does not have", i+1, st.Step)
			}
			if !slices.Contains(statuses, st.Status) {
				t.Errorf("line %d: the status %q is none of %v", i+1, st.Status, statuses)
			}
		}
		last = line
	}
	for _, name := range steps {
		if !named[name] {
			t.Errorf("no line names tidy's step %q", name)
		}
	}
	done, ok := last.Value.(*events.Done)
	if !ok {
		t.Fatalf("the last line is %s %s, not done", last.Direction, last.Name)
	}
	if done.Exit != 0 {
		t.Errorf("the last line's exit is %d, not 0", done.Exit)
	}
}
