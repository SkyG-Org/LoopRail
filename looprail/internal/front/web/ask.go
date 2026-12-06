package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// actionDecline is the action that leaves an agent's question to the agent.
const actionDecline = "decline"

// formField is a field of a form question as the page draws it, from the
// form's schema.
type formField struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Default     any      `json:"default,omitempty"`
}

// attachmentView is a file an agent's question shows, as the page links
// it: by the question's id and its index, never by its path.
type attachmentView struct {
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Type  string `json:"type,omitempty"`
	// Image says the page may show it in place.
	Image bool `json:"image,omitempty"`
}

// images are the media types an attachment is shown in place as. Any other,
// SVG with its scripts among them, is only downloaded.
var images = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// askedOf fills the view v with what the agent's question r asks: the
// prompt alone, without the text that tells a client which reads only ask
// how to answer, its kind and what answers it, the files it shows and the
// operator's proposal. w.mu must be held.
func (w *Web) askedOf(v *request, r *model.Request) {
	q := askhuman.Request{Kind: askhuman.Kind(r.QuestionKind), Schema: r.Schema, Default: r.Default}
	for _, o := range r.Options {
		q.Options = append(q.Options, askhuman.Option{ID: o.ID, Label: o.Label, Description: o.Description})
	}
	v.question = &q
	v.Source, v.QuestionKind, v.Options, v.Default, v.Proposal = r.Source, string(q.EffectiveKind()), r.Options, r.Default, r.Proposal
	v.Prompt = r.Ask
	if suffix, _ := q.Legacy(); suffix != "" {
		v.Prompt = strings.TrimSuffix(r.Ask, suffix)
	}
	if q.EffectiveKind() == askhuman.KindForm {
		if form, err := askhuman.ParseForm(r.Schema); err == nil {
			for _, f := range form.Fields {
				v.Form = append(v.Form, formField{Name: f.Name, Type: f.Type, Title: f.Title, Description: f.Description,
					Enum: f.Enum, Required: f.Required, Default: f.Default})
			}
		}
	}
	for _, a := range r.Attachments {
		name := filepath.Base(a.Path)
		v.Attachments = append(v.Attachments, attachmentView{Name: name, Label: a.Label, Size: a.Size, Type: a.Type,
			Image: slices.Contains(images, mediaOf(a))})
		v.attached = append(v.attached, a.Path)
	}
	for _, path := range w.uploads[r.ID] {
		v.Uploads = append(v.Uploads, filepath.Base(path))
	}
	for _, e := range r.Errors {
		v.Errors = append(v.Errors, fieldErr{Field: e.Field, Msg: e.Message})
	}
}

// mediaOf is an attachment's media type, without its parameters.
func mediaOf(a events.Attachment) string {
	t, _, err := mime.ParseMediaType(a.Type)
	if err != nil {
		return ""
	}
	return t
}

// answerAgent answers the agent's question req with what p posts: the
// action decline, or values in the shape of the question's kind, checked
// here as the run checks them, with the files a person uploaded for it and
// p's text as a note beside them.
func (w *Web) answerAgent(rw http.ResponseWriter, r *http.Request, req *request, p post) {
	id := attach.NewID()
	if p.Action != nil && *p.Action == actionDecline {
		w.answered(rw, r, id, req.ID, true, events.AnswerReply{ReplyMeta: events.ReplyMeta{ID: id}, Answer: req.ID, Action: actionDecline})
		return
	}
	var given any
	if err := json.Unmarshal(p.Values, &given); err != nil {
		respond(rw, http.StatusBadRequest, reply{Error: "the values are not JSON"})
		return
	}
	value, err := req.question.Value(askhuman.Answer{Values: given})
	if err != nil {
		var fe *askhuman.FieldError
		if errors.As(err, &fe) {
			respond(rw, http.StatusUnprocessableEntity, reply{Errors: []fieldErr{{Field: fe.Field, Msg: fe.Message}}})
			return
		}
		respond(rw, http.StatusUnprocessableEntity, reply{Error: err.Error()})
		return
	}
	// The question takes no upload while its answer is being sent, so none
	// misses the files the answer gives, and takes them again when the
	// answer did not close it.
	var closed bool
	w.mu.Lock()
	files := slices.Clone(w.uploads[req.ID])
	w.answering[req.ID] = id
	w.mu.Unlock()
	answer := events.AnswerReply{ReplyMeta: events.ReplyMeta{ID: id}, Answer: req.ID, Values: value, Files: files}
	if p.Text != nil {
		answer.Text = *p.Text
	}
	var refused error
	var bad []fieldErr
	// settle lets the question take uploads again unless the answer closed
	// it, or another answer is being sent. w.mu must be held.
	settle := func() {
		if !closed && w.answering[req.ID] == id {
			delete(w.answering, req.ID)
		}
	}
	outcomeOf := func(line *events.Line) bool {
		if line == nil {
			if w.open(req.ID) != nil {
				return false
			}
			refused = errNotWaiting
			return true
		}
		switch e := line.Value.(type) {
		case *events.Closed:
			if e.ID == req.ID {
				if e.Reply != id {
					refused = errNotWaiting
				}
				closed = true
				return true
			}
		case *events.Error:
			if e.Reply != id {
				return false
			}
			switch {
			case e.Error == events.NotWaiting:
				refused = errNotWaiting
			case e.Error == events.BadInput && slices.ContainsFunc(req.Form, func(f formField) bool { return f.Name == e.Field }):
				bad = append(bad, fieldErr{Field: e.Field, Msg: e.Message})
			default:
				refused = refusalOf(e)
			}
			return true
		}
		return false
	}
	check := func(line *events.Line) bool {
		if !outcomeOf(line) {
			return false
		}
		settle()
		return true
	}
	// The outcome is awaited past the post: a page that leaves once the
	// answer went out keeps the question from taking uploads until the run
	// took or refused that answer, or for w.answerWait at most, so a run
	// that never settles it locks the question out of no more uploads.
	ctx, stop := context.WithCancel(context.WithoutCancel(r.Context()))
	outcome := make(chan error, 1)
	go func() {
		defer stop()
		err := w.await(ctx, answer, 0, check)
		w.mu.Lock()
		settle()
		w.mu.Unlock()
		outcome <- err
	}()
	select {
	case err = <-outcome:
	case <-r.Context().Done():
		time.AfterFunc(w.answerWait, stop)
		return
	}
	switch {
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

// openAgent is a copy of the open agent's question id, nil when none is.
// w.mu must not be held.
func (w *Web) openAgent(id string) *request {
	w.mu.Lock()
	defer w.mu.Unlock()
	req := w.open(id)
	if req == nil || req.Kind != model.KindQuestion || req.Source != events.SourceAgent {
		return nil
	}
	return req
}

// serveAttachment answers content?of=attachment&id=<question>&index=<n>
// with the file the open agent's question id shows at index n, from the
// path the question holds: a path the page sends is never read. An image
// shows in place, and any other file only downloads.
func (w *Web) serveAttachment(rw http.ResponseWriter, q url.Values) {
	n, err := strconv.Atoi(q.Get("index"))
	if err != nil || n < 0 {
		respond(rw, http.StatusBadRequest, contentReply{Error: "an attachment is read as content?of=attachment&id=<question>&index=<number>"})
		return
	}
	req := w.openAgent(q.Get("id"))
	if req == nil {
		respond(rw, http.StatusNotFound, contentReply{Error: "no agent's question " + q.Get("id") + " is open"})
		return
	}
	if n >= len(req.attached) {
		respond(rw, http.StatusNotFound, contentReply{Error: fmt.Sprintf("question %s shows %d files", req.ID, len(req.attached))})
		return
	}
	f, err := os.Open(req.attached[n])
	if err != nil {
		respond(rw, http.StatusNotFound, contentReply{Error: "the attachment cannot be read"})
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > askhuman.MaxAttachmentSize {
		respond(rw, http.StatusNotFound, contentReply{Error: "the attachment is not a file this page serves"})
		return
	}
	a := req.Attachments[n]
	kind, disposition := "application/octet-stream", "attachment"
	if a.Image {
		kind, disposition = a.Type, "inline"
	}
	h := rw.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": a.Name}))
	h.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "no-store")
	rw.WriteHeader(http.StatusOK)
	io.Copy(rw, f)
}

// uploadReply is what an upload answers with: the names of every file
// uploaded for the question so far.
type uploadReply struct {
	OK    bool     `json:"ok,omitempty"`
	Files []string `json:"files,omitempty"`
	Error string   `json:"error,omitempty"`
}

// serveUpload takes a file a person sends for the open agent's question
// id, posted to upload?id=<question>&name=<file name> as
// application/octet-stream, which no form of another site can send. It
// stores it under the run folder's questions/<id>/, and the answer to the
// question carries its path in files. A question takes askhuman.MaxUploads
// files of askhuman.MaxUploadTotal bytes in all, and none while its answer
// is being sent.
func (w *Web) serveUpload(rw http.ResponseWriter, r *http.Request) {
	if err := sameOrigin(r); err != nil {
		respond(rw, http.StatusForbidden, uploadReply{Error: err.Error()})
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/octet-stream" {
		respond(rw, http.StatusForbidden, uploadReply{Error: "a file is posted as application/octet-stream"})
		return
	}
	q := r.URL.Query()
	req := w.openAgent(q.Get("id"))
	if req == nil {
		respond(rw, http.StatusConflict, uploadReply{Error: errNotWaiting.Error()})
		return
	}
	reader := w.contentReader()
	if reader == nil {
		respond(rw, http.StatusConflict, uploadReply{Error: "the page has not attached to the run yet"})
		return
	}
	w.mu.Lock()
	code, refusal := w.uploadRefused(req.ID, 0)
	w.mu.Unlock()
	if refusal != "" {
		respond(rw, code, uploadReply{Error: refusal})
		return
	}
	path, err := askhuman.StoreUpload(reader.Dir(), req.ID, q.Get("name"), r.Body)
	if err != nil {
		respond(rw, http.StatusUnprocessableEntity, uploadReply{Error: err.Error()})
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		os.Remove(path)
		respond(rw, http.StatusUnprocessableEntity, uploadReply{Error: "the stored file cannot be read: " + err.Error()})
		return
	}
	names, code, refusal := w.uploaded(req.ID, path, info.Size())
	if refusal != "" {
		os.Remove(path)
		respond(rw, code, uploadReply{Error: refusal})
		return
	}
	respond(rw, http.StatusOK, uploadReply{OK: true, Files: names})
}

// uploadRefused is the status and the error an upload of size bytes to the
// question id is refused with, or no error when the question takes it.
// w.mu must be held.
func (w *Web) uploadRefused(id string, size int64) (int, string) {
	switch {
	case !slices.ContainsFunc(w.requests, func(r *request) bool { return r.ID == id }):
		return http.StatusConflict, errNotWaiting.Error()
	case w.answering[id] != "":
		return http.StatusConflict, "the answer is already being sent"
	case len(w.uploads[id]) >= askhuman.MaxUploads:
		return http.StatusRequestEntityTooLarge, fmt.Sprintf("a question takes at most %d files", askhuman.MaxUploads)
	case w.uploadBytes[id]+size > askhuman.MaxUploadTotal:
		return http.StatusRequestEntityTooLarge, fmt.Sprintf("a question takes at most %d MiB of files in all", askhuman.MaxUploadTotal>>20)
	}
	return 0, ""
}

// uploaded adds the file at path, of size bytes, to what the answer to the
// question id gives, and sends the question again with the names of its
// files. When the question no longer takes it, it gives the status and the
// error it is refused with instead.
func (w *Web) uploaded(id, path string, size int64) ([]string, int, string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if code, refusal := w.uploadRefused(id, size); refusal != "" {
		return nil, code, refusal
	}
	i := slices.IndexFunc(w.requests, func(r *request) bool { return r.ID == id })
	w.uploads[id] = append(w.uploads[id], path)
	w.uploadBytes[id] += size
	names := make([]string, 0, len(w.uploads[id]))
	for _, p := range w.uploads[id] {
		names = append(names, filepath.Base(p))
	}
	open := *w.requests[i]
	open.Uploads = names
	w.requests[i] = &open
	w.sendOnce("request "+id, message{Type: "request", Request: &open})
	return names, 0, ""
}
