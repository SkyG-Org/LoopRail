package web

import (
	"net/http"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// migrateView is the offer to update the files of an older spec major, as
// the page draws it: the version they go to, each file with its counts, the
// step that runs it, its diff and the places left by hand, and the choices
// in the words the terminal UI gives them.
type migrateView struct {
	File string `json:"file"`
	From string `json:"from_version"`
	To   string `json:"to_version"`
	// ByHand says a step of a file is left by hand, so Update writes what
	// is automatic and ends the run.
	ByHand  bool            `json:"by_hand"`
	Files   []migrateFile   `json:"files"`
	Actions []migrateAction `json:"actions"`
}

// migrateFile is a file of the offer, with its line of counts, as 14
// automatic, 0 by hand.
type migrateFile struct {
	events.MigrateFile
	Counts string `json:"counts"`
}

// migrateAction is a choice of the offer: its id, the key the terminal UI
// takes for it and its label.
type migrateAction struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	Label string `json:"label"`
}

// migrateOf fills v, the view of the offer r.
func migrateOf(v *request, r *model.Request) {
	ev := r.Migrate
	view := &migrateView{File: ev.File, From: ev.From, To: ev.To, ByHand: ev.ByHand(), Files: []migrateFile{}}
	for _, f := range ev.Files {
		view.Files = append(view.Files, migrateFile{MigrateFile: f, Counts: f.Counts()})
	}
	for _, a := range ev.Actions() {
		view.Actions = append(view.Actions, migrateAction{ID: a.ID, Key: a.Key, Label: a.Label})
	}
	v.Migrate = view
}

// migratePost is what the page posts to answer the offer: update, or not
// to cancel the run.
type migratePost struct {
	Update bool `json:"update"`
}

// answerMigrate answers the offer with the choice p posts: it is taken once
// the offer closes, and refused as the error event that names the reply
// says, after which the run waits again.
func (w *Web) answerMigrate(rw http.ResponseWriter, r *http.Request, req *request, p post) {
	if p.Migrate == nil {
		respond(rw, http.StatusBadRequest, reply{Error: `the offer to update posts {"id": "migrate", "migrate": {"update": true}}`})
		return
	}
	id := attach.NewID()
	var refused error
	err := w.await(r.Context(), events.MigrateReply{ReplyMeta: events.ReplyMeta{ID: id}, Migrate: &events.MigrateChoice{Update: p.Migrate.Update}}, 0,
		func(line *events.Line) bool {
			if line == nil {
				return w.open(req.ID) == nil
			}
			if e, ok := line.Value.(*events.Error); ok && e.Reply == id {
				refused = refusalOf(e)
				return true
			}
			return false
		})
	switch {
	case err != nil && r.Context().Err() != nil:
		return
	case err != nil:
		respond(rw, http.StatusConflict, reply{Error: err.Error()})
	case refused != nil:
		respond(rw, http.StatusConflict, reply{Error: refused.Error()})
	default:
		respond(rw, http.StatusOK, reply{OK: true})
	}
}
