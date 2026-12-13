package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
)

// The outcomes of a turn, as its record holds them.
const (
	// OutcomeDone is a turn that ended as its session ended it.
	OutcomeDone = "done"
	// OutcomeStopped is a turn a person stopped, running or queued.
	OutcomeStopped = "stopped"
	// OutcomeCancelled is a turn whose caller or run stopped waiting for it.
	OutcomeCancelled = "cancelled"
	// OutcomeRanOut is a turn its time or token budget ended.
	OutcomeRanOut = "ran_out"
	// OutcomeFailed is a turn whose session failed.
	OutcomeFailed = "failed"
)

// TurnRecord is what a turn is for and, once it ended, how: turns/<n>/turn.json
// holds it. ID names the turn while it waits and runs, so a person can stop
// it; N is 0 for a turn that never started.
type TurnRecord struct {
	ID   string   `json:"id,omitempty"`
	N    int      `json:"n,omitempty"`
	Kind TurnKind `json:"kind"`
	// Step and Item are the step the turn is about, empty for the run.
	// Steps are the steps a note turn writes a note on, one each, when it
	// takes several at once; Step is then the first of them.
	Step  string   `json:"step,omitempty"`
	Item  *int     `json:"item,omitempty"`
	Steps []string `json:"steps,omitempty"`
	// Session is the id of the operator session that took the turn, the
	// process id of looprail and a count: turns/current-<session>.json
	// marked the turn while it ran.
	Session string `json:"session,omitempty"`
	// Ask is the question a person put to the operator.
	Ask     string     `json:"ask,omitempty"`
	Queued  time.Time  `json:"queued"`
	Started *time.Time `json:"started,omitempty"`
	Ended   *time.Time `json:"ended,omitempty"`
	Outcome string     `json:"outcome,omitempty"`
	// Verdict is how an investigation ended, as its operator.investigation
	// event has it.
	Verdict string `json:"verdict,omitempty"`
	// Result is what the turn gave: an answer, a reflection, an
	// investigation's what happened, or a note's last message.
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
	// Reply is the id of the --std reply that asked for the turn, as
	// WithReply gave it. turn.json leaves it out, as it does ID.
	Reply string `json:"reply,omitempty"`
}

type replyKey struct{}

// WithReply is ctx carrying id, the id of the --std reply that puts a
// question or a reflection to the operator, so the records of the turn it
// makes carry it as Reply.
func WithReply(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, replyKey{}, id)
}

// ReplyOf is the reply id WithReply put in ctx, empty when none.
func ReplyOf(ctx context.Context) string {
	id, _ := ctx.Value(replyKey{}).(string)
	return id
}

// Work is what the operator does now and what waits for it: Running holds
// every turn that runs, or was taken from a queue and waits for the
// operator's slot, and Queue the turns queued behind them, each oldest
// first.
type Work struct {
	Running []TurnRecord `json:"running,omitempty"`
	Queue   []TurnRecord `json:"queue,omitempty"`
}

// Watcher hears the operator at work, as a front end shows it live. Work
// is called each time a running turn or the queue changes, Line with each
// line of a running turn, by its id, and Turn once a turn ended, or was
// dropped from the queue. Line's n counts the turn's lines from 0: a line
// heard again with the same n replaces it, as a thought grows. Its text is
// the whole line so far, with the run's secrets hidden. None may block.
type Watcher interface {
	OperatorWork(Work)
	OperatorLine(id string, n int, kind, text string)
	OperatorTurn(TurnRecord)
}

// Stopper is a Handle that can stop a turn by its id: the current one, or
// one that waits. It fails when no such turn runs or waits.
type Stopper interface {
	Stop(id string) error
}

// ErrNoSuchTurn is what Stop fails with when no turn of that id runs or
// waits.
var ErrNoSuchTurn = errors.New("the operator runs no such turn and has none waiting")

const (
	turnFile       = "turn.json"
	transcriptFile = "transcript.md"
)

// WriteTurn writes r to turns/<r.N>/turn.json, with the secrets hidden.
func (f *Folder) WriteTurn(r TurnRecord) error {
	r.Ask, r.Result, r.Error = f.hidden(r.Ask), f.hidden(r.Result), f.hidden(r.Error)
	r.ID, r.Reply = "", ""
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return fsx.Replace(filepath.Join(f.TurnDir(r.N), turnFile), append(b, '\n'), fsx.Options{})
}

// Turns reads every turns/<n>/turn.json, oldest first. A turn folder with
// none, as one an older looprail made, is left out.
func (f *Folder) Turns() ([]TurnRecord, error) {
	ns, err := numbers(filepath.Join(f.root, turnsDir), numbered{})
	if err != nil {
		return nil, err
	}
	var out []TurnRecord
	for _, n := range ns {
		b, err := os.ReadFile(filepath.Join(f.TurnDir(n), turnFile))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var r TurnRecord
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("turn %d: %w", n, err)
		}
		out = append(out, r)
	}
	return out, nil
}

// Transcript reads turns/<n>/transcript.md.
func (f *Folder) Transcript(n int) (string, error) {
	b, err := os.ReadFile(filepath.Join(f.TurnDir(n), transcriptFile))
	return string(b), err
}

// TranscriptLine is one block of a transcript: its kind and its text.
type TranscriptLine struct {
	Kind string
	Text string
}

// transcriptKinds are the kinds of block a transcript holds.
var transcriptKinds = []string{"thought", "message", "tool", "looprail"}

// ParseTranscript splits a transcript into its blocks, as the run wrote
// them: a "### <kind>" line, a blank line, the text and a blank line. A
// "### " line in a block's text that names no kind stays in the text.
func ParseTranscript(text string) []TranscriptLine {
	var out []TranscriptLine
	for line := range strings.Lines(text) {
		if kind, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "### "); ok && slices.Contains(transcriptKinds, kind) {
			out = append(out, TranscriptLine{Kind: kind})
			continue
		}
		if len(out) > 0 {
			out[len(out)-1].Text += line
		}
	}
	for i := range out {
		out[i].Text = strings.TrimSpace(out[i].Text)
	}
	return out
}
