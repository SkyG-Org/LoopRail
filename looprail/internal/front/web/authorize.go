package web

import (
	"errors"
	"net/http"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// authorizePost is what the page posts to answer the sign-in form: with
// method, the id of the harness's method picked; with input, the text
// typed into its terminal sign-in.
type authorizePost struct {
	Action string `json:"action"`
	URL    string `json:"url"`
	Method string `json:"method"`
	Text   string `json:"text"`
}

// authorizeWait is how long an answer to the sign-in form waits for the
// form to change: a paste goes on to the token exchange, which the form
// then shows, and a post that saw no change by then is taken.
const authorizeWait = 10 * time.Second

// answerAuthorize answers the sign-in form req with p's action. A paste's
// address goes to the run's redirect address as it is appended, or with an
// input's text to the intake of a form of harnesses, and never into the
// run folder; one nobody waits for is refused with why.
func (w *Web) answerAuthorize(rw http.ResponseWriter, r *http.Request, req *request, p post) {
	if p.Authorize == nil {
		respond(rw, http.StatusBadRequest, reply{Error: takesAuthorize})
		return
	}
	choice := &events.AuthorizeChoice{Form: req.ID, Action: p.Authorize.Action, URL: p.Authorize.URL, Method: p.Authorize.Method, Text: p.Authorize.Text}
	if r := choice.Check(); r != nil {
		msg := r.Reason
		if r.Field == "authorize.action" {
			msg = takesAuthorize
		}
		respond(rw, http.StatusBadRequest, reply{Error: msg})
		return
	}
	id := attach.NewID()
	var refused error
	answer := events.AuthorizeReply{ReplyMeta: events.ReplyMeta{ID: id}, Authorize: choice}
	err := w.await(r.Context(), answer, authorizeWait, func(line *events.Line) bool {
		if line == nil {
			return w.open(req.ID) == nil
		}
		switch e := line.Value.(type) {
		case *events.Error:
			if e.Reply == id {
				refused = refusalOf(e)
				return true
			}
		case *events.Authorize:
			return e.ID == req.ID
		}
		return false
	})
	switch {
	case err != nil && r.Context().Err() != nil:
		return
	case err != nil && !errors.Is(err, errNoOutcome):
		respond(rw, http.StatusConflict, reply{Error: err.Error()})
	case refused != nil:
		respond(rw, http.StatusConflict, reply{Error: refused.Error()})
	default:
		respond(rw, http.StatusOK, reply{OK: true})
	}
}
