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
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// answer is what provide gives a pending request: Inputs for the input
// form; Text, Action, or for an agent's question Values and Files as well
// or alone, for a question; Continue for a checkpoint. Files are paths of
// files to give the agent, which provide stores in the run folder first.
type answer struct {
	Inputs   map[string]any
	Text     *string
	Action   *string
	Values   any
	Files    []string
	Continue *bool
}

// kind is the kind of request the answer is for, as a status names it.
func (a answer) kind() (string, error) {
	question := a.Text != nil || a.Action != nil || a.Values != nil || len(a.Files) > 0
	given := 0
	for _, set := range []bool{a.Inputs != nil, question, a.Continue != nil} {
		if set {
			given++
		}
	}
	switch {
	case given != 1:
		return "", errors.New("give exactly one of inputs (for the input form), text, action, values or files (for a question) or continue (for a checkpoint)")
	case a.Inputs != nil:
		return model.KindInputs, nil
	case a.Continue != nil:
		return model.KindCheckpoint, nil
	}
	return model.KindQuestion, nil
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
	if a.Action == nil || slices.Contains(q.Choices, *a.Action) || agent(q) && *a.Action == actionDecline {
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
// the request, and may be left out when only one of that kind is open. An
// answer to a question waits for the run to take it: one the run refuses,
// as when values do not fit the question's kind, is an error that says
// why, and the question still waits. Only the server's own runs, while
// their runner runs, take an answer from it.
func (t *tracker) provide(ctx context.Context, runID, id string, a answer) (runView, error) {
	kind, err := a.kind()
	if err != nil {
		return runView{}, err
	}
	rv, err := t.one(runID)
	if err != nil {
		return runView{}, err
	}
	switch {
	case rv.facts.Foreign:
		return runView{}, fmt.Errorf("run %s is run by %s, which this server did not start, so it cannot answer it; the server only reports such a run. Use the looprail command line in a terminal: looprail runs answer '%s' to answer it, or stop the process", rv.facts.ID, ownerText(rv.facts.PID), rv.facts.Dir)
	case !rv.facts.Live:
		return runView{}, fmt.Errorf("run %s is not running; it is %s", rv.facts.ID, rv.state)
	}
	q, err := request(rv, kind, id)
	if err != nil {
		return runView{}, err
	}
	if kind == model.KindQuestion {
		if err := a.check(q); err != nil {
			return runView{}, err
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

// send appends the reply that answers the open request q of the run rv
// with a, and files in place of a's, and for a question waits for the run
// to take it.
func (t *tracker) send(ctx context.Context, rv runView, q *model.Request, a answer, files []string) (runView, error) {
	meta := events.ReplyMeta{ID: attach.NewID()}
	var line any
	switch q.Kind {
	case model.KindInputs:
		line = events.InputsReply{ReplyMeta: meta, Inputs: a.Inputs}
	case model.KindCheckpoint, model.KindProceed:
		// The request's id is the question it asks, checkpoint or proceed.
		line = events.ContinueReply{ReplyMeta: meta, Continue: a.Continue, Question: q.ID}
	default:
		ans := map[string]any{"id": meta.ID, "answer": q.ID}
		if a.Text != nil {
			ans["text"] = *a.Text
		}
		if a.Action != nil {
			ans["action"] = *a.Action
		}
		if a.Values != nil {
			ans["values"] = a.Values
		}
		if len(files) > 0 {
			ans["files"] = files
		}
		line = ans
	}
	b, err := json.Marshal(line)
	if err != nil {
		return runView{}, err
	}
	fr, reply := t.replyOf(ctx, rv.facts.ID)
	t.mu.Lock()
	since := fr.moved
	var wait *answerOutcome
	if q.Kind == model.KindQuestion {
		wait = &answerOutcome{done: make(chan struct{})}
		if fr.answers == nil {
			fr.answers = map[string]*answerOutcome{}
		}
		fr.answers[meta.ID] = wait
	}
	t.mu.Unlock()
	err = errors.New("the run takes no reply yet")
	if reply != nil {
		err = reply(b)
	}
	if err != nil {
		t.mu.Lock()
		delete(fr.answers, meta.ID)
		t.mu.Unlock()
		return runView{}, fmt.Errorf("writing to the run: %w", err)
	}
	if wait != nil {
		if refused := t.awaitAnswer(ctx, fr, meta.ID, wait); refused != "" {
			return runView{}, fmt.Errorf("the run refused the answer to question %s, which still waits: %s", q.ID, refused)
		}
	}
	return t.settle(ctx, rv.facts, since, answerWait), nil
}

// awaitAnswer waits up to answerWait for the run to take or refuse the
// answer sent in the reply named reply, and says why it refused it, empty
// when it took it or said nothing in time.
func (t *tracker) awaitAnswer(ctx context.Context, fr *followed, reply string, w *answerOutcome) string {
	timer := time.NewTimer(answerWait)
	defer timer.Stop()
	select {
	case <-w.done:
	case <-timer.C:
	case <-ctx.Done():
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(fr.answers, reply)
	select {
	case <-w.done:
		return w.refused
	default:
		return ""
	}
}

// request finds the open request of the kind a status names, named id, or
// the only open one of that kind when id is empty. The proceed request is
// found only by its id.
func request(rv runView, kind, id string) (*model.Request, error) {
	var of []*model.Request
	for _, r := range rv.m.Requests {
		if requestKind(r) != kind {
			continue
		}
		if id != "" && r.ID == id {
			return r, nil
		}
		if id == "" && r.Kind == model.KindProceed {
			return nil, fmt.Errorf("run %s asks whether to continue from a checkpoint that no longer matches; answer it with the id %q%s", rv.facts.ID, model.KindProceed, openText(rv))
		}
		of = append(of, r)
	}
	switch w := waitNamed(rv.m, id); {
	case id != "" && w != nil:
		return nil, fmt.Errorf("run %s: %s is step %s waiting for: %s, which no answer ends%s", rv.facts.ID, id, w.Step, w.Description, openText(rv))
	case id != "":
		return nil, fmt.Errorf("run %s has no open %s request with the id %q%s", rv.facts.ID, kind, id, openText(rv))
	case len(of) == 0:
		return nil, fmt.Errorf("run %s is not waiting for an answer of that kind%s", rv.facts.ID, openText(rv))
	case len(of) > 1:
		return nil, fmt.Errorf("run %s has %d open %ss; name one with id%s", rv.facts.ID, len(of), kind, openText(rv))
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
		parts = append(parts, r.ID+" ("+requestKind(r)+")")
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

func ownerText(pid int) string {
	if pid > 0 {
		return fmt.Sprintf("process %d", pid)
	}
	return "another process"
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
