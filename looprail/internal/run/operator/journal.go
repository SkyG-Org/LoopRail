package operator

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// EntryKind is the effect of a tool call a journal entry records.
type EntryKind string

const (
	EntryNote          EntryKind = "note"
	EntryTitle         EntryKind = "title"
	EntryScriptWritten EntryKind = "script_written"
	EntryScriptRun     EntryKind = "script_run"
	EntryAnswer        EntryKind = "answer"
	EntryFixProposal   EntryKind = "fix_proposal"
	EntryAccessRequest EntryKind = "access_request"
	EntryGiveUp        EntryKind = "give_up"
	EntryLoopChange    EntryKind = "loop_change"
	EntryResponse      EntryKind = "response"
	// EntryProposedAnswer ends a proposal turn with the answer it proposes.
	EntryProposedAnswer EntryKind = "proposed_answer"
	// EntryCommandRequest asks a person to run the command the tool call
	// wrote to commands/<n>.json.
	EntryCommandRequest EntryKind = "command_request"
	// EntryStatus posts a status update on the run, which status.jsonl
	// also holds.
	EntryStatus EntryKind = "status"
	// EntryReport posts a progress report on the run, which reports.jsonl
	// also holds.
	EntryReport EntryKind = "report"
	// EntryReportRefused records a report.post try that saved nothing, a
	// refusal or a report that failed its check, with what was wrong, so
	// the turn counts its tries from its journal.
	EntryReportRefused EntryKind = "report_refused"
)

// Title is the run's title the operator set, as title.txt holds it. Run
// names the for_each item's run of a looprail step it titles instead, as
// run-waves[0]/single-ticket[2], whose own operator/title.txt holds it.
type Title struct {
	Text string `json:"text"`
	Run  string `json:"run,omitempty"`
}

// ScriptEffect names a script written, or the run of one.
type ScriptEffect struct {
	Name string `json:"name"`
	Run  int    `json:"run,omitempty"`
}

// Recommendation marks one of the open question's choices as the
// recommended answer.
type Recommendation struct {
	Choice   string `json:"choice"`
	Feedback string `json:"feedback,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// FixProposal points to the proposal a tool call wrote.
type FixProposal struct {
	N int `json:"n"`
}

// CommandRequest points to the command a tool call asked a person to run.
type CommandRequest struct {
	N int `json:"n"`
}

// AccessRequest is access the operator did not have, as a failure's
// operator response lists it.
type AccessRequest = events.AccessRequest

// GiveUp ends an investigation with no answer.
type GiveUp struct {
	LookedAt  []string `json:"looked_at"`
	RuledOut  []string `json:"ruled_out"`
	WouldHelp []string `json:"would_help"`
}

// LoopChange is an edit to the file or its briefs a reflection proposes.
type LoopChange struct {
	Diff   string `json:"diff"`
	Reason string `json:"reason"`
}

// Response is the fixed sections that end an investigation or an answer.
type Response struct {
	WhatHappened string `json:"what_happened"`
	LikelyCause  string `json:"likely_cause"`
	HowSure      string `json:"how_sure"`
	Answer       string `json:"answer,omitempty"`
	Feedback     string `json:"feedback,omitempty"`
	Fix          int    `json:"fix,omitempty"`
	WouldHelp    string `json:"would_help,omitempty"`
}

// ProposedAnswer is the answer a proposal turn proposes to an agent's question:
// a value in the question's kind, a note to answer with, and what it rests on.
type ProposedAnswer struct {
	Value    any    `json:"value"`
	Text     string `json:"text,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// Entry is one effect of a tool call: Kind says which, and the field of
// that kind holds it.
type Entry struct {
	Kind       EntryKind       `json:"kind"`
	Time       time.Time       `json:"time"`
	Note       *Note           `json:"note,omitempty"`
	Title      *Title          `json:"title,omitempty"`
	Script     *ScriptEffect   `json:"script,omitempty"`
	Answer     *Recommendation `json:"answer,omitempty"`
	Proposal   *FixProposal    `json:"proposal,omitempty"`
	Access     *AccessRequest  `json:"access,omitempty"`
	GiveUp     *GiveUp         `json:"give_up,omitempty"`
	LoopChange *LoopChange     `json:"loop_change,omitempty"`
	Response   *Response       `json:"response,omitempty"`
	Proposed   *ProposedAnswer `json:"proposed,omitempty"`
	Command    *CommandRequest `json:"command,omitempty"`
	Status     *Status         `json:"status,omitempty"`
	Report     json.RawMessage `json:"report,omitempty"`
	Refused    []string        `json:"refused,omitempty"`
}

func (e Entry) check() error {
	set := map[EntryKind]bool{
		EntryNote:           e.Note != nil,
		EntryTitle:          e.Title != nil,
		EntryScriptWritten:  e.Script != nil,
		EntryScriptRun:      e.Script != nil,
		EntryAnswer:         e.Answer != nil,
		EntryFixProposal:    e.Proposal != nil,
		EntryAccessRequest:  e.Access != nil,
		EntryGiveUp:         e.GiveUp != nil,
		EntryLoopChange:     e.LoopChange != nil,
		EntryResponse:       e.Response != nil,
		EntryProposedAnswer: e.Proposed != nil,
		EntryCommandRequest: e.Command != nil,
		EntryStatus:         e.Status != nil,
		EntryReport:         len(e.Report) > 0,
		EntryReportRefused:  len(e.Refused) > 0,
	}
	has, known := set[e.Kind]
	if !known {
		return fmt.Errorf("%q is no kind of journal entry", e.Kind)
	}
	if !has {
		return fmt.Errorf("a %s entry is missing its %s", e.Kind, e.Kind)
	}
	if e.Kind == EntryStatus {
		return e.Status.check()
	}
	return nil
}

// Hidden is e with hide applied to its text.
func (e Entry) Hidden(hide func(string) string) Entry {
	if e.Note != nil {
		n := e.Note.Hidden(hide)
		e.Note = &n
	}
	if e.Status != nil {
		s := e.Status.Hidden(hide)
		e.Status = &s
	}
	if len(e.Report) > 0 {
		if r, err := hideReport(hide, e.Report); err == nil {
			e.Report = r
		}
	}
	if e.Refused != nil {
		e.Refused = hideAll(hide, e.Refused)
	}
	if e.Title != nil {
		e.Title = &Title{Text: hide(e.Title.Text), Run: e.Title.Run}
	}
	if e.Answer != nil {
		a := *e.Answer
		a.Feedback, a.Evidence = hide(a.Feedback), hide(a.Evidence)
		e.Answer = &a
	}
	if e.Access != nil {
		a := AccessRequest{What: hide(e.Access.What), Why: hide(e.Access.Why)}
		e.Access = &a
	}
	if e.GiveUp != nil {
		g := GiveUp{LookedAt: hideAll(hide, e.GiveUp.LookedAt), RuledOut: hideAll(hide, e.GiveUp.RuledOut), WouldHelp: hideAll(hide, e.GiveUp.WouldHelp)}
		e.GiveUp = &g
	}
	if e.LoopChange != nil {
		c := LoopChange{Diff: hide(e.LoopChange.Diff), Reason: hide(e.LoopChange.Reason)}
		e.LoopChange = &c
	}
	if e.Proposed != nil {
		p := *e.Proposed
		p.Value, p.Text, p.Evidence = hideValue(hide, p.Value), hide(p.Text), hide(p.Evidence)
		e.Proposed = &p
	}
	if e.Response != nil {
		r := *e.Response
		r.WhatHappened, r.LikelyCause, r.HowSure = hide(r.WhatHappened), hide(r.LikelyCause), hide(r.HowSure)
		r.Feedback, r.WouldHelp = hide(r.Feedback), hide(r.WouldHelp)
		e.Response = &r
	}
	return e
}

const journalFile = "journal.jsonl"

// Journal is the append-only record of a turn's tool calls, in its turn's
// folder: the tool server appends to it, and the run's process reads what
// is new when a tool call ends.
type Journal struct {
	path string
	hide func(string) string
}

// Journal opens the journal of turn n, which must have been made.
func (f *Folder) Journal(n int) (*Journal, error) {
	dir := f.TurnDir(n)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("turn %d was never made", n)
	}
	return &Journal{path: filepath.Join(dir, journalFile), hide: f.hidden}, nil
}

// Path is the journal's file.
func (j *Journal) Path() string { return j.path }

// Append adds e, its secrets hidden, as one line, stamping its time when
// it has none.
func (j *Journal) Append(e Entry) error {
	if err := e.check(); err != nil {
		return err
	}
	e = e.Hidden(j.hide)
	if e.Time.IsZero() {
		e.Time = time.Now().UTC()
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(j.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	// One write per entry, so a reader sees a whole line or none of it.
	if _, err := file.Write(append(b, '\n')); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// Since reads the entries after the byte offset from, and returns them with
// the offset to read from next time. A line still being written is left for
// the next read. With no journal yet there is nothing new.
func (j *Journal) Since(from int64) ([]Entry, int64, error) {
	file, err := os.Open(j.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, from, nil
	}
	if err != nil {
		return nil, from, err
	}
	defer file.Close()
	if _, err := file.Seek(from, io.SeekStart); err != nil {
		return nil, from, err
	}
	b, err := io.ReadAll(file)
	if err != nil {
		return nil, from, err
	}
	var out []Entry
	for {
		line, rest, ok := bytes.Cut(b, []byte("\n"))
		if !ok {
			return out, from, nil
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return out, from, fmt.Errorf("%s at byte %d: %w", journalFile, from, err)
		}
		out = append(out, e)
		from += int64(len(line)) + 1
		b = rest
	}
}

// hideValue is v, a value in a question's kind, with hide applied to each
// of its strings. A number a secret is hidden from becomes the text that
// hiding leaves. A value with no secret in it is v as it is.
func hideValue(hide func(string) string, v any) any {
	b, err := json.Marshal(v)
	if err != nil || hide(string(b)) == string(b) {
		return v
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var plain any
	if err := d.Decode(&plain); err != nil {
		return hide(string(b))
	}
	return hideJSON(hide, plain)
}

func hideJSON(hide func(string) string, v any) any {
	switch v := v.(type) {
	case string:
		return hide(v)
	case json.Number:
		if s := hide(v.String()); s != v.String() {
			return s
		}
		return v
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = hideJSON(hide, x)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = hideJSON(hide, x)
		}
		return out
	}
	return v
}
