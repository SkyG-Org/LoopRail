package optools

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// RunProgress is the run in the run folder dir read at now, as the Simple
// page of run --web reads it, so the two never disagree. Its result answers
// how far the run is (Progress), how long its finished work took (Timing)
// and how long its running work has left (Estimate, and RunEstimate for
// the run as a whole). It applies every event of the run in order to the
// model, and builds the waits from the run logs' records up to now, those
// of its looprail steps' runs included: when each question opened and
// closed, from its question, answer and closed records, and when each item
// settled, from its step records, by its step's loop path. The events are
// not cut at now, as most carry no time: a now before the run's last event
// reads the run as its events stand, with only the waits cut. The run's
// tools and its routine status turn call it with the time it is now. A run
// folder with no events.jsonl is an error that says so.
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
	var ended time.Time
	if st, err := rundir.Read(dir); err == nil && st.Finished != nil {
		ended = *st.Finished
	}
	spans, settles, err := folderWaits(dir, "", "", now, ended)
	if err != nil {
		return nil, err
	}
	for _, c := range rundir.ChildRuns(dir) {
		end := ended
		if c.State.Finished != nil {
			end = *c.State.Finished
		}
		s, t, err := folderWaits(filepath.Join(dir, filepath.FromSlash(c.Rel)), c.Prefix, c.Looped, now, end)
		if err != nil {
			return nil, err
		}
		spans, settles = append(spans, s...), append(settles, t...)
	}
	return progress.New(run, progress.Recorded(spans, settles, ended), now, progress.Options{}), nil
}

// folderWaits are recordedWaits of the run folder dir's own run log, its
// steps named as the events name them: with prefix, the prefix its run's
// steps show under, as code[0]/, the name of its looprail step's item for
// the run itself, and with looped the same with each looprail step's loop,
// as code@2[0]/, which starts their loop paths. Each run folder numbers its
// questions on its own, so each is read on its own.
func folderWaits(dir, prefix, looped string, now, ended time.Time) ([]progress.Span, []progress.Settle, error) {
	recs, err := logs.All(dir, logs.NoNested(), logs.OnlyProducer(logs.RunProducer))
	if err != nil {
		return nil, nil, err
	}
	if prefix != "" {
		for i := range recs {
			if recs[i].Step == "" {
				recs[i].Step = strings.TrimSuffix(prefix, "/")
				recs[i].LoopPath = strings.TrimSuffix(looped, "/")
			} else {
				recs[i].LoopPath = looped + recs[i].Step
				recs[i].Step = prefix + recs[i].Step
			}
		}
	}
	spans, settles := recordedWaits(recs, now, ended)
	return spans, settles, nil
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

// recordedWaits are the spans and settles the records recs of one run
// folder hold up to now, as the model opens and closes questions: a
// question closes when a record answers or closes its id, when another of
// its step or item replaces it, or when its step or item leaves the status
// it was asked in. A question of an earlier session can no longer be
// answered, so it closes at that session's last record, and the time the
// run was down is not a wait. A question still open when the run ended
// closes then. A wait step's wait on its condition is a span marked Wait,
// which opens and closes as a question does.
func recordedWaits(recs []logs.Record, now, ended time.Time) ([]progress.Span, []progress.Settle) {
	var spans []progress.Span
	open := map[string]asking{}
	status := map[string]string{}
	settled := map[string]progress.Settle{}
	closeIf := func(at time.Time, keep func(id string, a asking) bool) {
		for id, a := range open {
			if !keep(id, a) {
				spans[a.span].To = at
				delete(open, id)
			}
		}
	}
	session, last := 0, time.Time{}
	for _, r := range recs {
		if r.At.After(now) {
			continue
		}
		if r.Session != session {
			if session != 0 {
				closeIf(last, func(string, asking) bool { return false })
			}
			session = r.Session
		}
		last = r.At
		switch r.Kind {
		case logs.KindQuestion:
			var d logs.QuestionData
			if json.Unmarshal(r.Data, &d) != nil || d.ID == "" {
				continue
			}
			if _, ok := open[d.ID]; ok {
				continue
			}
			if r.Step != "" {
				closeIf(r.At, func(_ string, a asking) bool { return spans[a.span].Step != r.Step || !sameItem(a.item, r.Item) })
			}
			st, ok := status[unitKey(r.Step, r.Item)]
			if !ok {
				st = model.Pending
			}
			open[d.ID] = asking{span: len(spans), item: r.Item, status: st}
			spans = append(spans, progress.Span{ID: d.ID, Step: r.Step, From: r.At})
		case logs.KindWait:
			var d logs.WaitData
			if json.Unmarshal(r.Data, &d) != nil || d.ID == "" {
				continue
			}
			if _, ok := open[d.ID]; ok {
				continue
			}
			st, ok := status[unitKey(r.Step, r.Item)]
			if !ok {
				st = model.Pending
			}
			open[d.ID] = asking{span: len(spans), item: r.Item, status: st}
			spans = append(spans, progress.Span{ID: d.ID, Step: r.Step, From: cmp.Or(d.Since, r.At), Wait: true})
		case logs.KindAnswer, logs.KindClosed:
			var d logs.ClosedData
			if json.Unmarshal(r.Data, &d) == nil && d.ID != "" {
				closeIf(r.At, func(id string, _ asking) bool { return id != d.ID })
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
				settled[unit] = progress.Settle{Loop: cmp.Or(r.LoopPath, r.Step), Item: *r.Item, At: r.At}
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
	return spans, settles
}

// unitKey names a step, or an item of it.
func unitKey(step string, item *int) string {
	if item == nil {
		return step
	}
	return step + "#" + strconv.Itoa(*item)
}

func sameItem(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
