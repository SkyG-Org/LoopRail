package rundir

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/logs"
)

// Question is a question a run asked and nobody has answered yet.
type Question struct {
	Step string `json:"step"`
	Item *int   `json:"item,omitempty"`
	Ask  string `json:"ask"`
}

// Activity is what the run's own log says about a run: when it last
// changed, and the questions its latest session asked that are still open,
// oldest first.
type Activity struct {
	Last time.Time
	Open []Question
}

// ReadActivity reads the looprail producer of the run folder's logs, not
// those of its looprail steps. A folder without one has no activity. A
// question of an earlier session can no longer be answered, so it is not
// open.
func ReadActivity(dir string) (Activity, error) {
	var a Activity
	page, err := logs.Search(dir, logs.Filter{}, "", 0, logs.NoNested(), logs.OnlyProducer(logs.RunProducer))
	if err != nil || len(page.Records) == 0 {
		return a, err
	}
	newest := page.Records[0]
	a.Last = newest.At
	var order []string
	open := map[string]Question{}
	for _, r := range slices.Backward(page.Records) {
		if r.Session != newest.Session {
			continue
		}
		switch r.Kind {
		case logs.KindQuestion:
			var d logs.QuestionData
			if json.Unmarshal(r.Data, &d) != nil {
				continue
			}
			order = append(order, d.ID)
			open[d.ID] = Question{Step: r.Step, Item: r.Item, Ask: r.Text}
		case logs.KindAnswer:
			var d logs.AnswerData
			if json.Unmarshal(r.Data, &d) == nil {
				delete(open, d.ID)
			}
		}
	}
	for _, id := range order {
		if q, ok := open[id]; ok {
			a.Open = append(a.Open, q)
			delete(open, id)
		}
	}
	return a, nil
}

// dirName is the folder under a project or home that holds looprail's runs
// and slots.
const dirName = ".looprail"

// Base is project's looprail folder.
func Base(project string) string { return filepath.Join(project, dirName) }

// IsBase says whether name is the name of the folder Base returns.
func IsBase(name string) bool { return name == dirName }

// SlotsDir is where every run of one home shares the kind limits: see
// engine.KindSlots.
func SlotsDir(home string) string {
	return filepath.Join(Base(home), "slots")
}

// RunDirEnv names the environment variable that replaces every project's
// runs folder with one folder. Unset or empty, it is DefaultRunDir.
const RunDirEnv = "LOOPRAIL_RUN_DIR"

// DefaultRunDir is the runs folder when RunDirEnv is unset or empty, relative
// to the working directory like any RunDirEnv value.
const DefaultRunDir = ".tmp/agents/looprail/runs"

// RunsDir is the folder that holds a project's run folders: the one
// RunDirEnv names, else the runs folder under the project.
func RunsDir(project string) string {
	if shared := SharedRunsDir(); shared != "" {
		return shared
	}
	return filepath.Join(Base(project), "runs")
}

// SharedRunsDir is the absolute folder RunDirEnv names, resolved against the
// working directory, or DefaultRunDir when it is unset or empty.
func SharedRunsDir() string {
	return sharedRunsDir(os.Getenv(RunDirEnv))
}

func sharedRunsDir(env string) string {
	if env == "" {
		env = DefaultRunDir
	}
	if abs, err := filepath.Abs(env); err == nil {
		return abs
	}
	return filepath.Clean(env)
}

// Find returns the run folder that arg names: a folder holding a record,
// or the id of a run under the project's RunsDir, as looprail runs lists it.
func Find(project, arg string) (string, error) {
	if exists(filepath.Join(arg, StateFile)) {
		return arg, nil
	}
	if arg != "" && !strings.ContainsRune(arg, filepath.Separator) {
		dir := filepath.Join(RunsDir(project), arg)
		if exists(filepath.Join(dir, StateFile)) {
			return dir, nil
		}
	}
	return "", fmt.Errorf("%s is neither a run folder nor the id of a run under %s", arg, RunsDir(project))
}
