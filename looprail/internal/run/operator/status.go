package operator

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// statusFile holds the operator's status updates, one JSON line each,
// oldest first.
const statusFile = "status.jsonl"

// The confidences a status update may state in its estimate.
const (
	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceLow    = "low"
)

var confidences = []string{ConfidenceHigh, ConfidenceMedium, ConfidenceLow}

// The sources of a status update's estimate: the operator's own range, or
// the one looprail computed from the run's timings.
const (
	SourceOperator = "operator"
	SourceComputed = "computed"
)

// Status is what the operator tells a person, unprompted, about the run:
// a one-line headline, a detail paragraph, what worries it, one short line
// each, an estimate of when the work ends and how confident it is. Time is
// when it was posted.
type Status struct {
	Time       time.Time `json:"time"`
	Headline   string    `json:"headline"`
	Detail     string    `json:"detail,omitempty"`
	Worries    []string  `json:"worries,omitempty"`
	ETA        *Estimate `json:"eta,omitempty"`
	Confidence string    `json:"confidence"`
}

// Estimate is the earliest and the latest time the operator says the work
// ends, and what it bases them on. Source is SourceOperator for the
// operator's own range, and SourceComputed, or empty in an older update,
// for looprail's. Check, on the operator's own range, is looprail's range
// when the two differ by more than about 3 times. A status with no
// estimate says the end is unknown.
type Estimate struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Basis  string    `json:"basis,omitempty"`
	Source string    `json:"source,omitempty"`
	Check  string    `json:"check,omitempty"`
}

// Own says e is the operator's own range, not looprail's.
func (e *Estimate) Own() bool { return e != nil && e.Source == SourceOperator }

// tidy is s with its headline and worries each on one line, the worries
// with none empty, and its detail trimmed.
func (s Status) tidy() Status {
	s.Headline, s.Detail = oneLine(s.Headline), strings.TrimSpace(s.Detail)
	var worries []string
	for _, w := range s.Worries {
		if w = oneLine(w); w != "" {
			worries = append(worries, w)
		}
	}
	s.Worries = worries
	if s.ETA != nil {
		e := *s.ETA
		e.Basis, e.Check = oneLine(e.Basis), oneLine(e.Check)
		s.ETA = &e
	}
	return s
}

func (s Status) check() error {
	if oneLine(s.Headline) == "" {
		return errors.New("a status update needs a headline")
	}
	if !slices.Contains(confidences, s.Confidence) {
		return fmt.Errorf("confidence %q is none of %s", s.Confidence, strings.Join(confidences, ", "))
	}
	if e := s.ETA; e != nil {
		if e.From.IsZero() || e.To.IsZero() {
			return errors.New("an estimate needs both its earliest and its latest time")
		}
		if e.To.Before(e.From) {
			return errors.New("an estimate's latest time is before its earliest")
		}
	}
	return nil
}

// Hidden is s with hide applied to its text.
func (s Status) Hidden(hide func(string) string) Status {
	s.Headline, s.Detail, s.Worries = hide(s.Headline), hide(s.Detail), hideAll(hide, s.Worries)
	if s.ETA != nil {
		e := *s.ETA
		e.Basis, e.Check = hide(e.Basis), hide(e.Check)
		s.ETA = &e
	}
	return s
}

// StatusPath is the path of status.jsonl.
func (f *Folder) StatusPath() string { return filepath.Join(f.root, statusFile) }

// AppendStatus checks s, hides its secrets and adds it to the end of
// status.jsonl, stamping its time when it has none.
func (f *Folder) AppendStatus(s Status) error {
	if err := s.check(); err != nil {
		return err
	}
	s = s.tidy().Hidden(f.hidden)
	if s.Time.IsZero() {
		s.Time = time.Now().UTC()
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(f.root, 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(f.StatusPath(), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	// One write, so two processes appending at once do not interleave.
	if _, err := file.Write(append(b, '\n')); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// Statuses reads every status update in status.jsonl, oldest first. With no
// status.jsonl there are none.
func (f *Folder) Statuses() ([]Status, error) {
	b, err := os.ReadFile(f.StatusPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Status
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(nil, len(b)+1)
	for n := 1; sc.Scan(); n++ {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var s Status
		if err := json.Unmarshal(sc.Bytes(), &s); err != nil {
			return nil, fmt.Errorf("%s: line %d: %w", statusFile, n, err)
		}
		out = append(out, s)
	}
	return out, sc.Err()
}
