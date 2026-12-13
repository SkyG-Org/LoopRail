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

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// actionDecline is the action that leaves an agent's question to the agent.
const actionDecline = "decline"

// typed tells whether a question of source and kind wants an answer of a
// kind, which the ask view draws and values answer: an agent's question,
// or a human step's with input (LRP-0040), whose kind the run always sends.
// Only an agent's question takes decline and files, and gets the operator's
// proposal.
func typed(source, kind string) bool {
	return source == events.SourceAgent || kind != ""
}

// typedOf tells whether req is a typed question. A failure question never
// is one: the failure view draws it.
func typedOf(req *request) bool {
	return req.Kind == model.KindQuestion && req.Failure == nil && typed(req.Source, req.QuestionKind)
}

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
	// Items, MinItems, MaxItems and UniqueItems are an array's, which the
	// page draws as a grid.
	Items       *formItems `json:"items,omitempty"`
	MinItems    *int       `json:"min_items,omitempty"`
	MaxItems    *int       `json:"max_items,omitempty"`
	UniqueItems bool       `json:"unique_items,omitempty"`
}

// formItems is what an array field's items are: a primitive type, with the
// values of a string enum and its bounds, or an object, whose properties
// are the grid's columns, and whose other keys, when it allows them, are
// what Extra says: a Type of "" for any value.
type formItems struct {
	formValue
	Columns []formColumn `json:"columns,omitempty"`
	Extra   *formValue   `json:"extra,omitempty"`
}

// formColumn is a property of an array field's object items.
type formColumn struct {
	Name string `json:"name"`
	formValue
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// formValue is the type of an item, or of a property of an object item,
// with its enum and its bounds, which the grid checks as it is typed.
type formValue struct {
	Type             string   `json:"type"`
	Enum             []string `json:"enum,omitempty"`
	Minimum          *float64 `json:"minimum,omitempty"`
	Maximum          *float64 `json:"maximum,omitempty"`
	ExclusiveMinimum *float64 `json:"exclusive_minimum,omitempty"`
	ExclusiveMaximum *float64 `json:"exclusive_maximum,omitempty"`
	MinLength        *int     `json:"min_length,omitempty"`
	MaxLength        *int     `json:"max_length,omitempty"`
	Pattern          string   `json:"pattern,omitempty"`
}

func formValueOf(f askhuman.Field) formValue {
	return formValue{Type: f.Type, Enum: f.Enum, Minimum: f.Minimum, Maximum: f.Maximum,
		ExclusiveMinimum: f.ExclusiveMinimum, ExclusiveMaximum: f.ExclusiveMaximum,
		MinLength: f.MinLength, MaxLength: f.MaxLength, Pattern: f.Pattern}
}

// formFieldOf is the field f of a form's schema as the page draws it.
func formFieldOf(f askhuman.Field) formField {
	out := formField{Name: f.Name, Type: f.Type, Title: f.Title, Description: f.Description,
		Enum: f.Enum, Required: f.Required, Default: f.Default,
		MinItems: f.MinItems, MaxItems: f.MaxItems, UniqueItems: f.UniqueItems}
	if it := f.Items; it != nil {
		out.Items = &formItems{formValue: formValueOf(it.Field)}
		for _, c := range it.Columns {
			out.Items.Columns = append(out.Items.Columns, formColumn{Name: c.Name, formValue: formValueOf(c),
				Title: c.Title, Description: c.Description, Required: c.Required})
		}
		if it.Extra != nil {
			extra := formValueOf(*it.Extra)
			out.Items.Extra = &extra
		}
	}
	return out
}

// attachmentView is a file a typed question shows, as the page links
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

// askedOf fills the view v with what the typed question r asks, an
// agent's or a human step's: the prompt alone, without the text that tells
// a client which reads only ask how to answer, its kind and what answers
// it, its options with their group and whether each starts selected, the
// files it shows and, for an agent's, the operator's proposal. w.mu must
// be held.
func (w *Web) askedOf(v *request, r *model.Request) {
	q := askhuman.Request{Kind: askhuman.Kind(r.QuestionKind), Schema: r.Schema, Default: r.Default}
	for _, o := range r.Options {
		q.Options = append(q.Options, askhuman.Option(o))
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
				v.Form = append(v.Form, formFieldOf(f))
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

// answerTyped answers the typed question req with what p posts: values in
// the shape of the question's kind, checked here as the run checks them,
// with the files a person uploaded for it and p's text as a note beside
// them, or the action decline. A human step's question takes its value
// alone: decline and a note are refused, and it has no files, as
// serveUpload takes none for it.
func (w *Web) answerTyped(rw http.ResponseWriter, r *http.Request, req *request, p post) {
	id := attach.NewID()
	step := req.Source != events.SourceAgent
	declined := p.Action != nil && *p.Action == actionDecline
	switch {
	case step && declined:
		respond(rw, http.StatusBadRequest, reply{Error: "a human step's question cannot be declined: " + takesStepTyped})
		return
	case step && p.Text != nil && strings.TrimSpace(*p.Text) != "":
		respond(rw, http.StatusBadRequest, reply{Error: "a human step's question takes its value alone, with no note beside it"})
		return
	case declined:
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
	// check settles the answer under the w.mu wake holds, as its outcome
	// comes, so an upload just after sees the question as the outcome left it.
	check := func(line *events.Line) bool {
		done := outcomeOf(line)
		if done {
			settle()
		}
		return done
	}
	// The outcome is awaited past the post, on a context the page leaving
	// does not end. The question takes no upload until the run took or
	// refused this answer, the question closed or the run ended, and each of
	// these ends the wait: no upload is left out of the files the answer
	// gave, and no question stays locked once nothing can answer it.
	// answered drops its waiter when the page leaves instead, as no upload
	// waits on the outcome of what it sends.
	outcome := make(chan error, 1)
	go func() {
		err := w.await(context.WithoutCancel(r.Context()), answer, 0, check)
		w.mu.Lock()
		settle()
		w.mu.Unlock()
		outcome <- err
	}()
	select {
	case err = <-outcome:
	case <-r.Context().Done():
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

// openTyped is a copy of the open typed question id, an agent's or a human
// step's, nil when none is. w.mu must not be held.
func (w *Web) openTyped(id string) *request {
	w.mu.Lock()
	defer w.mu.Unlock()
	req := w.open(id)
	if req == nil || !typedOf(req) {
		return nil
	}
	return req
}

// serveAttachment answers content?of=attachment&id=<question>&index=<n>
// with the file the open typed question id shows at index n, from the
// path the question holds: a path the page sends is never read. An image
// shows in place, and any other file only downloads.
func (w *Web) serveAttachment(rw http.ResponseWriter, q url.Values) {
	n, err := strconv.Atoi(q.Get("index"))
	if err != nil || n < 0 {
		respond(rw, http.StatusBadRequest, contentReply{Error: "an attachment is read as content?of=attachment&id=<question>&index=<number>"})
		return
	}
	req := w.openTyped(q.Get("id"))
	if req == nil {
		respond(rw, http.StatusNotFound, contentReply{Error: "no question " + q.Get("id") + " that shows files is open"})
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
// files of askhuman.MaxUploadTotal bytes in all, those being stored among
// them, and none while its answer is being sent. A human step's question
// takes none.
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
	req := w.openTyped(q.Get("id"))
	if req == nil {
		respond(rw, http.StatusConflict, uploadReply{Error: errNotWaiting.Error()})
		return
	}
	if req.Source != events.SourceAgent {
		respond(rw, http.StatusBadRequest, uploadReply{Error: "a human step's question takes no files: " + takesStepTyped})
		return
	}
	reader := w.contentReader()
	if reader == nil {
		respond(rw, http.StatusConflict, uploadReply{Error: "the page has not attached to the run yet"})
		return
	}
	w.mu.Lock()
	s, code, refusal := w.reserve(req.ID)
	w.mu.Unlock()
	if refusal != "" {
		respond(rw, code, uploadReply{Error: refusal})
		return
	}
	defer func() {
		w.mu.Lock()
		w.free(s)
		w.mu.Unlock()
	}()
	var body io.Reader = r.Body
	if s.bytes < askhuman.MaxUploadSize {
		body = &capped{r: r.Body, n: s.bytes}
	}
	path, err := askhuman.StoreUpload(reader.Dir(), req.ID, q.Get("name"), body)
	if errors.Is(err, errOverTotal) {
		respond(rw, http.StatusRequestEntityTooLarge, uploadReply{Error: w.overTotal()})
		return
	}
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
	names, code, refusal := w.uploaded(s, path, info.Size())
	if refusal != "" {
		os.Remove(path)
		respond(rw, code, uploadReply{Error: refusal})
		return
	}
	respond(rw, http.StatusOK, uploadReply{OK: true, Files: names})
}

// slot is the room an upload holds of its question's limits from before
// its file is stored until it is taken or refused: one file of up to bytes
// bytes. Uploads sent at once each hold their own, so together they never
// store more files or bytes than the question takes.
type slot struct {
	id    string
	bytes int64
	held  bool
}

// inFlight is the room the uploads being stored for a question hold.
type inFlight struct {
	files int
	bytes int64
}

// reserve holds a slot for an upload to the question id, as large as one
// file may be or the room the question has left, whichever is less, or
// gives the status and the error the upload is refused with. w.mu must be
// held.
func (w *Web) reserve(id string) (*slot, int, string) {
	if code, refusal := w.uploadRefused(id, 0); refusal != "" {
		return nil, code, refusal
	}
	h := w.reserved[id]
	s := &slot{id: id, bytes: min(askhuman.MaxUploadSize, w.uploadTotal-w.uploadBytes[id]-h.bytes), held: true}
	w.reserved[id] = inFlight{files: h.files + 1, bytes: h.bytes + s.bytes}
	return s, 0, ""
}

// free gives back the room s holds, once. w.mu must be held.
func (w *Web) free(s *slot) {
	if !s.held {
		return
	}
	s.held = false
	h := w.reserved[s.id]
	if h.files <= 1 {
		delete(w.reserved, s.id)
		return
	}
	w.reserved[s.id] = inFlight{files: h.files - 1, bytes: h.bytes - s.bytes}
}

// errOverTotal is what an upload fails with once it holds more bytes than
// the room its question had left.
var errOverTotal = errors.New("the files are more than the question takes in all")

// capped reads r, and fails with errOverTotal once r holds more than n
// bytes, having read no more than n.
type capped struct {
	r io.Reader
	n int64
}

func (c *capped) Read(p []byte) (int, error) {
	if int64(len(p)) > c.n+1 {
		p = p[:c.n+1]
	}
	k, err := c.r.Read(p)
	if int64(k) > c.n {
		k = int(c.n)
		c.n = 0
		return k, errOverTotal
	}
	c.n -= int64(k)
	return k, err
}

// overTotal is the error an upload past the bytes a question takes is
// refused with.
func (w *Web) overTotal() string {
	return fmt.Sprintf("a question takes at most %d MiB of files in all", w.uploadTotal>>20)
}

// uploadRefused is the status and the error an upload of size bytes to the
// question id is refused with, or no error when the question takes it,
// beside the uploads being stored for it. w.mu must be held.
func (w *Web) uploadRefused(id string, size int64) (int, string) {
	h := w.reserved[id]
	switch {
	case !slices.ContainsFunc(w.requests, func(r *request) bool { return r.ID == id }):
		return http.StatusConflict, errNotWaiting.Error()
	case w.answering[id] != "":
		return http.StatusConflict, "the answer is already being sent"
	case len(w.uploads[id])+h.files >= askhuman.MaxUploads:
		return http.StatusRequestEntityTooLarge, fmt.Sprintf("a question takes at most %d files", askhuman.MaxUploads)
	case w.uploadBytes[id]+h.bytes+size > w.uploadTotal:
		return http.StatusRequestEntityTooLarge, w.overTotal()
	}
	return 0, ""
}

// uploaded frees the slot s and adds the file at path, of size bytes, to
// what the answer to its question gives, and sends the question again with
// the names of its files. When the question no longer takes it, it gives
// the status and the error it is refused with instead.
func (w *Web) uploaded(s *slot, path string, size int64) ([]string, int, string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.free(s)
	id := s.id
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
