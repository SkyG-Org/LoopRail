package optools

import (
	"cmp"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// Summary is one failure summary the run wrote for a step: the path of its
// failure-summary.md and the file's text.
type Summary struct {
	Path string
	Text string
}

// FailureSummaries are the failure summaries the run in runDir wrote for
// step, oldest first, and at most the newest most of them. step is the
// step's full name, as the logs name it: a step of a looprail step is
// <step>/<name>, or <step>[<item>]/<name> within a for_each item, and its
// summaries are found in the child run's folder. A looprail step's own
// summaries leave out those of its steps. A step the run does not have is
// an error; a step that has no folder yet has no summary.
func FailureSummaries(runDir, step string, most int) ([]Summary, error) {
	_, dir, err := resolveStep(runDir, step)
	if err != nil {
		return nil, err
	}
	base := step[strings.LastIndex(step, "/")+1:]
	stepDir := filepath.Join(dir, "steps", url.PathEscape(base))
	var found []string
	err = filepath.WalkDir(stepDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		// A looprail step's run folder holds its own steps' summaries.
		if d.IsDir() && d.Name() == "run" {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == engine.FailureSummaryFile {
			found = append(found, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sortByTime(found)
	if len(found) > most {
		found = found[len(found)-max(most, 0):]
	}
	out := make([]Summary, 0, len(found))
	for _, path := range found {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		out = append(out, Summary{Path: path, Text: string(b)})
	}
	return out, nil
}

// sortByTime orders paths oldest first by when they were written.
func sortByTime(paths []string) {
	at := map[string]time.Time{}
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil {
			at[p] = info.ModTime()
		}
	}
	slices.SortStableFunc(paths, func(a, b string) int { return cmp.Or(at[a].Compare(at[b]), strings.Compare(a, b)) })
}
