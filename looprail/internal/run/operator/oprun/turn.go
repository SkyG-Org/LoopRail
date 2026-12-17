package oprun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

// The reasons a turn ran out of its budget.
var (
	errTurnTime   = errors.New("the turn ran out of time")
	errTurnTokens = errors.New("the investigation ran out of tokens")
)

// budgetLimit is the context a turn with a budget of tokens may reach: the
// budget, or 3/4 of the session's window when the harness reported one of
// size and that is less, since a harness compacts near its window's end.
func budgetLimit(tokens, size int) int {
	if size > 0 {
		return min(tokens, size*3/4)
	}
	return tokens
}

// lastWordsBytes is how much of the end of its thoughts and messages a turn
// that ran out keeps.
const lastWordsBytes = 2000

// lastWords is the end of a turn's thoughts and messages, in order, at
// most lastWordsBytes of it.
func lastWords(lines []operator.TurnLine) string {
	var said []string
	for _, l := range lines {
		if text := strings.TrimSpace(l.Text); (l.Kind == "thought" || l.Kind == "message") && text != "" {
			said = append(said, text)
		}
	}
	return tailText(strings.Join(said, "\n\n"), lastWordsBytes)
}

// turnResult is what a turn left: its last message, what its tools
// journalled, what it spent, and, for an investigation, the response.
type turnResult struct {
	text    string
	entries []operator.Entry
	tokens  engine.Tokens
	seconds float64
	// ranOut says why the budget ended the turn, nil when it did not, and
	// lastWords is the end of what the turn thought and said by then.
	ranOut    error
	lastWords string
	// refused is the calls the session was refused in the turn: the agent
	// went on without them, so they are access it did not have.
	refused []harness.Refusal
	// cancelled is a turn whose caller or run stopped waiting for it, and
	// stopped one a person stopped.
	cancelled bool
	stopped   bool
	// err is an error of the operator itself, which stops it.
	err      error
	response *engine.OperatorResponse
	// proposal is the answer a proposal turn proposed.
	proposal *engine.Proposal
	// turn is the turn's record once it started, and result what it gave.
	turn   *operator.TurnRecord
	result string
}

// setCurrent marks t as j's turn, current in its session, for the hooks
// and the watcher. A status turn notes what changed in the run by then.
func (o *Operator) setCurrent(s *session, j *job, t *turnState) {
	s.setCurrent(t)
	o.mu.Lock()
	defer o.mu.Unlock()
	j.turn = t
	if j.kind == operator.TurnStatus {
		j.seen = o.changes
	}
	o.publish()
}

// take runs j as one turn of s: it holds the operator's slot, makes
// turns/<n>/ with the prompt, marks the turn current in s's marker before
// sending it, and reads the journal as each tool call ends and as the turn
// ends. The first prompt of a session holds the brief and the digest of
// the run before the turn's own; a later one only the turn's. A person who
// stops j while it starts, waiting for the slot or before its turn is
// current, stops it as they would its turn.
func (o *Operator) take(ctx context.Context, s *session, j *job) turnResult {
	for _, c := range []context.Context{j.ctx, j.halted} {
		if c != nil {
			var stop context.CancelFunc
			ctx, stop = context.WithCancel(ctx)
			defer stop()
			defer context.AfterFunc(c, stop)()
		}
	}
	if o.cfg.Slots != nil {
		release, err := o.cfg.Slots.Acquire(ctx, LimitKey)
		if err != nil {
			return turnResult{cancelled: !j.stopped(), stopped: j.stopped()}
		}
		defer release()
	}
	if j.stopped() {
		return turnResult{stopped: true}
	}
	if j.runEnded() {
		return turnResult{cancelled: true}
	}
	if j.prompt == "" && len(j.ends) > 0 {
		j.prompt = o.stepsEndedPrompt(j.ends)
	}
	if j.kind == operator.TurnStatus {
		j.whys = append(j.whys, o.startStatus()...)
		j.prompt = statusPrompt(j.whys...)
	}
	if j.kind == operator.TurnReport {
		o.startReport(j)
		j.prompt = o.reportPrompt(j)
	}
	turn, err := o.folder.NewTurn(j.kind)
	if err != nil {
		return turnResult{err: err}
	}
	if j.kind == operator.TurnReport {
		turn.RedrawSeconds = int(o.redrawEvery / time.Second)
		turn.QuietSeconds = int(o.quietOK / time.Second)
	}
	if j.q != nil && j.q.FixFailed != nil {
		turn.FixesTried = j.q.FixFailed.Tried
	}
	dir := o.folder.TurnDir(turn.N)
	if j.request != nil {
		if err := o.folder.WriteQuestion(turn.N, *j.request); err != nil {
			return turnResult{err: err}
		}
	}
	text := o.takeResults() + j.prompt
	if !s.briefed {
		text = o.brief() + "\n" + o.digest(j) + "\n" + text
	}
	prompt := s.out.Hide(text)
	if err := os.WriteFile(filepath.Join(dir, "prompt.md"), []byte(prompt), 0o644); err != nil {
		return turnResult{err: err}
	}
	journal, err := o.folder.Journal(turn.N)
	if err != nil {
		return turnResult{err: err}
	}
	rec := j.record()
	started := time.Now().UTC()
	rec.N, rec.Started, rec.Session = turn.N, &started, s.id
	if err := o.folder.WriteTurn(rec); err != nil {
		return turnResult{err: err}
	}
	lines, err := o.folder.OpenLines(turn.N)
	if err != nil {
		return turnResult{err: err, turn: &rec}
	}
	defer lines.Close()
	tr, err := newTranscript(filepath.Join(dir, "transcript.md"), s.out.Hide, s.out.HideSpan())
	if err != nil {
		return turnResult{err: err, turn: &rec}
	}
	defer tr.close()
	w := o.cfg.Watch
	tr.live = func(n int, kind, text string) {
		lines.Append(operator.TurnLine{N: n, Kind: kind, Text: text})
		if w != nil {
			w.OperatorLine(rec.ID, n, kind, text)
		}
	}
	tr.failed = func(err error) {
		fmt.Fprintf(s.log, "looprail: turn %d's transcript.md is no longer written: %s\n", turn.N, o.hide(err.Error()))
	}
	if err := o.folder.SetCurrent(s.id, turn); err != nil {
		return turnResult{err: err, turn: &rec}
	}
	tctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	t := &turnState{o: o, j: j, rec: rec, journal: journal, tr: tr, cancel: cancel, tokens: j.tokens, hide: s.out.Hide, session: s.id, turn: turn}
	if j.kind == operator.TurnStatus || j.kind == operator.TurnReport {
		// A status or report turn's cap is what it spends, apart from the
		// context its session, kept by the notes lane, already holds.
		t.base = s.contextUsed()
	}
	o.setCurrent(s, j, t)
	defer s.setCurrent(nil)
	limit := time.AfterFunc(j.limit, func() { cancel(errTurnTime) })
	nearLimit := time.AfterFunc(j.limit*3/4, t.timeWindUp)
	start := time.Now()
	s.briefed = true
	s.turns++
	reply, err := s.out.Prompt(tctx, prompt)
	limit.Stop()
	nearLimit.Stop()
	t.finish()
	for _, r := range reply.Refused {
		tr.add("looprail", "refused "+r.Tool+": "+r.Why, false)
	}
	t.read()
	res := turnResult{text: s.out.Hide(reply.Text), entries: t.all(), seconds: time.Since(start).Seconds(), turn: &rec,
		tokens:  engine.Tokens{In: reply.Usage.InputTokens, Out: reply.Usage.OutputTokens, Context: reply.Usage.ContextUsed, Unknown: reply.Usage.Unknown},
		refused: reply.Refused}
	cause := context.Cause(tctx)
	budget := errors.Is(cause, errTurnTime) || errors.Is(cause, errTurnTokens)
	switch {
	case budget && concluded(res.entries):
		// A turn that already responded keeps its response: it is a
		// finished turn, whatever its cancelled prompt answered.
	case budget:
		res.ranOut = cause
	case errors.Is(cause, errStoppedByYou) || j.stopped():
		res.stopped = true
	case ctx.Err() != nil:
		res.cancelled = true
	case refusedOut(err) && !concluded(res.entries):
		// An agent that kept asking for calls it may not make is given up on
		// as one that ran out of budget: what it has so far stands. One that
		// already responded has its response. The text names the calls that
		// ended the turn, not those the agent sent before it saw the end.
		res.ranOut = errors.New(o.hide(refusedText(refusedAtEnd(err))))
	case refusedOut(err):
	case repeatedOut(err) && !concluded(res.entries):
		// An agent that kept making the same failing call is given up on the
		// same way, and the text says which call and its error.
		res.ranOut = errors.New(o.hide(err.Error()))
	case repeatedOut(err):
	case err != nil:
		res.err = fmt.Errorf("turn %d: %w", turn.N, err)
	case j.tokens > 0 && t.over(res.tokens.Context, s.window()) && !concluded(res.entries):
		res.ranOut = errTurnTokens
	}
	return res
}

// refusedOut says err is the end of a turn whose agent asked for more calls
// it may not make than a turn allows.
func refusedOut(err error) bool {
	var perr *harness.PermissionError
	return errors.As(err, &perr)
}

// repeatedOut says err is the end of a turn whose agent made the same
// failing call harness.RepeatLimit times in a row.
func repeatedOut(err error) bool {
	var rerr *harness.RepeatError
	return errors.As(err, &rerr)
}

// refusedAtEnd is the calls the turn was refused up to the one that ended
// it, as err holds them.
func refusedAtEnd(err error) []harness.Refusal {
	var perr *harness.PermissionError
	if !errors.As(err, &perr) {
		return nil
	}
	return perr.Calls
}

// refusedText says what the calls a turn was refused cost it: the turn ended
// because the agent kept asking for them.
func refusedText(calls []harness.Refusal) string {
	tools := make([]string, len(calls))
	for i, c := range calls {
		tools[i] = c.Tool
	}
	return fmt.Sprintf("the turn asked for %d calls it may not make: %s", len(calls), strings.Join(tools, ", "))
}

// concluded says the entries hold a respond, a proposed answer, a give_up
// or a status update.
func concluded(entries []operator.Entry) bool {
	return slices.ContainsFunc(entries, func(e operator.Entry) bool {
		switch e.Kind {
		case operator.EntryResponse, operator.EntryGiveUp, operator.EntryProposedAnswer, operator.EntryStatus, operator.EntryReport:
			return true
		}
		return false
	})
}

// settle records how a turn ended: give_up for one that ran out, and the
// investigation with its tokens, time and verdict, whose response it
// builds.
func (o *Operator) settle(j *job, res turnResult) turnResult {
	if res.cancelled || res.stopped || res.err != nil {
		return res
	}
	gaveUp := slices.ContainsFunc(res.entries, func(e operator.Entry) bool { return e.Kind == operator.EntryGiveUp })
	if res.ranOut != nil && res.turn != nil {
		if lines, err := o.folder.Lines(res.turn.N); err == nil {
			res.lastWords = lastWords(lines)
		}
	}
	if j.kind == operator.TurnStatus {
		// A status turn is routine: one that ran out posts nothing and gives
		// nothing up, and the next one follows.
		res.result = statusResult(res)
		return res
	}
	if j.kind == operator.TurnReport {
		res.result = reportResult(res)
		return res
	}
	if res.ranOut != nil && !gaveUp {
		text := "no answer: " + res.ranOut.Error() + journalSoFar(res.entries)
		if res.lastWords != "" {
			text += "; its last words: " + res.lastWords
		}
		o.emit(engine.OperatorEvent{Kind: engine.OperatorGaveUp, Step: j.step, Item: j.item, Verdict: engine.VerdictGiveUp,
			Text: text, Tokens: &res.tokens, Seconds: res.seconds})
	}
	switch j.kind {
	case operator.TurnAnswer:
		res.result = answerText(res)
		return res
	case operator.TurnReflection:
		res.result = reflectionText(res)
		return res
	case operator.TurnProposal:
		res.proposal = proposed(j.request, res.entries)
		if res.proposal != nil {
			res.result = "proposed " + valueText(res.proposal.Value)
		} else if res.ranOut == nil && !gaveUp {
			o.emit(engine.OperatorEvent{Kind: engine.OperatorGaveUp, Step: j.step, Item: j.item, Verdict: engine.VerdictGiveUp,
				Text: "no proposal: the turn ended without one it could use" + journalSoFar(res.entries), Tokens: &res.tokens, Seconds: res.seconds})
		}
		return res
	case operator.TurnInvestigation:
	default:
		res.result = res.text
		return res
	}
	res.response = o.response(j.q, res)
	res.result = res.response.WhatHappened
	text := res.response.WhatHappened
	if res.response.Verdict == engine.VerdictGiveUp {
		text = "no answer: " + text
	}
	o.emit(engine.OperatorEvent{Kind: engine.OperatorInvestigation, Step: j.step, Item: j.item, Verdict: res.response.Verdict,
		Text: text, Tokens: &res.tokens, Seconds: res.seconds})
	return res
}

// closeTurn records how j's turn ended, in its turn.json once it started,
// tells the watcher, and then clears j from the running jobs. A status
// turn queues the next for the ends of units it left, once one may be.
func (o *Operator) closeTurn(j *job, res turnResult) {
	o.ended(j, res)
	o.mu.Lock()
	defer o.mu.Unlock()
	j.turn = nil
	o.unrun(j)
	if j.kind == operator.TurnStatus {
		o.queueRevision()
	}
	if j.kind == operator.TurnReport {
		o.scheduleReport()
	}
}

// retried records j's turn that failed, as closeTurn does, and keeps j
// running for its next try.
func (o *Operator) retried(j *job, res turnResult) {
	o.ended(j, res)
	o.mu.Lock()
	defer o.mu.Unlock()
	j.turn = nil
	o.publish()
}

// ended writes how j's turn ended to its turn.json once it started, and
// tells the watcher.
func (o *Operator) ended(j *job, res turnResult) {
	rec := j.record()
	if res.turn != nil {
		rec = *res.turn
	}
	ended := time.Now().UTC()
	rec.Ended, rec.Result = &ended, o.hide(res.result)
	switch {
	case res.stopped:
		rec.Outcome = operator.OutcomeStopped
	case res.cancelled:
		rec.Outcome = operator.OutcomeCancelled
	case res.err != nil:
		rec.Outcome, rec.Error = operator.OutcomeFailed, o.hide(res.err.Error())
	case res.ranOut != nil:
		rec.Outcome, rec.Error = operator.OutcomeRanOut, res.ranOut.Error()
	default:
		rec.Outcome = operator.OutcomeDone
	}
	switch {
	case res.response != nil:
		rec.Verdict = res.response.Verdict
	case res.stopped && j.kind == operator.TurnInvestigation:
		rec.Verdict = engine.VerdictStopped
	}
	if rec.N > 0 {
		o.folder.WriteTurn(rec)
	}
	if o.cfg.Watch != nil {
		o.cfg.Watch.OperatorTurn(rec)
	}
}

// journalSoFar says what a turn that ran out had journalled.
func journalSoFar(entries []operator.Entry) string {
	if len(entries) == 0 {
		return "; it journalled nothing"
	}
	kinds := make([]string, len(entries))
	for i, e := range entries {
		kinds[i] = string(e.Kind)
	}
	return "; it journalled " + strings.Join(kinds, ", ")
}

// response builds an investigation's response from its journal: its
// sections when it responded within its budget, else no answer with what
// it looked at.
func (o *Operator) response(q *engine.Question, res turnResult) *engine.OperatorResponse {
	r := &engine.OperatorResponse{Verdict: engine.VerdictGiveUp}
	var resp *operator.Response
	var give *operator.GiveUp
	var rec *operator.Recommendation
	fix := 0
	for _, e := range res.entries {
		switch e.Kind {
		case operator.EntryResponse:
			resp = e.Response
		case operator.EntryGiveUp:
			give = e.GiveUp
		case operator.EntryAnswer:
			rec = e.Answer
		case operator.EntryFixProposal:
			fix = e.Proposal.N
		case operator.EntryAccessRequest:
			r.AccessMissing = append(r.AccessMissing, *e.Access)
		}
	}
	switch {
	case res.ranOut != nil && res.lastWords != "":
		r.WhatHappened = fmt.Sprintf("The investigation was stopped before it ended: %v. Its last thoughts and messages:\n\n%s", res.ranOut, res.lastWords)
	case res.ranOut != nil:
		r.WhatHappened = fmt.Sprintf("The investigation was stopped before it ended: %v.", res.ranOut)
	case give != nil:
		r.WhatHappened = "The investigation found no answer."
	case resp == nil:
		r.WhatHappened = "The investigation ended its turn without a response."
	default:
		r.Verdict, r.WhatHappened, r.LikelyCause, r.Confidence = engine.VerdictAnswer, resp.WhatHappened, resp.LikelyCause, resp.HowSure
		if resp.WouldHelp != "" {
			r.WouldHelp = []string{resp.WouldHelp}
		}
		if resp.Fix != 0 {
			fix = resp.Fix
		}
		if rec == nil && resp.Answer != "" {
			rec = &operator.Recommendation{Choice: resp.Answer, Feedback: resp.Feedback}
		}
	}
	for _, c := range res.refused {
		r.AccessMissing = append(r.AccessMissing, engine.AccessRequest{What: o.hide(c.Tool), Why: o.hide(c.Why)})
	}
	if give != nil {
		r.LookedAt, r.RuledOut, r.WouldHelp = give.LookedAt, give.RuledOut, append(r.WouldHelp, give.WouldHelp...)
	}
	if r.Verdict != engine.VerdictAnswer {
		return r
	}
	if fix != 0 {
		if p, err := o.folder.ReadProposal(fix); err == nil {
			r.Fix = fixProposal(fix, p.Hidden(o.hide))
		}
	}
	if rec != nil && (q != nil && slices.Contains(q.Choices, rec.Choice) || rec.Choice == engine.ActionFix && r.Fix != nil) {
		r.Recommended = &engine.Recommendation{Choice: rec.Choice, Text: rec.Feedback, Evidence: rec.Evidence}
	}
	return r
}

// fixProposal is proposal n as the engine runs it: a script is its one
// command.
func fixProposal(n int, p operator.Proposal) *engine.FixProposal {
	fp := &engine.FixProposal{Number: n, Kind: string(p.Kind), Description: p.Description, Commands: p.Commands, Verify: p.Verify,
		Brief: p.Brief, Reverts: p.Reverts, Checked: p.Checked}
	if p.Script != "" {
		fp.Commands, fp.Script = []string{p.Script}, true
	}
	return fp
}

// answerText is the answer to a person's question: its respond sections,
// or its last message.
func answerText(res turnResult) string {
	for _, e := range slices.Backward(res.entries) {
		if e.Kind != operator.EntryResponse {
			continue
		}
		r := e.Response
		var b strings.Builder
		section := func(head, text string) {
			if strings.TrimSpace(text) != "" {
				fmt.Fprintf(&b, "## %s\n\n%s\n\n", head, strings.TrimSpace(text))
			}
		}
		section("What happened", r.WhatHappened)
		section("Likely cause", strings.TrimSpace(r.LikelyCause+" "+parens(r.HowSure)))
		section("Recommended answer", strings.TrimSpace(r.Answer+" "+r.Feedback))
		section("What else would help", r.WouldHelp)
		return b.String()
	}
	return res.text
}

func parens(s string) string {
	if s == "" {
		return ""
	}
	return "(" + s + ")"
}

// reflectionText is a reflection's last message, with the loop changes it
// proposed that the message does not already hold.
func reflectionText(res turnResult) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(res.text))
	for _, e := range res.entries {
		if e.Kind != operator.EntryLoopChange || strings.Contains(res.text, strings.TrimSpace(e.LoopChange.Diff)) {
			continue
		}
		fmt.Fprintf(&b, "\n\n## Proposed loop change\n\n%s\n\n```diff\n%s\n```", e.LoopChange.Reason, strings.TrimRight(e.LoopChange.Diff, "\n"))
	}
	return b.String()
}

// turnState is the turn in progress, as the session's hooks reach it.
type turnState struct {
	o       *Operator
	j       *job
	rec     operator.TurnRecord
	journal *operator.Journal
	tr      *transcript
	cancel  context.CancelCauseFunc
	tokens  int
	// base is, for a status turn, the session's context as the turn
	// started: what it spends of tokens is what its context grew past
	// base. It is 0 for every other turn, whose budget is the session's
	// whole context.
	base int
	hide func(string) string
	// session is the id of the session that takes the turn, whose marker
	// names turn.
	session string
	turn    operator.Turn

	mu      sync.Mutex
	offset  int64
	entries []operator.Entry
	// wrapUp says the turn passed 3/4 of its time or token budget and its
	// marker says so. marking is set while one call writes the marker, so
	// the context hook and the timers do not write it at once, and writing
	// counts those writes. retry tries again after a write that failed, and
	// failed says one did, which the transcript says only the first time.
	// done is set once the turn's prompt returned: the marker is no longer
	// the turn's to write.
	wrapUp, marking, done, failed bool
	retry                         *time.Timer
	writing                       sync.WaitGroup
}

// context hears the size of the session's context, used, in a window of
// size, while the turn runs. A turn with a token budget that has not
// concluded is asked to respond once what it spent reaches 3/4 of its
// limit, and is cancelled once it passes it.
func (t *turnState) context(used, size int) {
	if concluded(t.all()) {
		return
	}
	if t.tokens <= 0 {
		return
	}
	spent, limit := t.spent(used, size)
	switch {
	case spent > limit:
		t.cancel(errTurnTokens)
	case spent >= limit*3/4:
		t.windUp(fmt.Sprintf("token budget (%d of %d)", spent, limit))
	}
}

// timeWindUp asks a turn that has not concluded to respond once it passed
// 3/4 of its time limit.
func (t *turnState) timeWindUp() {
	if concluded(t.all()) {
		return
	}
	limit := t.j.limit
	t.windUp(fmt.Sprintf("time limit (%s of %s)", seconds(limit*3/4), seconds(limit)))
}

// seconds writes d in seconds, as "225s" or "1.5s".
func seconds(d time.Duration) string {
	return fmt.Sprintf("%gs", d.Seconds())
}

// spent is what the turn spent of its token budget at a context of used,
// in a window of size, and limit what it may spend: its budget, or less
// when the session's context would pass 3/4 of its window first. A turn
// other than a status turn, or one of a fresh session, has a base of 0.
func (t *turnState) spent(used, size int) (spent, limit int) {
	return used - t.base, budgetLimit(t.tokens+t.base, size) - t.base
}

// over says the turn passed its token budget at a context of used, in a
// window of size.
func (t *turnState) over(used, size int) bool {
	spent, limit := t.spent(used, size)
	return spent > limit
}

// windUp marks the turn wrap_up in its session's marker, once, so its tools
// that read close and ask it to respond, and says in its transcript which
// budget, reason, it passed 3/4 of. A write that fails leaves the turn
// unmarked, and is tried again wrapUpRetry later, whether or not the
// harness reports its context. The transcript says only the first failure,
// and then the retry that marks the turn.
func (t *turnState) windUp(reason string) {
	t.mu.Lock()
	if t.wrapUp || t.marking || t.done {
		t.mu.Unlock()
		return
	}
	t.marking = true
	t.writing.Add(1)
	t.mu.Unlock()
	defer t.writing.Done()
	marked := t.turn
	marked.WrapUp = true
	err := t.o.folder.SetCurrent(t.session, marked)
	t.mu.Lock()
	t.marking, t.wrapUp = false, err == nil
	repeated := err != nil && t.failed
	if err != nil {
		t.failed = true
		if t.retry != nil {
			t.retry.Stop()
		}
		t.retry = time.AfterFunc(wrapUpRetry, func() { t.retryWindUp(reason) })
	}
	t.mu.Unlock()
	switch {
	case repeated:
	case err != nil:
		t.tr.add("looprail", "marking the turn wrap_up: "+err.Error(), false)
	default:
		t.tr.add("looprail", "the turn passed 3/4 of its "+reason+": its tools now ask it to respond", false)
	}
}

// wrapUpRetry is how long a turn waits to write its wrap_up marker again
// after a write failed.
const wrapUpRetry = 5 * time.Second

// retryWindUp tries again to mark a turn that has not concluded wrap_up,
// for reason.
func (t *turnState) retryWindUp(reason string) {
	if concluded(t.all()) {
		return
	}
	t.windUp(reason)
}

// finish ends the turn's writes of its marker, once its prompt returned:
// it stops a retry and waits for a write still in progress, so a late
// timer never marks the session's next turn.
func (t *turnState) finish() {
	t.mu.Lock()
	t.done = true
	if t.retry != nil {
		t.retry.Stop()
	}
	t.mu.Unlock()
	t.writing.Wait()
}

// read records the entries the tools journalled since the last read.
func (t *turnState) read() {
	t.mu.Lock()
	defer t.mu.Unlock()
	entries, next, err := t.journal.Since(t.offset)
	t.offset = next
	if err != nil {
		t.tr.add("looprail", "reading the journal: "+err.Error(), false)
	}
	for _, e := range entries {
		e = e.Hidden(t.o.hide)
		t.entries = append(t.entries, e)
		if e.Kind == operator.EntryCommandRequest {
			t.o.askCommand(t.j.step, t.j.item, e.Command.N)
		}
		// An update the tool saved before the run ended is in status.jsonl,
		// so the fronts hear it too.
		if e.Kind == operator.EntryStatus && t.j.kind == operator.TurnStatus && !t.j.runEnded() {
			t.o.postedBy(t.j)
		}
		if e.Kind == operator.EntryReport && t.j.kind == operator.TurnReport {
			t.o.reported(t.j)
		}
		if ev, ok := t.event(e); ok {
			t.o.emit(ev)
		}
	}
}

func (t *turnState) all() []operator.Entry {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.entries)
}

// event is the operator event a journal entry records, when it records
// one.
func (t *turnState) event(e operator.Entry) (engine.OperatorEvent, bool) {
	hide := t.hide
	switch e.Kind {
	case operator.EntryNote:
		text := e.Note.Text
		if len(e.Note.Issues) > 0 {
			text += " Issues: " + strings.Join(e.Note.Issues, "; ")
		}
		return engine.OperatorEvent{Kind: engine.OperatorNote, Step: e.Note.Step, Text: hide(text)}, true
	case operator.EntryTitle:
		return titleEvent(e.Title.Run, operator.CleanTitle(hide(e.Title.Text))), true
	case operator.EntryStatus:
		// read hid the entry's secrets already.
		u := statusUpdate(*e.Status)
		return engine.OperatorEvent{Kind: engine.OperatorStatus, Text: u.Headline, Status: u}, true
	case operator.EntryReport:
		return engine.OperatorEvent{Kind: engine.OperatorReport, Text: reportTitle(e.Report), Report: e.Report}, true
	case operator.EntryScriptWritten:
		return engine.OperatorEvent{Kind: engine.OperatorScript, Step: t.j.step, Item: t.j.item, Text: "wrote script " + e.Script.Name}, true
	case operator.EntryScriptRun:
		return engine.OperatorEvent{Kind: engine.OperatorScript, Step: t.j.step, Item: t.j.item, Text: fmt.Sprintf("ran script %s (run %d)", e.Script.Name, e.Script.Run)}, true
	case operator.EntryFixProposal:
		text := fmt.Sprintf("proposed fix %d", e.Proposal.N)
		if p, err := t.o.folder.ReadProposal(e.Proposal.N); err == nil {
			text += ": " + p.Description
		}
		return engine.OperatorEvent{Kind: engine.OperatorProposal, Step: t.j.step, Item: t.j.item, Text: hide(text)}, true
	case operator.EntryProposedAnswer:
		text := "proposed an answer to the agent's question: " + valueText(e.Proposed.Value)
		if e.Proposed.Text != "" {
			text += ", with: " + e.Proposed.Text
		}
		return engine.OperatorEvent{Kind: engine.OperatorProposal, Step: t.j.step, Item: t.j.item, Text: hide(text)}, true
	case operator.EntryGiveUp:
		if t.j.kind == operator.TurnStatus {
			return engine.OperatorEvent{}, false
		}
		text := "no answer"
		if len(e.GiveUp.WouldHelp) > 0 {
			text += ": would help: " + strings.Join(e.GiveUp.WouldHelp, "; ")
		}
		return engine.OperatorEvent{Kind: engine.OperatorGaveUp, Step: t.j.step, Item: t.j.item, Verdict: engine.VerdictGiveUp, Text: hide(text)}, true
	}
	return engine.OperatorEvent{}, false
}

// transcript writes what a turn's session said and did to its turn folder,
// a block at a time, with the secrets hidden. live, when set, hears each
// block as it grows: its number, its kind and the end of its text so far.
// That end is hidden from a window of the block's end that reaches span
// bytes further back, the length of the longest text hide replaces, and
// those span bytes are dropped once hidden: a secret split across two
// chunks never shows, and each chunk costs no more than the window.
// blocks holds where each block flushed so far is in the file, by its
// number, so replace can rewrite one, and size is the file's size. err is
// the write that broke the file, after which nothing more is written to
// it, and failed, when set, hears it.
type transcript struct {
	mu     sync.Mutex
	f      *os.File
	hide   func(string) string
	span   int
	kind   string
	block  strings.Builder
	n      int
	blocks []blockAt
	size   int64
	live   func(n int, kind, text string)
	err    error
	failed func(error)
}

// blockAt is where a block is in the transcript's file.
type blockAt struct {
	off, len int64
}

// liveText is how much of a block's end live hears.
const liveText = 2000

func newTranscript(path string, hide func(string) string, span int) (*transcript, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return &transcript{f: f, hide: hide, span: span}, nil
}

// add adds a chunk of a block of kind, or, when chunk is false, a line of
// its own, and returns the block's number, -1 when it added nothing.
func (t *transcript) add(kind, text string, chunk bool) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.f == nil || text == "" {
		return -1
	}
	if kind != t.kind || !chunk {
		t.flush()
	}
	if t.block.Len() == 0 {
		t.n++
	}
	t.kind = kind
	t.block.WriteString(text)
	if t.live != nil {
		t.live(t.n-1, kind, t.end())
	}
	if !chunk {
		t.flush()
	}
	return t.n - 1
}

// replace makes text, of kind, block n, a line add wrote: the block is
// rewritten in the file in place, with the blocks after it moved, and then
// live hears it with the same number. A block not yet written, or a closed
// transcript, is left as it is. A broken transcript's file is left as it
// is, and live still hears the line.
func (t *transcript) replace(n int, kind, text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.f == nil || n < 0 || n >= len(t.blocks) {
		return
	}
	if t.err == nil {
		if err := t.rewrite(n, t.blockText(kind, text)); err != nil {
			t.broke(err)
		}
	}
	if t.live != nil {
		t.live(n, kind, tailText(strings.TrimRight(t.hide(text), "\n"), liveText))
	}
}

// rewrite writes block in the file in place of block n, moves the blocks
// after it, and then records where they are. t.mu must be held.
func (t *transcript) rewrite(n int, block string) error {
	at := t.blocks[n]
	rest := make([]byte, t.size-at.off-at.len)
	if _, err := t.f.ReadAt(rest, at.off+at.len); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if _, err := t.f.WriteAt(append([]byte(block), rest...), at.off); err != nil {
		return err
	}
	moved := int64(len(block)) - at.len
	if err := t.f.Truncate(t.size + moved); err != nil {
		return err
	}
	t.size += moved
	t.blocks[n].len = int64(len(block))
	for i := n + 1; i < len(t.blocks); i++ {
		t.blocks[i].off += moved
	}
	return nil
}

// broke marks the transcript broken by err, which failed is told of: its
// file may no longer match blocks and size, so nothing more is written to
// it. t.mu must be held.
func (t *transcript) broke(err error) {
	t.err = err
	if t.failed != nil {
		t.failed(err)
	}
}

// end is the end of the block so far, hidden, at most liveText bytes and
// "…" before it when the block is longer. t.mu must be held.
func (t *transcript) end() string {
	raw := t.block.String()
	from := len(raw) - liveText - t.span
	if from <= 0 {
		return tailText(strings.TrimRight(t.hide(raw), "\n"), liveText)
	}
	// A value that starts before from ends within the window's first span
	// bytes, which hide cannot recognise and so are dropped.
	s := t.hide(raw[from:])
	s = s[min(len(s), t.span):]
	for len(s) > 0 && !utf8.RuneStart(s[0]) {
		s = s[1:]
	}
	s = strings.TrimRight(s, "\n")
	if len(s) > liveText {
		return tailText(s, liveText)
	}
	return "…" + s
}

// tailText is the last most bytes of s, cut on a rune.
func tailText(s string, most int) string {
	if len(s) <= most {
		return s
	}
	s = s[len(s)-most:]
	for len(s) > 0 && !utf8.RuneStart(s[0]) {
		s = s[1:]
	}
	return "…" + s
}

// flush writes the block so far, unless the transcript is broken. t.mu
// must be held.
func (t *transcript) flush() {
	if t.block.Len() == 0 {
		return
	}
	block := t.blockText(t.kind, t.block.String())
	t.block.Reset()
	if t.err != nil {
		return
	}
	if _, err := t.f.WriteAt([]byte(block), t.size); err != nil {
		t.broke(err)
		return
	}
	t.blocks = append(t.blocks, blockAt{off: t.size, len: int64(len(block))})
	t.size += int64(len(block))
}

// blockText is a block of kind as the file holds it, hidden.
func (t *transcript) blockText(kind, text string) string {
	return fmt.Sprintf("### %s\n\n%s\n\n", kind, strings.TrimRight(t.hide(text), "\n"))
}

func (t *transcript) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.flush()
	t.f.Close()
	t.f = nil
}

// valueText is a proposed value as one line of JSON.
func valueText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
