package mcpserver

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

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// answer is what provide gives a pending request, one argument per field of
// the reply that answers it: Inputs for the input form; Text, Action, or
// for a typed question Values and Files as well or alone, for a question;
// Continue for a checkpoint or a proceed; Confirm for the confirmation; and
// Action, update or cancel, for the offer to update the files. Files are
// paths of files to give the agent, which provide stores in the run folder
// first.
type answer struct {
	Inputs    map[string]any
	Text      *string
	Action    *string
	Values    any
	Files     []string
	Continue  *bool
	Confirm   *events.ConfirmChoice
	Authorize *events.AuthorizeChoice
}

// The choices of the offer to update the files that an answer's action
// names.
const (
	migrateUpdate = events.MigrateUpdate
	migrateCancel = events.MigrateCancel
)

// The groups of arguments an answer gives, each the reply of a kind of
// request.
const (
	argsInputs    = "inputs"
	argsQuestion  = "text, action, values or files"
	argsContinue  = "continue"
	argsConfirm   = "confirm"
	argsMigrate   = `action "update" or "cancel"`
	argsAuthorize = "authorize"
)

// given are the groups of arguments a gives, in a fixed order.
func (a answer) given() []string {
	var out []string
	if a.Inputs != nil {
		out = append(out, argsInputs)
	}
	if a.Text != nil || a.Action != nil || a.Values != nil || len(a.Files) > 0 {
		out = append(out, argsQuestion)
	}
	if a.Continue != nil {
		out = append(out, argsContinue)
	}
	if a.Confirm != nil {
		out = append(out, argsConfirm)
	}
	if a.Authorize != nil {
		out = append(out, argsAuthorize)
	}
	return out
}

// kind is the kind of request a's arguments answer, as a status names it,
// for a message about a request a names by an id the run does not have.
func (a answer) kind() string {
	switch {
	case a.Inputs != nil:
		return model.KindInputs
	case a.Continue != nil:
		return model.KindCheckpoint
	case a.Confirm != nil:
		return model.KindConfirm
	case a.Authorize != nil:
		return model.KindAuthorize
	}
	return model.KindQuestion
}

// migrates says a is an answer to the offer to update the files: an update
// or a cancel as its action, and nothing else.
func (a answer) migrates() bool {
	return a.Action != nil && (*a.Action == migrateUpdate || *a.Action == migrateCancel) &&
		a.Text == nil && a.Values == nil && len(a.Files) == 0 && a.Inputs == nil && a.Continue == nil && a.Confirm == nil && a.Authorize == nil
}

// answerArgs names the arguments that answer a request of the kind r has.
func answerArgs(r *model.Request) string {
	switch r.Kind {
	case model.KindInputs:
		return argsInputs
	case model.KindCheckpoint, model.KindProceed:
		return argsContinue
	case model.KindConfirm:
		return argsConfirm
	case model.KindAuthorize:
		return argsAuthorize
	case model.KindMigrate:
		return argsMigrate
	}
	return argsQuestion
}

// fit says what is wrong with a as the answer to the open request r, as
// far as its arguments go: an argument of another kind of request, or
// none of r's.
func (a answer) fit(rv runView, r *model.Request) error {
	given := a.given()
	if len(given) == 0 {
		return errors.New("give the answer: inputs for the input form; text, action, values or files for a question; continue for a checkpoint; confirm for the confirmation; action update or cancel for the offer to update the files; or authorize for a sign-in")
	}
	ok := false
	switch r.Kind {
	case model.KindMigrate:
		ok = a.migrates()
	default:
		ok = len(given) == 1 && given[0] == answerArgs(r)
	}
	if ok {
		return nil
	}
	return fmt.Errorf("run %s's request %s is a %s request, answered with %s alone; %s does not fit it%s", rv.facts.ID, r.ID, r.Kind, answerArgs(r), strings.Join(given, " and "), openText(rv))
}

// check says what is wrong with a as the answer to the question q before
// it is sent: an action q does not offer, decline aside for an agent's
// question, values or files for a question that is not typed, or files for
// a human step's typed question. The run checks the value itself.
func (a answer) check(q *model.Request) error {
	if !typed(q) && (a.Values != nil || len(a.Files) > 0) {
		return fmt.Errorf("question %s is not an agent's question or a human step's typed one, and takes no values or files; answer it with text or action", q.ID)
	}
	if typed(q) && !agent(q) && len(a.Files) > 0 {
		return fmt.Errorf("%s question %s is a human step's and takes no files; answer it with values", kindName(q), q.ID)
	}
	if a.Action == nil || slices.Contains(q.Choices, *a.Action) || agent(q) && *a.Action == events.ActionDecline {
		return nil
	}
	if agent(q) {
		if len(q.Choices) == 0 {
			return fmt.Errorf("%s question %s offers no action but decline; answer it with values or text", kindName(q), q.ID)
		}
		return fmt.Errorf("%q is not a choice of %s question %s; choose %s, or decline", *a.Action, kindName(q), q.ID, strings.Join(q.Choices, ", "))
	}
	if len(q.Choices) == 0 {
		return fmt.Errorf("question %s offers no choices; answer it with text", q.ID)
	}
	return fmt.Errorf("%q is not a choice of question %s; choose %s", *a.Action, q.ID, strings.Join(q.Choices, ", "))
}

// provide answers a pending request of the run runID, as a says. id names
// the request, and may be left out when only one open request takes a's
// arguments. An answer to a question waits for the run to take it: one the
// run refuses, as when values do not fit the question's kind, is an error
// that says why, and the question still waits. The answer is a reply,
// which the run takes from any front end, so a run another process runs
// takes it too; when another front end answered the request first, the
// answer is refused, and says the request closed.
func (t *tracker) provide(ctx context.Context, runID, id string, a answer) (runView, error) {
	rv, err := t.one(runID)
	if err != nil {
		return runView{}, err
	}
	if !rv.facts.Live {
		return runView{}, fmt.Errorf("run %s is not running; it is %s", rv.facts.ID, rv.state)
	}
	q, err := request(rv, a, id)
	if err != nil {
		return runView{}, err
	}
	if err := a.fit(rv, q); err != nil {
		return runView{}, err
	}
	if q.Kind == model.KindQuestion {
		if err := a.check(q); err != nil {
			return runView{}, err
		}
	}
	if q.Kind == model.KindAuthorize {
		if r := a.Authorize.Check(); r != nil {
			return runView{}, r
		}
		if len(q.Authorize.Harnesses) == 0 && slices.Contains([]string{events.AuthorizeMethodPick, events.AuthorizeInput, events.AuthorizeSkip}, a.Authorize.Action) {
			return runView{}, &events.AuthorizeRefusal{Field: "authorize.action", Reason: a.Authorize.Action + " answers a sign-in to agent harnesses only: this one signs in to MCP servers"}
		}
	}
	files, err := storeFiles(rv.facts.Dir, q.ID, a.Files)
	if err != nil {
		return runView{}, err
	}
	out, err := t.send(ctx, rv, q, a, files)
	if err != nil {
		removeFiles(files)
	}
	return out, err
}

// answerReply is the reply that answers the open request q with a, and
// files in place of a's, named id.
func answerReply(q *model.Request, a answer, files []string, id string) any {
	meta := events.ReplyMeta{ID: id}
	switch q.Kind {
	case model.KindInputs:
		return events.InputsReply{ReplyMeta: meta, Inputs: a.Inputs}
	case model.KindCheckpoint, model.KindProceed:
		// The request's id is the question it asks, checkpoint or proceed.
		return events.ContinueReply{ReplyMeta: meta, Continue: a.Continue, Question: q.ID}
	case model.KindConfirm:
		return events.ConfirmReply{ReplyMeta: meta, Confirm: a.Confirm}
	case model.KindMigrate:
		return events.MigrateReply{ReplyMeta: meta, Migrate: &events.MigrateChoice{Update: *a.Action == migrateUpdate}}
	case model.KindAuthorize:
		c := *a.Authorize
		c.Form = q.ID
		return events.AuthorizeReply{ReplyMeta: meta, Authorize: &c}
	}
	ans := events.AnswerReply{ReplyMeta: meta, Answer: q.ID, Values: a.Values, Files: files}
	if a.Text != nil {
		ans.Text = *a.Text
	}
	if a.Action != nil {
		ans.Action = *a.Action
	}
	return ans
}

// send appends the reply that answers the open request q of the run rv
// with a, and files in place of a's, and for a question waits for the run
// to take it.
func (t *tracker) send(ctx context.Context, rv runView, q *model.Request, a answer, files []string) (runView, error) {
	id := attach.NewID()
	closed := fmt.Sprintf("the %s request is no longer open: another front end answered it first, or the run moved on", q.Kind)
	o := outgoing{line: answerReply(q, a, files, id), id: id, closed: closed}
	if q.Kind == model.KindQuestion {
		closed = "the question is not open: another front end answered it first, or the run closed it"
		o.closed, o.wait = closed, answerWait
		o.took = func(ev any) bool {
			c, ok := ev.(*events.Closed)
			return ok && c.Reply == id
		}
	}
	since, got, err := t.sendReply(ctx, rv.facts.ID, o)
	if err != nil {
		return runView{}, err
	}
	if q.Kind == model.KindQuestion {
		if got = t.outcome(rv.facts.ID, id); got.refused != "" {
			return runView{}, fmt.Errorf("the run refused the answer to question %s, which still waits: %s", q.ID, got.refused)
		}
		return t.settle(ctx, rv.facts, since, answerWait), nil
	}
	v := t.settle(ctx, rv.facts, since, answerWait)
	// A bad value of the input form or the confirmation stays on its request,
	// which the status shows; a request another front end answered first is
	// an error.
	if got = t.outcome(rv.facts.ID, id); got.gone {
		return runView{}, fmt.Errorf("run %s did not take the answer: %s", rv.facts.ID, got.refused)
	}
	return v, nil
}

// outgoing is a reply the server appends to a run: line, an events reply
// type, named id. took says an event is the outcome of the reply that took
// it, nil when no event says so; closed is what a refusal of not waiting
// says; wait is how long to wait for the reply's outcome.
type outgoing struct {
	line   any
	id     string
	took   func(ev any) bool
	closed string
	wait   time.Duration
}

// replyOutcome is what became of a reply: refused says why the run refused
// it, empty when it took it or said nothing in time, and gone that it
// refused it as not waiting.
type replyOutcome struct {
	refused string
	gone    bool
	taken   bool
}

// sendReply appends o to the run id, and waits up to o.wait for its
// outcome. since counts the run's events a call waits for, as before the
// reply. The run's later refusal of o, before the follow of the run read
// it, is told by outcome.
func (t *tracker) sendReply(ctx context.Context, id string, o outgoing) (since uint64, got replyOutcome, err error) {
	b, err := json.Marshal(o.line)
	if err != nil {
		return 0, replyOutcome{}, err
	}
	fr, reply := t.replyOf(ctx, id)
	w := &answerOutcome{done: make(chan struct{}), took: o.took, closed: o.closed}
	t.mu.Lock()
	since = fr.moved
	if fr.answers == nil {
		fr.answers = map[string]*answerOutcome{}
	}
	fr.answers[o.id] = w
	t.mu.Unlock()
	err = errors.New("the run takes no reply yet")
	if reply != nil {
		err = reply(b)
	}
	if err != nil {
		t.mu.Lock()
		delete(fr.answers, o.id)
		t.mu.Unlock()
		return 0, replyOutcome{}, fmt.Errorf("writing to the run: %w", err)
	}
	if o.wait > 0 {
		timer := time.NewTimer(o.wait)
		defer timer.Stop()
		select {
		case <-w.done:
		case <-timer.C:
		case <-ctx.Done():
		}
	}
	return since, t.peek(id, o.id), nil
}

// peek is what became of the reply named reply to the run id, as far as
// its follow read: the zero outcome while none came.
func (t *tracker) peek(id, reply string) replyOutcome {
	t.mu.Lock()
	defer t.mu.Unlock()
	return peekLocked(t.byID[id], reply)
}

func peekLocked(fr *followed, reply string) replyOutcome {
	w := fr.answers[reply]
	if w == nil {
		return replyOutcome{}
	}
	select {
	case <-w.done:
		return replyOutcome{refused: w.refused, gone: w.gone, taken: w.refused == ""}
	default:
	}
	return replyOutcome{}
}

// outcome is what became of the reply named reply to the run id, as peek
// says, and waits for it no longer. Every reply sendReply sent ends with
// it.
func (t *tracker) outcome(id, reply string) replyOutcome {
	t.mu.Lock()
	defer t.mu.Unlock()
	fr := t.byID[id]
	got := peekLocked(fr, reply)
	delete(fr.answers, reply)
	return got
}

// request finds the open request a answers: the one named id, or with no
// id the only open one a's arguments fit. The proceed request is found
// only by its id.
func request(rv runView, a answer, id string) (*model.Request, error) {
	if id != "" {
		if r := rv.m.Request(id); r != nil {
			return r, nil
		}
		if w := waitNamed(rv.m, id); w != nil {
			return nil, fmt.Errorf("run %s: %s is step %s waiting for: %s, which no answer ends%s", rv.facts.ID, id, w.Step, w.Description, openText(rv))
		}
		return nil, fmt.Errorf("run %s has no open %s request with the id %q%s", rv.facts.ID, a.kind(), id, openText(rv))
	}
	var of []*model.Request
	for _, r := range rv.m.Requests {
		if a.fit(rv, r) != nil {
			continue
		}
		if r.Kind == model.KindProceed {
			return nil, fmt.Errorf("run %s asks whether to continue from a checkpoint that no longer matches; answer it with the id %q%s", rv.facts.ID, model.KindProceed, openText(rv))
		}
		of = append(of, r)
	}
	switch {
	case len(of) == 0 && len(rv.m.Requests) == 1:
		// The one open request names what answers it.
		return nil, a.fit(rv, rv.m.Requests[0])
	case len(of) == 0:
		return nil, fmt.Errorf("run %s is not waiting for an answer of that kind%s", rv.facts.ID, openText(rv))
	case len(of) > 1:
		return nil, fmt.Errorf("run %s has %d open requests that take that answer; name one with id%s", rv.facts.ID, len(of), openText(rv))
	}
	return of[0], nil
}

// waitNamed is the open wait id, nil when none is.
func waitNamed(m *model.Run, id string) *model.Wait {
	for _, w := range m.Waits {
		if w.ID == id {
			return w
		}
	}
	return nil
}

func openText(rv runView) string {
	if len(rv.m.Requests) == 0 {
		return ""
	}
	var parts []string
	for _, r := range rv.m.Requests {
		parts = append(parts, r.ID+" ("+r.Kind+")")
	}
	return "; it waits for " + strings.Join(parts, ", ")
}

// storeFiles stores the files an answer gives question id under the run
// folder dir, and returns the stored paths, which the agent reads.
func storeFiles(dir, id string, paths []string) ([]string, error) {
	var stored []string
	for _, path := range paths {
		got, err := storeFile(dir, id, path)
		if err != nil {
			removeFiles(stored)
			return nil, err
		}
		stored = append(stored, got)
	}
	return stored, nil
}

func storeFile(dir, id, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("the answer's file: %w", err)
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("the answer's file %s is not a regular file", path)
	}
	return askhuman.StoreUpload(dir, id, filepath.Base(path), f)
}

func removeFiles(paths []string) {
	for _, p := range paths {
		os.Remove(p)
	}
}

// replyOf is the run id and the function that appends a reply to it, nil
// when the follow of its runner has not attached within answerWait.
func (t *tracker) replyOf(ctx context.Context, id string) (*followed, func([]byte) error) {
	timer := time.NewTimer(answerWait)
	defer timer.Stop()
	for {
		t.mu.Lock()
		fr, ch := t.byID[id], t.changed
		reply := fr.reply
		t.mu.Unlock()
		if reply != nil {
			return fr, reply
		}
		select {
		case <-ch:
		case <-timer.C:
			return fr, nil
		case <-ctx.Done():
			return fr, nil
		}
	}
}
