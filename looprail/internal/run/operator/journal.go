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
)

// EntryKind is the effect of a tool call a journal entry records.
type EntryKind string

const (
	EntryNote          EntryKind = "note"
	EntryScriptWritten EntryKind = "script_written"
	EntryScriptRun     EntryKind = "script_run"
	EntryAnswer        EntryKind = "answer"
	EntryFixProposal   EntryKind = "fix_proposal"
	EntryAccessRequest EntryKind = "access_request"
	EntryGiveUp        EntryKind = "give_up"
	EntryLoopChange    EntryKind = "loop_change"
	EntryResponse      EntryKind = "response"
)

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

// AccessRequest is access the operator did not have.
type AccessRequest struct {
	What string `json:"what"`
	Why  string `json:"why"`
}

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

// Entry is one effect of a tool call: Kind says which, and the field of
// that kind holds it.
type Entry struct {
	Kind       EntryKind       `json:"kind"`
	Time       time.Time       `json:"time"`
	Note       *Note           `json:"note,omitempty"`
	Script     *ScriptEffect   `json:"script,omitempty"`
	Answer     *Recommendation `json:"answer,omitempty"`
	Proposal   *FixProposal    `json:"proposal,omitempty"`
	Access     *AccessRequest  `json:"access,omitempty"`
	GiveUp     *GiveUp         `json:"give_up,omitempty"`
	LoopChange *LoopChange     `json:"loop_change,omitempty"`
	Response   *Response       `json:"response,omitempty"`
}

func (e Entry) check() error {
	set := map[EntryKind]bool{
		EntryNote:          e.Note != nil,
		EntryScriptWritten: e.Script != nil,
		EntryScriptRun:     e.Script != nil,
		EntryAnswer:        e.Answer != nil,
		EntryFixProposal:   e.Proposal != nil,
		EntryAccessRequest: e.Access != nil,
		EntryGiveUp:        e.GiveUp != nil,
		EntryLoopChange:    e.LoopChange != nil,
		EntryResponse:      e.Response != nil,
	}
	has, known := set[e.Kind]
	if !known {
		return fmt.Errorf("%q is no kind of journal entry", e.Kind)
	}
	if !has {
		return fmt.Errorf("a %s entry is missing its %s", e.Kind, e.Kind)
	}
	return nil
}

const journalFile = "journal.jsonl"

// Journal is the append-only record of a turn's tool calls, in its turn's
// folder: the tool server appends to it, and the run's process reads what
// is new when a tool call ends.
type Journal struct {
	path string
}

// Journal opens the journal of turn n, which must have been made.
func (f *Folder) Journal(n int) (*Journal, error) {
	dir := f.TurnDir(n)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("turn %d was never made", n)
	}
	return &Journal{path: filepath.Join(dir, journalFile)}, nil
}

// Path is the journal's file.
func (j *Journal) Path() string { return j.path }

// Append adds e as one line, stamping its time when it has none.
func (j *Journal) Append(e Entry) error {
	if err := e.check(); err != nil {
		return err
	}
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
