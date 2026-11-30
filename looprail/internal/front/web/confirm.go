package web

import (
	"net/http"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/confirm"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// confirmView is the confirmation of a new run, as the page draws it: each
// input with the value the run would take, each named agent's models, and
// the limits, as the confirm event shows them.
type confirmView struct {
	File   string                `json:"file,omitempty"`
	Inputs []confirmInput        `json:"inputs"`
	Agents []events.ConfirmAgent `json:"agents,omitempty"`
	Limits []events.ConfirmLimit `json:"limits,omitempty"`
	Kinds  []events.ConfirmLimit `json:"kinds,omitempty"`
}

// confirmInput is an input of the confirmation: the field of the inputs
// form, with the value and where it comes from.
type confirmInput struct {
	field
	Value  string `json:"value"`
	Source string `json:"source"`
}

// confirmOf fills v, the view of the confirmation r, and keeps its event
// for the answer. w.mu must be held.
func (w *Web) confirmOf(v *request, r *model.Request) {
	ev := r.Confirm
	v.confirmed = ev
	view := &confirmView{File: ev.File, Inputs: []confirmInput{}, Agents: ev.Agents, Limits: ev.Limits, Kinds: ev.Kinds}
	for _, in := range ev.Inputs {
		f := in.Field()
		view.Inputs = append(view.Inputs, confirmInput{
			field: field{Name: f.Name, Schema: f.Schema, Describe: schemaOf(f.Schema).Describe(), Description: f.Description, Required: f.Default == nil,
				Default: textOf(f.Default)},
			Value: textOf(in.Value), Source: in.Source,
		})
	}
	v.Confirm = view
	for _, e := range r.Errors {
		v.Errors = append(v.Errors, fieldErr{Field: e.Field, Msg: e.Message})
		v.errorsOf = append(v.errorsOf, e.Reply)
	}
}

// confirmPost is what the page posts to answer the confirmation: start, or
// not to cancel the run, and the text of each field. A model is its row, or
// null for the agent's models in order. A field it leaves out keeps what
// the confirmation showed.
type confirmPost struct {
	Start  bool              `json:"start"`
	Inputs map[string]string `json:"inputs"`
	Models map[string]*int   `json:"models"`
	Limits map[string]string `json:"limits"`
	Kinds  map[string]string `json:"kinds"`
}

// draft is the confirmation the page posts, as a draft that checks it: its
// models and limits. The draft reads the inputs by their old keys, so ev is
// copied without them, and choose reads them by their schemas.
func (p confirmPost) draft(ev *events.Confirm) *confirm.Draft {
	bare := *ev
	bare.Inputs = nil
	d := confirm.New(&bare)
	for agent, row := range p.Models {
		if _, ok := d.Text.Models[agent]; !ok {
			continue
		}
		if row == nil {
			d.SetModel(agent, confirm.Failover)
		} else {
			d.SetModel(agent, *row)
		}
	}
	for key, text := range p.Limits {
		if _, ok := d.Text.Limits[key]; ok {
			d.Set(confirm.LimitField(key), text)
		}
	}
	for key, text := range p.Kinds {
		if _, ok := d.Text.Kinds[key]; ok {
			d.Set(confirm.KindField(key), text)
		}
	}
	return d
}

// choose turns the text the page posts for each input of ev into the value the
// run takes, by the input's schema: its default for an empty text, and an error
// for an empty text of an input with none. A string is as typed, spaces and
// all.
func (p confirmPost) choose(ev *events.Confirm) (map[string]any, []fieldErr) {
	values := map[string]any{}
	var bad []fieldErr
	for _, in := range ev.Inputs {
		text, posted := p.Inputs[in.Name]
		if !posted {
			text = textOf(in.Value)
		}
		s := schemaOf(in.Schema)
		if t := strings.TrimSpace(text); t == "" {
			if in.Default == nil {
				bad = append(bad, fieldErr{Field: in.Name, Msg: "is required"})
				continue
			}
			values[in.Name] = in.Default
			continue
		} else if !slices.Equal(s.Types(), []string{"string"}) {
			text = t
		}
		v, err := s.FromText(text)
		if err != nil {
			bad = append(bad, fieldErr{Field: in.Name, Msg: err.Error()})
			continue
		}
		values[in.Name] = v
	}
	return values, bad
}

// answerConfirm answers the confirmation with the choice p posts: what is
// wrong with it is answered at once, by field, as the terminal UI shows it,
// and what the run finds wrong as its error events say.
func (w *Web) answerConfirm(rw http.ResponseWriter, r *http.Request, req *request, p post) {
	if p.Confirm == nil {
		respond(rw, http.StatusBadRequest, reply{Error: `the confirmation posts {"id": "confirm", "confirm": {"start": true, "inputs": {"name": "text"}}}`})
		return
	}
	choice := events.ConfirmChoice{}
	var d *confirm.Draft
	if p.Confirm.Start {
		values, bad := p.Confirm.choose(req.confirmed)
		d = p.Confirm.draft(req.confirmed)
		ch, errs := d.Choice()
		for _, e := range errs {
			bad = append(bad, fieldErr{Field: e.Field, Msg: e.Msg})
		}
		if len(bad) > 0 {
			respond(rw, http.StatusUnprocessableEntity, reply{Errors: bad})
			return
		}
		ch.Inputs = values
		choice = ch
	}
	id := attach.NewID()
	var bad []fieldErr
	var refused error
	err := w.await(r.Context(), events.ConfirmReply{ReplyMeta: events.ReplyMeta{ID: id}, Confirm: &choice}, 0, func(line *events.Line) bool {
		if line == nil {
			return w.open(req.ID) == nil
		}
		if e, ok := line.Value.(*events.Error); ok && e.Reply == id {
			if e.Error == events.BadInput && e.Field != "" {
				bad = append(bad, fieldErr{Field: e.Field, Msg: e.Message})
				return false
			}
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
	case len(bad) > 0:
		respond(rw, http.StatusUnprocessableEntity, reply{Errors: bad})
	default:
		respond(rw, http.StatusOK, reply{OK: true})
	}
}
