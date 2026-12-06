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
	first, err := s.folder.Once(t.N, statusMark)
	if err != nil {
		return nil, err
	}
	if !first {
		return nil, fmt.Errorf("turn %d already used its status update: one a turn, and a failed post uses it too", t.N)
	}
	if err := s.folder.AppendStatus(statusOf(in, eta)); err != nil {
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
