package rundir

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Question is a question a run asked and nobody has answered yet.
type Question struct {
	Step string `json:"step"`
	Item *int   `json:"item,omitempty"`
	Ask  string `json:"ask"`
}

// Activity is what events.jsonl says about a run: when it last changed,
// and the questions still open, oldest first.
type Activity struct {
	Last time.Time
	Open []Question
}

// ReadActivity reads a run folder's events.jsonl. A folder without one has
// no activity.
func ReadActivity(dir string) (Activity, error) {
	var a Activity
	f, err := os.Open(filepath.Join(dir, EventsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	defer f.Close()
	type line struct {
		Time  time.Time `json:"time"`
		Event string    `json:"event"`
		Question
	}
	where := func(q Question) string {
		if q.Item == nil {
			return q.Step
		}
		return fmt.Sprintf("%s\x00%d", q.Step, *q.Item)
	}
	var order []string
	open := map[string]Question{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var l line
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		if l.Time.After(a.Last) {
			a.Last = l.Time
		}
		switch l.Event {
		case "question":
			k := where(l.Question)
			if _, ok := open[k]; !ok {
				order = append(order, k)
			}
			open[k] = l.Question
		case "answer":
			delete(open, where(l.Question))
		}
	}
	for _, k := range order {
		if q, ok := open[k]; ok {
			a.Open = append(a.Open, q)
			delete(open, k)
		}
	}
	return a, sc.Err()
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
