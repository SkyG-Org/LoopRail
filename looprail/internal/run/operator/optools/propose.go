package optools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

type proposeAnswerIn struct {
	Choice   string   `json:"choice" jsonschema:"The answer to recommend: retry, skip, stop, feedback or ask."`
	Text     string   `json:"text,omitempty" jsonschema:"The text to send with it, ready for a person to send: the feedback, or what to ask."`
	Evidence []string `json:"evidence,omitempty" jsonschema:"What the recommendation rests on, one line each: log lines, files, script results."`
}

type proposeValueIn struct {
	Value    any      `json:"value" jsonschema:"The answer to propose, in the shape of the question's kind: a string for text, true or false for confirm, an option id for choice, a list of option ids for multi_choice, an object of the form's fields for form."`
	Text     string   `json:"text,omitempty" jsonschema:"A note to answer with, ready for a person to send."`
	Evidence []string `json:"evidence,omitempty" jsonschema:"What the proposal rests on, one line each: log lines, files, notes."`
}

type fixStepIn struct {
	Kind        string   `json:"kind" jsonschema:"shell, for a step that runs commands, or agent, for a step an agent runs with a brief."`
	Description string   `json:"description" jsonschema:"What the fix step does, in a sentence."`
	Run         []string `json:"run,omitempty" jsonschema:"A shell step's commands, run in the working folder one after another."`
	Brief       string   `json:"brief,omitempty" jsonschema:"An agent step's brief."`
}

type loopChangeIn struct {
	Diff   string `json:"diff" jsonschema:"A unified diff of the looprail file and its briefs."`
	Reason string `json:"reason" jsonschema:"Why the change makes the loop faster or more reliable."`
}

type accessIn struct {
	What string `json:"what" jsonschema:"What the operator could not reach, in a line."`
	Why  string `json:"why,omitempty" jsonschema:"How it would have helped."`
}

type giveUpIn struct {
	LookedAt  []string `json:"looked_at" jsonschema:"What the investigation looked at, one line each."`
	RuledOut  []string `json:"ruled_out,omitempty" jsonschema:"The causes it ruled out, one line each."`
	WouldHelp []string `json:"would_help,omitempty" jsonschema:"What would help find the cause, one line each."`
}

type respondIn struct {
	WhatHappened string `json:"what_happened" jsonschema:"What happened, in a few short sentences."`
	LikelyCause  string `json:"likely_cause,omitempty" jsonschema:"The likely cause. An investigation needs one."`
	HowSure      string `json:"how_sure,omitempty" jsonschema:"How sure the operator is of the cause: high, medium or low. An investigation needs it."`
	Answer       string `json:"answer,omitempty" jsonschema:"The recommended answer: retry, skip, stop, feedback or ask; the one propose_answer marked by default."`
	Feedback     string `json:"feedback,omitempty" jsonschema:"The text to send with the answer; propose_answer's by default."`
	Fix          int    `json:"fix,omitempty" jsonschema:"The number of the fix step this turn proposed; that one by default."`
	WouldHelp    string `json:"would_help,omitempty" jsonschema:"What else would help."`
}

func (s *Server) proposeTools() []tool {
	return []tool{
		{"propose.answer", typed(s.proposeAnswer),
			"In an investigation: mark one of the failure question's answers as recommended, with the text to send and the evidence. A person decides; nothing is answered."},
		{"propose.value", typed(s.proposeValue),
			"In a proposal turn, once: propose the answer to the question a step's agent asks a person, a value in the shape of its kind, with a note and the evidence. It ends the turn. A value that does not fit the question is refused; call again with one that does. A person accepts or overrides it; nothing is answered."},
		{"propose.fix_step", typed(s.proposeFix),
			"In an investigation, once: propose a fix step, a shell step with its commands or an agent step with its brief, written to operator/proposals/<n>.toml. The open question gains the choice fix, and a person decides whether to run it. Its text runs as written, with the run's environment: reference a secret as ${NAME}, not {{ env.NAME }} or its value; a value or an [env.NAME] is saved as ${NAME}."},
		{"propose.loop_change", typed(s.proposeLoopChange),
			"In a reflection only: propose a change to the looprail file or its briefs, as a diff and its reason. Nothing is changed; a loop change means a new run."},
		{"request_access", typed(s.requestAccess),
			"Say what the operator could not reach and why it would have helped. Each call is one line of the response's \"access I did not have\"."},
		{"give_up", typed(s.giveUp),
			"End an investigation, or a proposal turn, with no answer: what it looked at, ruled out, and what would help. It does not count as resolved."},
		{"respond", typed(s.respond),
			"End an investigation or an answer with the fixed sections: what happened, the likely cause and how sure, the recommended answer with its text, the fix step, the access the operator did not have (\"none\" when it asked for none) and what else would help."},
	}
}

// turn is the turn in progress, read from the marker of the server's
// session in the operator folder on each call, since the server outlives a
// turn, and its journal.
func (s *Server) turn() (operator.Turn, *operator.Journal, error) {
	t, err := s.folder.Current(s.session)
	if errors.Is(err, operator.ErrNoTurn) {
		return operator.Turn{}, nil, errors.New("no operator turn is in progress, so nothing can be recorded")
	}
	if err != nil {
		return operator.Turn{}, nil, err
	}
	j, err := s.folder.Journal(t.N)
	if err != nil {
		return operator.Turn{}, nil, err
	}
	return t, j, nil
}

// turnOf is the turn in progress, which must be of one of kinds and not yet
// ended by respond or give_up, and what its journal holds so far.
func (s *Server) turnOf(call string, kinds ...operator.TurnKind) (operator.Turn, *operator.Journal, []operator.Entry, error) {
	t, j, err := s.turn()
	if err != nil {
		return t, nil, nil, err
	}
	if !slices.Contains(kinds, t.Kind) {
		names := make([]string, len(kinds))
		for i, k := range kinds {
			names[i] = string(k)
		}
		return t, nil, nil, fmt.Errorf("%s works only in a turn of kind %s, and turn %d is a %s turn", call, strings.Join(names, " or "), t.N, t.Kind)
	}
	entries, _, err := j.Since(0)
	if err != nil {
		return t, nil, nil, err
	}
	for _, e := range entries {
		if e.Kind == operator.EntryResponse || e.Kind == operator.EntryGiveUp || e.Kind == operator.EntryProposedAnswer {
			return t, nil, nil, fmt.Errorf("turn %d already ended with %s", t.N, map[operator.EntryKind]string{
				operator.EntryResponse: Name("respond"), operator.EntryGiveUp: Name("give_up"), operator.EntryProposedAnswer: Name("propose.value")}[e.Kind])
		}
	}
	return t, j, entries, nil
}

// answers are the answers propose.answer may recommend: a person's, never
// fix, which only a person picks.
var answers = []string{engine.ActionRetry, engine.ActionSkip, engine.ActionStop, engine.ActionFeedback, engine.ActionAsk}

func checkAnswer(choice string) error {
	if !slices.Contains(answers, choice) {
		return fmt.Errorf("the answer is one of %s, not %q", strings.Join(answers, ", "), choice)
	}
	return nil
}

func (s *Server) proposeAnswer(_ context.Context, in proposeAnswerIn) (any, error) {
	if err := checkAnswer(in.Choice); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, j, _, err := s.turnOf(Name("propose.answer"), operator.TurnInvestigation)
	if err != nil {
		return nil, err
	}
	rec := operator.Recommendation{Choice: in.Choice, Feedback: in.Text, Evidence: joinLines(in.Evidence)}
	if err := j.Append(operator.Entry{Kind: operator.EntryAnswer, Answer: &rec}); err != nil {
		return nil, err
	}
	return done{Done: fmt.Sprintf("%s is marked as the recommended answer; a person decides", in.Choice)}, nil
}

func (s *Server) proposeValue(_ context.Context, in proposeValueIn) (any, error) {
	if in.Value == nil {
		return nil, errors.New("give the value to propose, in the shape of the question's kind")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, j, _, err := s.turnOf(Name("propose.value"), operator.TurnProposal)
	if err != nil {
		return nil, err
	}
	q, err := s.folder.ReadQuestion(t.N)
	if err != nil {
		return nil, err
	}
	v, err := q.Value(askhuman.Answer{Values: in.Value})
	if err != nil {
		return nil, fmt.Errorf("the value does not fit this %s question: %w; propose one that does", q.EffectiveKind(), err)
	}
	p := operator.ProposedAnswer{Value: v, Text: strings.TrimSpace(in.Text), Evidence: joinLines(in.Evidence)}
	if err := j.Append(operator.Entry{Kind: operator.EntryProposedAnswer, Proposed: &p}); err != nil {
		return nil, err
	}
	return done{Done: fmt.Sprintf("turn %d ended with this answer proposed; a person accepts or overrides it", t.N)}, nil
}

type fixOut struct {
	N    int    `json:"n"`
	Path string `json:"path"`
	Done string `json:"done"`
}

func (s *Server) proposeFix(_ context.Context, in fixStepIn) (any, error) {
	p := operator.Proposal{Kind: operator.ProposalKind(in.Kind), Description: in.Description, Commands: in.Run, Brief: in.Brief}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, j, entries, err := s.turnOf(Name("propose.fix_step"), operator.TurnInvestigation)
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(entries, func(e operator.Entry) bool { return e.Kind == operator.EntryFixProposal }); i >= 0 {
		return nil, fmt.Errorf("this turn already proposed fix step %d: one fix step per failure", entries[i].Proposal.N)
	}
	n, err := s.folder.WriteProposal(p)
	if err != nil {
		return nil, err
	}
	if err := j.Append(operator.Entry{Kind: operator.EntryFixProposal, Proposal: &operator.FixProposal{N: n}}); err != nil {
		return nil, err
	}
	return fixOut{N: n, Path: fmt.Sprintf("operator/proposals/%d.toml", n),
		Done: fmt.Sprintf("fix step %d is proposed: the open question offers the choice fix, which runs it as fix-%d once a person picks it", n, n)}, nil
}

func (s *Server) proposeLoopChange(_ context.Context, in loopChangeIn) (any, error) {
	if strings.TrimSpace(in.Diff) == "" || strings.TrimSpace(in.Reason) == "" {
		return nil, errors.New("a loop change needs a diff and a reason")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, j, _, err := s.turnOf(Name("propose.loop_change"), operator.TurnReflection)
	if err != nil {
		return nil, err
	}
	if err := j.Append(operator.Entry{Kind: operator.EntryLoopChange, LoopChange: &operator.LoopChange{Diff: in.Diff, Reason: in.Reason}}); err != nil {
		return nil, err
	}
	return done{Done: "the loop change is proposed; nothing changed, and a loop change means a new run"}, nil
}

func (s *Server) requestAccess(_ context.Context, in accessIn) (any, error) {
	if strings.TrimSpace(in.What) == "" {
		return nil, errors.New("say what the operator could not reach")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, j, _, err := s.turnOf(Name("request_access"), operator.TurnInvestigation, operator.TurnProposal, operator.TurnAnswer, operator.TurnReflection)
	if err != nil {
		return nil, err
	}
	a := operator.AccessRequest{What: oneLine(in.What), Why: oneLine(in.Why)}
	if err := j.Append(operator.Entry{Kind: operator.EntryAccessRequest, Access: &a}); err != nil {
		return nil, err
	}
	return done{Done: "added to the access the operator did not have"}, nil
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

type endOut struct {
	Done     string `json:"done"`
	Sections string `json:"sections"`
}

func (s *Server) giveUp(_ context.Context, in giveUpIn) (any, error) {
	if joinLines(in.LookedAt) == "" {
		return nil, errors.New("say what the investigation looked at")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, j, entries, err := s.turnOf(Name("give_up"), operator.TurnInvestigation, operator.TurnProposal)
	if err != nil {
		return nil, err
	}
	g := operator.GiveUp{LookedAt: in.LookedAt, RuledOut: in.RuledOut, WouldHelp: in.WouldHelp}
	if err := j.Append(operator.Entry{Kind: operator.EntryGiveUp, GiveUp: &g}); err != nil {
		return nil, err
	}
	what, found := "the investigation", "No answer: the investigation found no cause.\n"
	if t.Kind == operator.TurnProposal {
		what, found = "the proposal turn", "No answer: the proposal turn found none to propose.\n"
	}
	var b strings.Builder
	b.WriteString(found)
	list(&b, "Looked at", g.LookedAt)
	list(&b, "Ruled out", g.RuledOut)
	list(&b, "Access I did not have", accessLines(entries))
	list(&b, "What else would help", g.WouldHelp)
	return endOut{Done: what + " ended with no answer", Sections: b.String()}, nil
}

func (s *Server) respond(_ context.Context, in respondIn) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, j, entries, err := s.turnOf(Name("respond"), operator.TurnInvestigation, operator.TurnAnswer)
	if err != nil {
		return nil, err
	}
	r, err := response(in, t.Kind, entries)
	if err != nil {
		return nil, err
	}
	if err := j.Append(operator.Entry{Kind: operator.EntryResponse, Response: &r}); err != nil {
		return nil, err
	}
	return endOut{Done: fmt.Sprintf("turn %d ended with this response", t.N), Sections: sections(r, entries)}, nil
}

// confidences are how sure a response may be of its cause.
var confidences = []string{"high", "medium", "low"}

// response is in checked, with what the turn proposed filled in.
func response(in respondIn, kind operator.TurnKind, entries []operator.Entry) (operator.Response, error) {
	r := operator.Response{WhatHappened: strings.TrimSpace(in.WhatHappened), LikelyCause: strings.TrimSpace(in.LikelyCause),
		HowSure: in.HowSure, Answer: in.Answer, Feedback: in.Feedback, Fix: in.Fix, WouldHelp: strings.TrimSpace(in.WouldHelp)}
	if r.WhatHappened == "" {
		return r, errors.New("say what happened")
	}
	if kind == operator.TurnInvestigation && r.LikelyCause == "" {
		return r, fmt.Errorf("an investigation's response names the likely cause; with none found, call %s", Name("give_up"))
	}
	if r.HowSure != "" || kind == operator.TurnInvestigation {
		if !slices.Contains(confidences, r.HowSure) {
			return r, fmt.Errorf("how_sure is one of %s", strings.Join(confidences, ", "))
		}
	}
	var proposed *operator.Recommendation
	fix := 0
	for _, e := range entries {
		switch e.Kind {
		case operator.EntryAnswer:
			proposed = e.Answer
		case operator.EntryFixProposal:
			fix = e.Proposal.N
		}
	}
	if r.Answer == "" && proposed != nil {
		r.Answer = proposed.Choice
		if r.Feedback == "" {
			r.Feedback = proposed.Feedback
		}
	}
	if r.Answer != "" {
		if err := checkAnswer(r.Answer); err != nil {
			return r, err
		}
	}
	switch {
	case r.Fix == 0:
		r.Fix = fix
	case r.Fix != fix:
		return r, fmt.Errorf("fix %d is not the fix step this turn proposed", r.Fix)
	}
	return r, nil
}

// accessLines are the "access I did not have" lines of a turn: "none" when
// it asked for none.
func accessLines(entries []operator.Entry) []string {
	var out []string
	for _, e := range entries {
		if e.Kind != operator.EntryAccessRequest {
			continue
		}
		line := e.Access.What
		if e.Access.Why != "" {
			line += ": " + e.Access.Why
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return []string{"none"}
	}
	return out
}

// sections writes a response in its fixed sections. The access section
// always appears.
func sections(r operator.Response, entries []operator.Entry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "What happened: %s\n", r.WhatHappened)
	if r.LikelyCause != "" {
		fmt.Fprintf(&b, "Likely cause (how sure: %s): %s\n", r.HowSure, r.LikelyCause)
	}
	if r.Answer != "" {
		fmt.Fprintf(&b, "Recommended answer: %s", r.Answer)
		if r.Feedback != "" {
			fmt.Fprintf(&b, ", with: %s", r.Feedback)
		}
		b.WriteString("\n")
	}
	if r.Fix != 0 {
		fmt.Fprintf(&b, "Fix step: %d (operator/proposals/%d.toml), offered as the choice fix\n", r.Fix, r.Fix)
	}
	list(&b, "Access I did not have", accessLines(entries))
	if r.WouldHelp != "" {
		fmt.Fprintf(&b, "What else would help: %s\n", r.WouldHelp)
	}
	return b.String()
}

func list(b *strings.Builder, heading string, lines []string) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(b, "%s:\n", heading)
	for _, l := range lines {
		fmt.Fprintf(b, "- %s\n", l)
	}
}
