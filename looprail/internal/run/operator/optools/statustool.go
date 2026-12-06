package optools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

type statusPostIn struct {
	Headline   string   `json:"headline" jsonschema:"One line on where the run is, for a person who has not watched it."`
	Detail     string   `json:"detail,omitempty" jsonschema:"One short paragraph on what happened since the last update and what runs now."`
	Worries    []string `json:"worries,omitempty" jsonschema:"What worries you, one short line each; none when nothing does."`
	Confidence string   `json:"confidence" jsonschema:"How sure you are of the update: high, medium or low."`
}

func (s *Server) statusTools() []tool {
	return []tool{
		{"status.post", typed(s.statusPost),
			"In a status turn, once: post one status update on the run to operator/status.jsonl, with a headline, a detail, the worries and your confidence. It takes no number: looprail adds the run's estimate itself, as run_eta computes it at the time of the call, or saves it as unknown when run_eta says the run's is unknown. It answers with the update as saved."},
	}
}

// statusMark marks, in a turn's folder, the status turn that posted its
// update.
const statusMark = "status-posted"

var statusConfidences = []string{operator.ConfidenceHigh, operator.ConfidenceMedium, operator.ConfidenceLow}

type statusPostOut struct {
	Done   string          `json:"done"`
	Path   string          `json:"path"`
	Status operator.Status `json:"status"`
	ETA    estimateView    `json:"eta"`
}

// statusPost saves the update, then journals it, then marks the turn as
// posted, so a call that fails before the journal entry leaves the turn's
// one post unused. The turn's journal, not the mark, says it posted: s.mu
// keeps the calls one at a time, so two cannot both find it unposted.
func (s *Server) statusPost(_ context.Context, in statusPostIn) (any, error) {
	if strings.Join(strings.Fields(in.Headline), " ") == "" {
		return nil, errors.New("a status update needs a headline")
	}
	if !slices.Contains(statusConfidences, in.Confidence) {
		return nil, fmt.Errorf("confidence is one of %s, not %q", strings.Join(statusConfidences, ", "), in.Confidence)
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
	now := s.clock().UTC()
	eta, err := s.eta(now)
	if err != nil {
		return nil, err
	}
	if err := s.folder.AppendStatus(statusOf(in, eta)); err != nil {
		return nil, err
	}
	all, err := s.folder.Statuses()
	if err != nil {
		return nil, err
	}
	saved := all[len(all)-1]
	if err := j.Append(operator.Entry{Kind: operator.EntryStatus, Status: &saved}); err != nil {
		return nil, err
	}
	if _, err := s.folder.Once(t.N, statusMark); err != nil {
		return nil, err
	}
	return statusPostOut{Done: fmt.Sprintf("turn %d posted its status update", t.N), Path: "operator/status.jsonl", Status: saved, ETA: eta.Run}, nil
}

// statusOf is the update in posts at eta's time: with the run's estimate
// when it is known, and with none, which says unknown, when it is not. The
// running step's estimate is never the update's: it says when that step
// ends, not the work.
func statusOf(in statusPostIn, eta etaOut) operator.Status {
	st := operator.Status{Time: eta.Now, Headline: in.Headline, Detail: in.Detail, Worries: in.Worries, Confidence: in.Confidence}
	if e := eta.Run; e.From != nil && e.To != nil {
		st.ETA = &operator.Estimate{From: *e.From, To: *e.To, Basis: e.Says}
	}
	return st
}
