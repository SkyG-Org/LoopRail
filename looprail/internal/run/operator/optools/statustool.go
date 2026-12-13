package optools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

type statusPostIn struct {
	Headline   string   `json:"headline" jsonschema:"One line on where the run is, for a person who has not watched it."`
	Detail     string   `json:"detail,omitempty" jsonschema:"One short paragraph on what happened since the last update and what runs now."`
	Worries    []string `json:"worries,omitempty" jsonschema:"What worries you, one short line each; none when nothing does."`
	Confidence string   `json:"confidence" jsonschema:"How sure you are of the update and its estimate: high, medium or low."`
	ETAFrom    string   `json:"eta_from,omitempty" jsonschema:"Your own estimate's earliest end: a duration from now, such as 20m or 1h30m, or an RFC 3339 time, not before now. Give it with eta_to and eta_basis, or leave all three out to save run.eta's range."`
	ETATo      string   `json:"eta_to,omitempty" jsonschema:"Your own estimate's latest end: a duration from now, such as 45m, or an RFC 3339 time, at or after eta_from and at most 7 days from now."`
	ETABasis   string   `json:"eta_basis,omitempty" jsonschema:"What your own estimate rests on, in one line: the finished steps' times from run.timing, what the running step does, the steps left by name."`
}

func (s *Server) statusTools() []tool {
	return []tool{
		{"status.post", typed(s.statusPost),
			"In a status turn, once: post one status update on the run to operator/status.jsonl, with a headline, a detail, the worries, your confidence and your own estimate of the time left: eta_from, eta_to and eta_basis. Without them it saves run.eta's range at the time of the call, or unknown when run.eta says unknown. It answers with the update as saved, run.eta's range, and a check when the middles of your range and run.eta's are more than about 3 times apart."},
	}
}

// statusMark marks, in a turn's folder, the status turn that posted its
// update.
const statusMark = "status-posted"

var statusConfidences = []string{operator.ConfidenceHigh, operator.ConfidenceMedium, operator.ConfidenceLow}

// farApart is how many times one estimate's range may be off another's
// before a status update notes it.
const farApart = 3

type statusPostOut struct {
	Done   string          `json:"done"`
	Path   string          `json:"path"`
	Status operator.Status `json:"status"`
	ETA    estimateView    `json:"eta"`
	// Check says the operator's range and run.eta's differ by more than
	// farApart times.
	Check string `json:"check,omitempty"`
}

// statusPost takes the turn's mark before it writes anything, then saves the
// update, then journals it. A call that finds the mark taken, or the turn's
// journal holding an update, is refused, so a retry after a failed write
// never saves a second update: a failure after the mark uses the turn's one
// post and says what it left saved.
func (s *Server) statusPost(_ context.Context, in statusPostIn) (any, error) {
	if strings.Join(strings.Fields(in.Headline), " ") == "" {
		return nil, errors.New("a status update needs a headline")
	}
	if !slices.Contains(statusConfidences, in.Confidence) {
		return nil, fmt.Errorf("confidence is one of %s, not %q", strings.Join(statusConfidences, ", "), in.Confidence)
	}
	now := s.clock().UTC()
	own, err := ownEstimate(in, now)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, j, entries, err := s.turnOf(Name("status.post"), operator.TurnStatus)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(entries, func(e operator.Entry) bool { return e.Kind == operator.EntryStatus }) {
		return nil, fmt.Errorf("turn %d already posted its status update: one a turn", t.N)
	}
	eta, err := s.eta(now)
	if err != nil {
		return nil, err
	}
	first, err := s.folder.Once(t.N, statusMark)
	if err != nil {
		return nil, err
	}
	if !first {
		return nil, fmt.Errorf("turn %d already used its status update: one a turn, and a failed post uses it too", t.N)
	}
	if err := s.folder.AppendStatus(statusOf(in, own, eta)); err != nil {
		return nil, fmt.Errorf("turn %d used its status update, but saving it failed, so none is saved: %w", t.N, err)
	}
	all, err := s.folder.Statuses()
	if err == nil && len(all) == 0 {
		err = errors.New("operator/status.jsonl holds no update")
	}
	if err != nil {
		return nil, fmt.Errorf("turn %d saved its status update to operator/status.jsonl, but reading it back failed, so the journal does not hold it: %w", t.N, err)
	}
	saved := all[len(all)-1]
	if err := j.Append(operator.Entry{Kind: operator.EntryStatus, Status: &saved}); err != nil {
		return nil, fmt.Errorf("turn %d saved its status update to operator/status.jsonl, but journaling it failed: %w", t.N, err)
	}
	out := statusPostOut{Done: fmt.Sprintf("turn %d posted its status update", t.N), Path: "operator/status.jsonl", Status: saved, ETA: eta.Run}
	if saved.ETA != nil {
		out.Check = saved.ETA.Check
	}
	return out, nil
}

// ownEstimate is the operator's own estimate in in, read at now, nil when
// it gives none.
func ownEstimate(in statusPostIn, now time.Time) (*operator.Estimate, error) {
	basis := strings.Join(strings.Fields(in.ETABasis), " ")
	if in.ETAFrom == "" && in.ETATo == "" {
		if basis != "" {
			return nil, errors.New("eta_basis needs eta_from and eta_to")
		}
		return nil, nil
	}
	if in.ETAFrom == "" || in.ETATo == "" {
		return nil, errors.New("an estimate needs both eta_from and eta_to")
	}
	if basis == "" {
		return nil, errors.New("an estimate needs eta_basis: what its range rests on")
	}
	from, err := endAt("eta_from", in.ETAFrom, now)
	if err != nil {
		return nil, err
	}
	to, err := endAt("eta_to", in.ETATo, now)
	if err != nil {
		return nil, err
	}
	if to.Before(from) {
		return nil, fmt.Errorf("eta_to, %s, is before eta_from, %s", to.Format(time.RFC3339), from.Format(time.RFC3339))
	}
	if !to.After(now) {
		return nil, fmt.Errorf("eta_to, %s, is not after now, %s", to.Format(time.RFC3339), now.Format(time.RFC3339))
	}
	return &operator.Estimate{From: from, To: to, Basis: basis, Source: events.ETAOperator}, nil
}

// mostETA is how far from now an estimate's end may fall: a run that
// would take longer is no estimate.
const mostETA = 7 * 24 * time.Hour

// endAt is when an estimate's end, as a duration from now or an RFC 3339
// time, falls: neither before now nor more than mostETA after it.
func endAt(field, v string, now time.Time) (time.Time, error) {
	v = strings.TrimSpace(v)
	at := now
	if d, err := time.ParseDuration(v); err == nil {
		at = now.Add(d)
	} else if at, err = time.Parse(time.RFC3339, v); err != nil {
		return time.Time{}, fmt.Errorf("%s is a duration from now, such as 20m or 1h30m, or an RFC 3339 time, not %q", field, v)
	}
	switch {
	case at.Before(now):
		return time.Time{}, fmt.Errorf("%s, %s, is before now, %s: give the time left from now", field, v, now.Format(time.RFC3339))
	case at.Sub(now) > mostETA:
		return time.Time{}, fmt.Errorf("%s, %s, is more than %s from now: give a nearer end, or leave the estimate out when there is nothing to go on", field, v, "7 days")
	}
	return at.UTC(), nil
}

// statusOf is the update in posts at eta's time: with own, the operator's
// estimate, when it gives one, else with the run's estimate as looprail
// computes it when that is known, and with none, which says unknown, when
// it is not. The running step's estimate is never the update's: it says
// when that step ends, not the work. Own range is checked against the
// run's estimate, when known.
func statusOf(in statusPostIn, own *operator.Estimate, eta etaOut) operator.Status {
	st := operator.Status{Time: eta.Now, Headline: in.Headline, Detail: in.Detail, Worries: in.Worries, Confidence: in.Confidence}
	e := eta.Run
	known := e.From != nil && e.To != nil
	switch {
	case own != nil:
		mine := *own
		if known && apart(mine.From.Sub(eta.Now), mine.To.Sub(eta.Now), e.From.Sub(eta.Now), e.To.Sub(eta.Now)) {
			mine.Check = fmt.Sprintf("looprail computes %s from the run's timings, more than %d times apart", e.Text, farApart)
		}
		st.ETA = &mine
	case known:
		st.ETA = &operator.Estimate{From: *e.From, To: *e.To, Basis: e.Says, Source: events.ETAComputed}
	}
	return st
}

// apart says the range lo to hi and the range clo to chi are more than
// farApart times apart: the larger midpoint is more than farApart times
// the smaller.
func apart(lo, hi, clo, chi time.Duration) bool {
	a, b := (lo+hi)/2, (clo+chi)/2
	return max(a, b) > farApart*min(a, b)
}
