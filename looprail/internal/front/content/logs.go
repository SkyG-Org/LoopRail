package content

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// stepLog is a step run's log folder, as a step event's log names it:
// <run>/logs/<session>/<producer>, where <run> is the run folder or a
// looprail step's, relative to it.
type stepLog struct {
	run      string
	session  int
	producer string
}

func (r *Reader) stepLog(rel string) (stepLog, error) {
	p, err := r.path(rel)
	if err != nil {
		return stepLog{}, err
	}
	parts := strings.Split(path.Clean(filepath.ToSlash(rel)), "/")
	n := len(parts)
	session, err := strconv.Atoi(parts[max(n-2, 0)])
	if n < 3 || parts[n-3] != "logs" || err != nil || session < 1 {
		return stepLog{}, fmt.Errorf("%q is no step's log folder, logs/<session>/<step>~<loop>", rel)
	}
	if err := exists(rel, p); err != nil {
		return stepLog{}, err
	}
	run := r.Dir()
	if n > 3 {
		if run, err = r.path(strings.Join(parts[:n-3], "/")); err != nil {
			return stepLog{}, err
		}
	}
	return stepLog{run: run, session: session, producer: parts[n-1]}, nil
}

func (l stepLog) options() []logs.ReadOption {
	return []logs.ReadOption{logs.NoNested(), logs.OnlySession(l.session), logs.OnlyProducer(l.producer)}
}

// StepRecords are the last n records of the step run's log folder log, as
// a step event names it, oldest first: its agent's thinking, messages and
// tool calls, its commands and the output of those that failed. A record's
// step is named as its own run folder names it.
func (r *Reader) StepRecords(log string, n int) ([]logs.Record, error) {
	l, err := r.stepLog(log)
	if err != nil {
		return nil, err
	}
	return logs.Tail(l.run, n, l.options()...)
}

// FollowStep is the last n records of the step run's log folder log, as
// StepRecords reads them, and a channel that carries each record written
// after those until ctx ends, when it closes. No record is in both.
func (r *Reader) FollowStep(ctx context.Context, log string, n int) ([]logs.Record, <-chan logs.Record, error) {
	l, err := r.stepLog(log)
	if err != nil {
		return nil, nil, err
	}
	return follow(ctx, l.run, n, l.options()...)
}

// RunRecords are the last n records of the whole run, oldest first, its
// looprail steps' included, whose steps are named as <step>[<item>]/<step>.
func (r *Reader) RunRecords(n int) ([]logs.Record, error) {
	return logs.Tail(r.Dir(), n)
}

// FollowRun is the last n records of the whole run, as RunRecords reads
// them, and a channel that carries each record written after those until
// ctx ends, when it closes. No record is in both.
func (r *Reader) FollowRun(ctx context.Context, n int) ([]logs.Record, <-chan logs.Record, error) {
	return follow(ctx, r.Dir(), n)
}

// follow is the last n records of the run folder dir, as opts read them,
// and a channel of each written after those until ctx ends.
func follow(ctx context.Context, dir string, n int, opts ...logs.ReadOption) ([]logs.Record, <-chan logs.Record, error) {
	// Follow notes the end first, so a record written before Tail reads is
	// in both, and the channel drops it, rather than in neither.
	more, err := logs.Follow(ctx, dir, opts...)
	if err != nil {
		return nil, nil, err
	}
	last, err := logs.Tail(dir, n, opts...)
	if err != nil {
		return nil, nil, err
	}
	seen := make(map[string]bool, len(last))
	for _, rec := range last {
		seen[logs.ID(rec)] = true
	}
	out := make(chan logs.Record)
	go func() {
		defer close(out)
		for rec := range more {
			if seen[logs.ID(rec)] {
				continue
			}
			select {
			case out <- rec:
			case <-ctx.Done():
				return
			}
		}
	}()
	return last, out, nil
}

// Trail is a page of every record of the run, its looprail steps' included,
// as logs.Search reads it: q's filter searches them, and its cursors page
// through them.
func (r *Reader) Trail(q logs.Query) (logs.Page, error) {
	return logs.Search(r.Dir(), q)
}

// The records and the trail's pages, under names a front end reads them by
// without importing run/logs.
type (
	// Record is one record of a run's logs.
	Record = logs.Record
	// TrailQuery is what Trail reads: a filter, at most one cursor and a
	// limit.
	TrailQuery = logs.Query
	// TrailFilter picks the records of a TrailQuery.
	TrailFilter = logs.Filter
	// TrailPage is one page of Trail, newest first, with its cursors.
	TrailPage = logs.Page
)

// RecordID names rec as a trail page's cursors do: no two records of a run
// share one.
func RecordID(rec Record) string { return logs.ID(rec) }

// TrailNewer are the records of the run that f picks written after the
// record after names, oldest first, at most limit: a follow of the newest
// records, a read at a time. more says newer ones are left past limit. With
// no after it is the newest limit records.
func (r *Reader) TrailNewer(f TrailFilter, after string, limit int) (recs []Record, more bool, err error) {
	page, err := r.Trail(TrailQuery{Filter: f, After: after, Limit: limit})
	if err != nil {
		return nil, false, err
	}
	recs = page.Records
	slices.Reverse(recs)
	if after == "" {
		return recs, false, nil
	}
	return recs, page.After != "", nil
}

// TrailOldest are the first limit records of the run that f picks, oldest
// first, and the ID of the newest of them when newer ones are left, ""
// when none are: where the trail begins.
func (r *Reader) TrailOldest(f TrailFilter, limit int) (recs []Record, after string, err error) {
	// The ID of a zero record sorts before every record of a run.
	page, err := r.Trail(TrailQuery{Filter: f, After: logs.ID(logs.Record{}), Limit: limit})
	if err != nil {
		return nil, "", err
	}
	recs = page.Records
	slices.Reverse(recs)
	return recs, page.After, nil
}
