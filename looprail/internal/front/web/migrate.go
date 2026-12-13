package web

import (
	"net/http"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// migrateView is the offer to update the files of an older spec major, as
// the page draws it: the version they go to, each file with its counts, the
// step that runs it, its diff and the places left by hand, the files that
// will not load once updated, and the choices in the words the terminal UI
// gives them.
type migrateView struct {
	File string `json:"file"`
	From string `json:"from_version"`
	To   string `json:"to_version"`
	// ByHand says a step of a file is left by hand, so Update writes what
	// is automatic and ends the run.
	ByHand bool          `json:"by_hand"`
	Files  []migrateFile `json:"files"`
	// Warnings are the files that will not load once updated, apart from
	// the files to update.
	Warnings []migrateWarning `json:"warnings,omitempty"`
	Actions  []migrateAction  `json:"actions"`
}

// migrateWarning is a warning of the offer, with the line every front end
// shows for it and the lines listed under it.
type migrateWarning struct {
	events.MigrateWarning
	Line   string   `json:"line"`
	Listed []string `json:"listed,omitempty"`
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

// migrateEndView is the offer a run ended at before its design, as the run
// view carries it once the page ended, so a page that opens after the end
// says why: the looprail, whether a step was left by hand, the places of
// each file, and what the run chose: update when it updated the files,
// cancel when it was cancelled, and empty otherwise.
type migrateEndView struct {
	File   string           `json:"file"`
	ByHand bool             `json:"by_hand"`
	Files  []migrateEndFile `json:"files"`
	Chose  string           `json:"chose,omitempty"`
}

// migrateEndFile is a file of the offer a run ended at, with its places
// left by hand.
type migrateEndFile struct {
	Path   string                `json:"path"`
	Places []events.MigratePlace `json:"places,omitempty"`
}

// migrateEndOf is the view of the offer ev a run ended at, which ended as
// end, with done what the update wrote, nil when nothing was.
func migrateEndOf(ev *events.Migrate, done *events.Migrated, end string) *migrateEndView {
	v := &migrateEndView{File: ev.File, ByHand: ev.ByHand(), Files: []migrateEndFile{}}
	for _, f := range ev.Files {
		v.Files = append(v.Files, migrateEndFile{Path: f.Path, Places: f.Places})
	}
	switch {
	case done != nil:
		v.Chose = events.MigrateUpdate
	case end == events.EndCancelled:
		v.Chose = events.MigrateCancel
	}
	return v
}

// migrateOf fills v, the view of the offer r.
func migrateOf(v *request, r *model.Request) {
	ev := r.Migrate
	view := &migrateView{File: ev.File, From: ev.From, To: ev.To, ByHand: ev.ByHand(), Files: []migrateFile{}}
	for _, f := range ev.Files {
		view.Files = append(view.Files, migrateFile{MigrateFile: f, Counts: f.Counts()})
	}
	for _, w := range ev.Warnings {
		view.Warnings = append(view.Warnings, migrateWarning{MigrateWarning: w, Line: w.Line(), Listed: w.Listed()})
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
		respond(rw, http.StatusBadRequest, reply{Error: takesMigrate})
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
