package kinds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// apiWait is until.api (LRP-0045): the request of an api step, rendered
// once as the step starts and sent again and again, each answer put to the
// tests until one ends the wait. Two requests never overlap, and poll is
// the pause from the end of one to the start of the next. Every attempt,
// and so every retry and every resume, sends its first request at once.
type apiWait struct {
	api   *spec.WaitAPI
	req   *apiRequest
	pause func(ctx context.Context, d time.Duration) error
	// answerWithin is how long one request may wait for its answer before
	// it counts as unanswered.
	answerWithin time.Duration
	// last is the last answer of the attempt, and ended the one that ended
	// its wait.
	last, ended *reply
}

// apiWait renders the request of until.api, resolving env from sec.
func (w Wait) apiWait(t *engine.Task, a *spec.WaitAPI, sec *secrets) (condition, error) {
	req, err := renderRequest(requestFields{url: a.URLT, method: a.Method, headers: a.HeadersT, body: a.Body}, sec, t.Scope)
	if err != nil {
		return nil, fmt.Errorf("until.api: %w", err)
	}
	pause := w.pause
	if pause == nil {
		pause = sleep
	}
	within := w.answerWithin
	if within == 0 {
		within = answerWithin
	}
	return &apiWait{api: a, req: req, pause: pause, answerWithin: within}, nil
}

func (a *apiWait) until() string { return spec.UntilAPI }

func (a *apiWait) begin(*engine.Task, bool, bool) error {
	a.last, a.ended = nil, nil
	return nil
}

func (a *apiWait) close() {}

// hold sends the request until an answer ends the wait or fails it, or
// max_unanswered requests in a row get no answer. Any answer sets that
// count back to zero.
func (a *apiWait) hold(ctx context.Context, t *engine.Task, at attempt) error {
	unanswered := 0
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		at.shows(func(w *engine.Wait) {
			if w.API != nil {
				w.API.Requests++
				w.API.NextAt = nil
			}
		})
		rctx, cancel := context.WithTimeoutCause(ctx, a.answerWithin, noAnswerWithin(a.answerWithin))
		ans, err := a.req.send(rctx, t, 0, t.Step.Timeout, func(r *reply) bool {
			v, _ := a.judge(r)
			return v == keepWaiting
		})
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			unanswered++
			fmt.Fprintf(t.Output, "looprail: %s %s: no answer, %d of %d in a row: %s\n", t.Step.Name, a.req.line, unanswered, a.api.Unanswered(), a.req.sec.Hide(err.Error()))
			if unanswered >= a.api.Unanswered() {
				return failed(t, fmt.Errorf("until.api: %s gave no answer to %d requests in a row; the last: %w", a.req.line, unanswered, err))
			}
		} else {
			unanswered = 0
			a.last = ans
			switch v, why := a.judge(ans); v {
			case ends:
				a.ended = ans
				return nil
			case fails:
				logOutput(t, logs.SourceAPI, ans.text)
				return failed(t, errors.New(why))
			}
		}
		next := time.Now().Add(a.api.PollEvery()).UTC().Round(0)
		at.shows(func(w *engine.Wait) {
			if w.API != nil {
				w.API.Unanswered, w.API.NextAt = unanswered, &next
				if a.last != nil {
					w.API.Status = a.last.code
				}
			}
		})
		if err := a.pause(ctx, a.api.PollEvery()); err != nil {
			return err
		}
	}
}

func (a *apiWait) passed(t *engine.Task) (map[string]any, error) {
	if a.ended == nil {
		return nil, errors.New("until.api: the wait ended with no answer")
	}
	outputs, err := a.ended.outputs(t)
	if err != nil {
		// As on an api step, outputs the answer lacks fail the step with no
		// retry: a later attempt would end on the same answer.
		return nil, &finalError{err: fmt.Errorf("until.api: %w", err)}
	}
	return outputs, nil
}

func (a *apiWait) timedOut(timeout string) error {
	last := "no answer came"
	if a.last != nil {
		last = "the last answer was " + a.last.status
	}
	return fmt.Errorf("until.api: %s gave no answer that ends the wait, and %s; timed out after %s", a.req.line, last, timeout)
}

// answerWithin is how long one request of until.api waits for its answer.
// A request with none by then counts as unanswered, as one whose address
// cannot be reached does, so a server that takes the request and never
// replies is ridden out, and fails the step after max_unanswered requests,
// rather than holding the attempt until its timeout.
const answerWithin = time.Minute

// noAnswerWithin is why a request of until.api ended: it had no answer
// within the time it names.
type noAnswerWithin time.Duration

func (d noAnswerWithin) Error() string {
	return "no answer within " + time.Duration(d).String()
}

// verdict is what an answer does to the wait.
type verdict int

const (
	keepWaiting verdict = iota
	ends
	fails
)

// judge tests an answer in the order of LRP-0045, the first row that fits
// deciding: fail holds; done holds, or with no done the status is 2xx; the
// status is in fail_status; it is in wait_status, or is 2xx; or it is any
// other status. why says why an answer fails the wait.
func (a *apiWait) judge(r *reply) (v verdict, why string) {
	api := a.api
	if api.Fail != nil {
		if parts, ok := testHolds(api.Fail, r); ok {
			return fails, fmt.Sprintf("until.api: %s answered %s, and fail holds: %s", a.req.line, r.status, parts)
		}
	}
	if api.Done != nil {
		if _, ok := testHolds(api.Done, r); ok {
			return ends, ""
		}
	} else if r.ok() {
		return ends, ""
	}
	switch {
	case slices.Contains(api.FailStatus, r.code):
		return fails, fmt.Sprintf("until.api: %s answered %s, which fail_status names: %s", a.req.line, r.status, clip(r.text, 300))
	case slices.Contains(api.WaitStatus, r.code) || r.ok():
		return keepWaiting, ""
	}
	return fails, fmt.Sprintf("until.api: %s answered %s, a status the step does not expect, as neither wait_status nor fail_status names it: %s", a.req.line, r.status, clip(r.text, 300))
}

// testHolds tells whether every part the test sets holds for the answer,
// and names them.
func testHolds(test *spec.WaitTest, r *reply) (string, bool) {
	var parts []string
	if test.Status != nil {
		if !slices.Contains(test.Status, r.code) {
			return "", false
		}
		parts = append(parts, "status "+strconv.Itoa(r.code))
	}
	if test.JSON != "" {
		v, ok := jsonPath(r.text, test.JSON)
		if !ok || !slices.ContainsFunc(test.In, func(e any) bool { return sameValue(v, e) }) {
			return "", false
		}
		shown, _ := json.Marshal(v)
		parts = append(parts, test.JSON+" is "+string(shown))
	}
	return strings.Join(parts, " and "), len(parts) > 0
}

// jsonPath is the value path leads to in the JSON text: keys joined by
// dots, a whole number picking an entry of a list, from 0. It is false
// when text is not JSON or the path leads nowhere.
func jsonPath(text, path string) (any, bool) {
	var v any
	if err := decodeJSONValue(text, &v); err != nil {
		return nil, false
	}
	for key := range strings.SplitSeq(path, ".") {
		switch node := v.(type) {
		case map[string]any:
			e, ok := node[key]
			if !ok {
				return nil, false
			}
			v = e
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(node) || strconv.Itoa(i) != key {
				return nil, false
			}
			v = node[i]
		default:
			return nil, false
		}
	}
	return spec.Normalize(v), true
}

// sameValue tells whether a value of the answer equals an entry of in: of
// the same type, a string, a number or a boolean, with the same value.
func sameValue(v, entry any) bool {
	switch e := entry.(type) {
	case string:
		s, ok := v.(string)
		return ok && s == e
	case bool:
		b, ok := v.(bool)
		return ok && b == e
	case int64:
		switch n := v.(type) {
		case int64:
			return n == e
		case float64:
			return n == float64(e)
		}
	case float64:
		switch n := v.(type) {
		case int64:
			return float64(n) == e
		case float64:
			return n == e
		}
	}
	return false
}

// sleep waits d, or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// show has the wait count the requests of the attempt from none.
func (a *apiWait) show(_ *engine.Task, w *engine.Wait) {
	w.API = &engine.WaitAPI{MaxUnanswered: a.api.Unanswered()}
}
