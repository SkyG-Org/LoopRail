package optools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// RunProgress is the run in the run folder dir read at now, as the simple
// page of --web2 reads it, so the two never disagree. Its result answers
// how far the run is (Progress), how long its finished work took (Timing)
// and how long its running work has left (Estimate, and RunEstimate for
// the run as a whole). It applies the run's events in order to the model,
// and builds the waits from the run log's records up to now: when each
// question opened and closed, from its question, answer and closed records,
// and when each item settled, from its step records. The run's tools and
// its routine status turn call it. A run folder with no events.jsonl is an
// error that says so.
func RunProgress(dir string, now time.Time) (*progress.Snapshot, error) {
	if _, err := os.Stat(filepath.Join(dir, rundir.EventsFile)); errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("the run folder %s has no %s, so there are no events to read the run's progress from", dir, rundir.EventsFile)
	} else if err != nil {
		return nil, err
	}
	run, err := appliedEvents(dir)
	if err != nil {
		return nil, err
	}
	recs, err := logs.All(dir, logs.OnlyProducer(logs.RunProducer))
	if err != nil {
		return nil, err
	}
	var ended time.Time
	if st, err := rundir.Read(dir); err == nil && st.Finished != nil {
		ended = *st.Finished
	}
	return progress.New(run, recordedWaits(recs, now, ended), now, progress.Options{}), nil
}

// appliedEvents is the model of the run in dir, every event of it applied
// in order. A line that is no event the model knows is passed over.
func appliedEvents(dir string) (*model.Run, error) {
	r := rundir.ReadEvents(dir, func() bool { return false })
	defer r.Close()
	run := model.New()
	for {
		raw, err := r.Next(context.Background())
		if errors.Is(err, io.EOF) {
			return run, nil
		}
		if err != nil {
			return nil, err
		}
		if line, err := events.Decode(raw); err == nil {
			run.Apply(line.Value)
		}
	}
}

// asking is a question open in the record: its span, its item, and the
// status its step or item had when it was asked.
type asking struct {
	span   int
	item   *int
	status string
}

// recordedWaits are the waits the records recs hold up to now, as the model
// opens and closes questions: a question closes when it is answered or
// closed, when another of its step or item replaces it, or when its step or
// item leaves the status it was asked in. A question still open when the
// run ended closes then.
func recordedWaits(recs []logs.Record, now, ended time.Time) *progress.Waits {
	var spans []progress.Span
	open := map[string]asking{}
	status := map[string]string{}
	settled := map[string]progress.Settle{}
	closeIf := func(at time.Time, keep func(key string, a asking) bool) {
		for key, a := range open {
			if !keep(key, a) {
				spans[a.span].To = at
				delete(open, key)
			}
		}
	}
	for _, r := range recs {
		if r.At.After(now) {
			continue
		}
		switch r.Kind {
		case logs.KindQuestion:
			var d logs.QuestionData
			if json.Unmarshal(r.Data, &d) != nil || d.ID == "" {
				continue
			}
			key := d.ID + "\x00" + r.Step
			if _, ok := open[key]; ok {
				continue
			}
			if r.Step != "" {
				closeIf(r.At, func(_ string, a asking) bool { return spans[a.span].Step != r.Step || !sameItem(a.item, r.Item) })
			}
			st, ok := status[unitKey(r.Step, r.Item)]
			if !ok {
				st = model.Pending
			}
			open[key] = asking{span: len(spans), item: r.Item, status: st}
			spans = append(spans, progress.Span{ID: d.ID, Step: r.Step, From: r.At})
		case logs.KindAnswer, logs.KindClosed:
			var d struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(r.Data, &d) == nil && d.ID != "" {
				closeIf(r.At, func(key string, _ asking) bool { return key != d.ID+"\x00"+r.Step })
			}
		case logs.KindStep:
			var d logs.StepData
			if json.Unmarshal(r.Data, &d) != nil || d.Status == "" {
				continue
			}
			unit := unitKey(r.Step, r.Item)
			status[unit] = d.Status
			closeIf(r.At, func(_ string, a asking) bool {
				return spans[a.span].Step != r.Step || !sameItem(a.item, r.Item) || a.status == d.Status
			})
			if r.Item == nil {
				continue
			}
			if !model.Settled(d.Status) {
				delete(settled, unit)
			} else if _, ok := settled[unit]; !ok {
				settled[unit] = progress.Settle{Step: r.Step, Item: *r.Item, At: r.At}
			}
		}
	}
	if !ended.IsZero() && !ended.After(now) {
		closeIf(ended, func(string, asking) bool { return false })
	}
	settles := make([]progress.Settle, 0, len(settled))
	for _, s := range settled {
		settles = append(settles, s)
	}
	return progress.Recorded(spans, settles, ended)
}

// unitKey names a step, or an item of it.
func unitKey(step string, item *int) string {
	if item == nil {
		return step
	}
	return step + "#" + strconv.Itoa(*item)
}

func sameItem(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
