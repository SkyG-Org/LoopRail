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
			"In a status turn, once: post one status update on the run to operator/status.jsonl, with a headline, a detail, the worries and your confidence. It takes no number: looprail adds the estimate itself, as run_eta computes it at the time of the call: the run's, else the running step's when only that one is known, else unknown. It answers with the update as saved."},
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

func (s *Server) statusPost(_ context.Context, in statusPostIn) (any, error) {
	if strings.TrimSpace(in.Headline) == "" {
		return nil, errors.New("a status update needs a headline")
	}
	if !slices.Contains(statusConfidences, in.Confidence) {
		return nil, fmt.Errorf("confidence is one of %s, not %q", strings.Join(statusConfidences, ", "), in.Confidence)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, j, _, err := s.turnOf(Name("status.post"), operator.TurnStatus)
	if err != nil {
		return nil, err
	}
	now := s.clock().UTC()
	eta, err := s.eta(now)
	if err != nil {
		return nil, err
	}
	first, err := s.folder.Once(t.N, statusMark)
	if err != nil {
		return nil, err
	}
	if !first {
		return nil, fmt.Errorf("turn %d already posted its status update: one a turn", t.N)
	}
	st := operator.Status{Time: now, Headline: in.Headline, Detail: in.Detail, Worries: in.Worries, Confidence: in.Confidence}
	e := postedEstimate(eta)
	if e.From != nil {
		st.ETA = &operator.Estimate{From: *e.From, To: *e.To, Basis: e.Says}
	}
	if err := s.folder.AppendStatus(st); err != nil {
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
	return statusPostOut{Done: fmt.Sprintf("turn %d posted its status update", t.N), Path: "operator/status.jsonl", Status: saved, ETA: e}, nil
}

// postedEstimate is the estimate a status update saves: the run's when it
// is known, else the running step's, its basis saying it is the step's and
// why the run's is unknown, else the run's, unknown.
func postedEstimate(eta etaOut) estimateView {
	if eta.Run.From != nil || eta.Step.From == nil {
		return eta.Run
	}
	e := eta.Step
	e.Says = fmt.Sprintf("when step %s ends, not the run: %s; %s", e.Step, eta.Run.Reason, e.Says)
	return e
}
