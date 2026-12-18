package model

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The kinds of request.
const (
	KindMigrate    = "migrate"
	KindConfirm    = "confirm"
	KindInputs     = "inputs"
	KindQuestion   = "question"
	KindCheckpoint = events.QuestionCheckpoint
	KindProceed    = events.QuestionProceed
	KindAuthorize  = "authorize"
)

// Request is something the run waits for a person to answer: the offer to
// update the files of an older spec major, the confirmation of a new run, the inputs form, a question, whether to
// continue from a checkpoint, or whether to proceed although what it was
// saved from changed.
type Request struct {
	// ID is a question's id, as q3, and the kind of any other request,
	// of which at most one waits at a time.
	ID   string
	Kind string
	// Step, Path and Item are those of the step a question is about.
	Step string
	Path string
	Item *int
	// Ask, Choices and Failure are a question's latest revision, and
	// Revision counts the times the run asked it again. About is set on a
	// question about no step, as events.AboutOperatorQueue, and Command
	// holds the command an events.AboutOperatorCommand one asks to run.
	Ask      string
	Choices  []string
	Failure  *events.Failure
	Revision int
	About    string
	Command  *events.CommandAsk
	// Source is events.SourceAgent for a question a step's agent asks,
	// with QuestionKind, the event's kind, Options, Schema, Default and
	// Attachments the shape of the answer it wants and the files it shows,
	// and Proposal the answer the run's operator proposes, as its latest
	// revision has them.
	Source       string
	QuestionKind string
	Options      []events.Option
	Schema       json.RawMessage
	Default      any
	Attachments  []events.Attachment
	Proposal     *events.Proposal
	// Migrate is the offer to update the files, which a run may hold
	// before it has a design.
	Migrate *events.Migrate
	// Fields are the inputs form's, Confirm the confirmation's, and Errors
	// what was wrong with the latest inputs, choice or answer to an agent's
	// question it got, one per field.
	Fields  []events.Field
	Confirm *events.Confirm
	Errors  []events.Error
	// Dir is the run folder of a checkpoint or proceed; Saved and Finished
	// a checkpoint's, Why a proceed's.
	Dir      string
	Saved    *time.Time
	Finished []string
	Why      string
	// Authorize is the sign-in form (LRP-0046), as its latest event has
	// it: of MCP servers, or of agent harnesses, whose entries it carries
	// whole. Its ID is the form's.
	Authorize *events.Authorize

	// at is the status the question's step, or item, had when it was
	// asked, and reply the id of the reply the inputs' Errors answer.
	at    string
	reply string
}

// Request is the open request id, nil when none is.
func (m *Run) Request(id string) *Request {
	for _, r := range m.Requests {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// Asks says an open question names the step name, or its item when item
// is not nil, or a step of the looprail that step, or that item, runs.
func (m *Run) Asks(name string, item *int) bool {
	return slices.ContainsFunc(m.Requests, func(r *Request) bool {
		if r.Step == "" {
			return false
		}
		if item == nil {
			return r.Step == name || strings.HasPrefix(r.Step, name+"[") || strings.HasPrefix(r.Step, name+"/")
		}
		return r.Step == name && sameItem(r.Item, item) || strings.HasPrefix(r.Step, name+"["+strconv.Itoa(*item)+"]/")
	})
}

func (m *Run) open(r *Request, c *Change) {
	if i := slices.IndexFunc(m.Requests, func(o *Request) bool { return o.ID == r.ID }); i >= 0 {
		m.Requests[i] = r
	} else {
		m.Requests = append(m.Requests, r)
	}
	c.Requests = true
}

func (m *Run) drop(c *Change, gone func(*Request) bool) {
	n := len(m.Requests)
	m.Requests = slices.DeleteFunc(m.Requests, gone)
	if len(m.Requests) != n {
		c.Requests = true
	}
}

// startup opens r, one of the requests a run asks before its steps start:
// the offer to update the files, the confirmation, the inputs form, the
// checkpoint question and the proceed question. The run asks them one
// after another, so the next one opening means the one before was
// answered, though no closed event says so: it closes, and the questions,
// which several may be open at once, stay.
func (m *Run) startup(r *Request, c *Change) {
	m.drop(c, func(o *Request) bool { return o.Kind != KindQuestion && o.Kind != r.Kind })
	m.open(r, c)
}

// migrate opens the offer to update the files. It closes once the files
// are updated, the next request before the steps opens, the run's steps
// start or the run ends. The run keeps the offer once it closes.
func (m *Run) migrate(ev *events.Migrate, c *Change) {
	m.Offered = ev
	m.startup(&Request{ID: KindMigrate, Kind: KindMigrate, Migrate: ev}, c)
}

// migrated keeps what the update of the files wrote, and closes the offer.
func (m *Run) migrated(ev *events.Migrated, c *Change) {
	m.Migrated = ev
	m.drop(c, func(r *Request) bool { return r.Kind == KindMigrate })
	c.Run = true
}

// confirm opens the confirmation, which comes once the offer to update the
// files was taken. The run keeps the confirmation once it closes.
func (m *Run) confirm(ev *events.Confirm, c *Change) {
	m.Confirmed = ev
	m.startup(&Request{ID: KindConfirm, Kind: KindConfirm, Confirm: ev}, c)
}

// inputs opens the inputs form. The run keeps the form's fields once it
// closes.
func (m *Run) inputs(ev *events.Inputs, c *Change) {
	m.Asked = ev.Fields
	m.startup(&Request{ID: KindInputs, Kind: KindInputs, Fields: ev.Fields}, c)
}

// checkpoint asks whether to continue from the checkpoint, after the
// confirmation or the inputs form was answered.
func (m *Run) checkpoint(ev *events.Checkpoint, c *Change) {
	saved := ev.Saved
	finished := ev.Finished
	if finished == nil {
		finished = []string{}
	}
	m.startup(&Request{ID: KindCheckpoint, Kind: KindCheckpoint, Dir: ev.Dir, Saved: &saved, Finished: finished}, c)
}

// proceed asks after the checkpoint question was answered, or, on a run
// that continues with no checkpoint question, the confirmation or the
// inputs form.
func (m *Run) proceed(ev *events.Proceed, c *Change) {
	m.startup(&Request{ID: KindProceed, Kind: KindProceed, Dir: ev.Dir, Why: ev.Why}, c)
}

// authorize opens the sign-in form, or shows it anew under its id. It is
// asked before the steps of the run's file, of a looprail one of its steps
// runs, or of an mcp step whose grant stopped working, and only the closed
// event of its id closes it. The run asks it once the requests before it
// were answered, so it closes them, as startup does: the questions and the
// other sign-in forms stay.
func (m *Run) authorize(ev *events.Authorize, c *Change) {
	m.drop(c, func(r *Request) bool { return r.Kind != KindQuestion && r.Kind != KindAuthorize })
	m.open(&Request{ID: ev.ID, Kind: KindAuthorize, Step: ev.Step, Path: PathOf(ev.Step), Authorize: ev}, c)
}

// closeAsked closes the inputs form, the checkpoint question and the
// proceed question, which are answered once the run's steps start.
func (m *Run) closeAsked(c *Change) {
	m.drop(c, func(r *Request) bool { return r.Kind != KindQuestion && r.Kind != KindAuthorize })
}

// question opens a question, or revises the open one of its id. A step
// asks one question at a time, so a new question of a step, or item,
// replaces one of another id the step left open: a step's own question,
// not its agent's, answered with no id is followed by no closed event. A
// question about no step replaces none: several of the operator's may be
// open at once.
func (m *Run) question(ev *events.Question, c *Change) {
	if ev.WaitingOn == events.WaitingOnWait {
		m.wait(ev, c)
		return
	}
	if r := m.Request(ev.ID); r != nil && r.Kind == KindQuestion {
		r.Ask, r.Choices, r.Failure = ev.Ask, ev.Choices, ev.Failure
		r.asked(ev)
		r.Revision++
		c.Requests = true
		return
	}
	if ev.Step != "" {
		m.drop(c, func(r *Request) bool { return r.Kind == KindQuestion && r.Step == ev.Step && sameItem(r.Item, ev.Item) })
	}
	at := Pending
	if s := m.Step(ev.Step); s != nil {
		at = s.Status
		if ev.Item != nil {
			at = Pending
			if it := s.Item(*ev.Item); it != nil {
				at = it.Status
			}
		}
	}
	r := &Request{ID: ev.ID, Kind: KindQuestion, Step: ev.Step, Path: PathOf(ev.Step), Item: ev.Item, Ask: ev.Ask,
		Choices: ev.Choices, Failure: ev.Failure, About: ev.About, Command: ev.Command, at: at}
	r.asked(ev)
	m.open(r, c)
}

// asked takes what an agent's question adds from ev.
func (r *Request) asked(ev *events.Question) {
	r.Source, r.QuestionKind, r.Options, r.Schema, r.Default, r.Attachments, r.Proposal =
		ev.Source, ev.Kind, ev.Options, ev.Schema, ev.Default, ev.Attachments, ev.Proposal
}

// settleQuestions closes each question of ev's step, or item, that the
// step left the status it was asked in: it was answered, though by a
// reply with no id, which gets no closed event when it answers the step's
// own question rather than its agent's.
func (m *Run) settleQuestions(ev *events.Step, c *Change) {
	m.drop(c, func(r *Request) bool {
		return r.Kind == KindQuestion && r.Step == ev.Step && sameItem(r.Item, ev.Item) && r.at != ev.Status
	})
}

func (m *Run) closed(ev *events.Closed, c *Change) {
	m.drop(c, func(r *Request) bool { return (r.Kind == KindQuestion || r.Kind == KindAuthorize) && r.ID == ev.ID })
	m.dropWaits(c, func(w *Wait) bool { return w.ID == ev.ID })
}

// error keeps an error event. One about an input while the inputs form is
// open goes on the form, and a bad input that names an open question, as
// the refusal of an answer to an agent's question does, on the question:
// the errors of one reply replace those of the one before.
func (m *Run) error(ev *events.Error, c *Change) {
	if r := m.formOf(ev); r != nil {
		if ev.Reply != r.reply {
			r.Errors, r.reply = nil, ev.Reply
		}
		r.Errors = slices.DeleteFunc(r.Errors, func(e events.Error) bool { return e.Field == ev.Field })
		r.Errors = append(r.Errors, *ev)
		c.Requests = true
		return
	}
	// A reply refused for the same reason as one before, as a signal sent
	// again while it is early is, replaces that refusal, so that a sender's
	// retries keep one error and leave the others in place.
	m.Errors = slices.DeleteFunc(m.Errors, func(e events.Error) bool { return sameRefusal(e, *ev) })
	m.Errors = append(m.Errors, *ev)
	if len(m.Errors) > KeptErrors {
		m.Errors = slices.Delete(m.Errors, 0, len(m.Errors)-KeptErrors)
	}
	c.Errors = true
}

// sameRefusal is whether a and b each refuse a reply, with the same error,
// field, question, step and message.
func sameRefusal(a, b events.Error) bool {
	if a.Reply == "" || b.Reply == "" || a.Migrate != nil || b.Migrate != nil {
		return false
	}
	a.Reply, b.Reply = "", ""
	return a == b
}

// formOf is the open inputs form, confirmation or question a bad input
// error is about, nil when it is about none.
func (m *Run) formOf(ev *events.Error) *Request {
	if ev.Error != events.BadInput || ev.Field == "" {
		return nil
	}
	if ev.ID != "" {
		if r := m.Request(ev.ID); r != nil && r.Kind == KindQuestion {
			return r
		}
		return nil
	}
	if r := m.Request(KindInputs); r != nil && slices.ContainsFunc(r.Fields, func(f events.Field) bool { return f.Name == ev.Field }) {
		return r
	}
	if r := m.Request(KindConfirm); r != nil && r.Confirm != nil && r.Confirm.Has(ev.Field) {
		return r
	}
	return nil
}
