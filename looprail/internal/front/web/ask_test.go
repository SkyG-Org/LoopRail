package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// agentQuestion is the question event of an agent's question q, as the run
// sends it, with its ask and choices filled for a client that reads only
// those.
func agentQuestion(id string, q askhuman.Request, atts []events.Attachment, proposal *events.Proposal) events.Question {
	ask, choices := q.Legacy()
	ev := events.Question{Event: "question", ID: id, Step: "ask-" + id, Ask: ask, Choices: choices, Source: events.SourceAgent,
		Kind: string(q.Kind), Schema: q.Schema, Default: q.Default, Attachments: atts, Proposal: proposal}
	for _, o := range q.Options {
		ev.Options = append(ev.Options, events.Option{ID: o.ID, Label: o.Label, Description: o.Description})
	}
	return ev
}

var pickOne = askhuman.Request{Prompt: "Which **database**?", Kind: askhuman.KindChoice,
	Options: []askhuman.Option{{ID: "pg", Label: "Postgres", Description: "The one we run."}, {ID: "lite", Label: "SQLite"}}}

var settings = askhuman.Request{Prompt: "Fill in the release.", Kind: askhuman.KindForm, Schema: json.RawMessage(
	`{"type":"object","properties":{"name":{"type":"string","title":"Name"},"count":{"type":"integer","minimum":1}},"required":["name"]}`)}

// The page gets an agent's question as its prompt alone, its kind with
// what answers it, its files by name and the operator's proposal, and
// never the path of a file.
func TestAnAgentsQuestionShowsWhatItAsks(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, agentQuestion("q1", pickOne, []events.Attachment{{Path: "/secret/w/plan.md", Label: "The plan", Size: 3, Type: "text/markdown; charset=utf-8"},
		{Path: "/secret/w/shot.png", Type: "image/png"}}, &events.Proposal{Value: "pg", Evidence: "go.mod names pgx."}))
	b, _ := json.Marshal(a.snapshot(t)["requests"])
	var reqs []map[string]any
	json.Unmarshal(b, &reqs)
	q := reqs[0]
	if q["prompt"] != "Which **database**?" || q["question_kind"] != "choice" || q["source"] != "agent" {
		t.Errorf("the question %v", q)
	}
	if opts := q["options"].([]any); len(opts) != 2 || opts[0].(map[string]any)["label"] != "Postgres" {
		t.Errorf("the options %v", q["options"])
	}
	atts := q["attachments"].([]any)
	first, second := atts[0].(map[string]any), atts[1].(map[string]any)
	if first["name"] != "plan.md" || first["label"] != "The plan" || first["image"] != nil || second["image"] != true {
		t.Errorf("the attachments %v", atts)
	}
	if strings.Contains(string(b), "/secret/") {
		t.Errorf("the page got the path of an attachment: %s", b)
	}
	if p := q["proposal"].(map[string]any); p["value"] != "pg" || p["evidence"] != "go.mod names pgx." {
		t.Errorf("the proposal %v", p)
	}
}

// An answer in the kind's shape is checked before it goes: one that does
// not fit is refused at once, a form's by its field; one that fits goes to
// the run as values, and the run's refusal of it is the post's.
func TestAnAgentsQuestionIsAnsweredWithValues(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, agentQuestion("q1", pickOne, nil, nil), agentQuestion("q2", settings, nil, nil))
	for _, c := range []struct{ body, want string }{
		{`{"id":"q1","values":"mysql"}`, `is not an option; answer one of pg, lite`},
		{`{"id":"q1","values":["pg"]}`, `is not an option id`},
		{`{"id":"q2","values":{"count":"2"}}`, `"field":"name","msg":"is required"`},
		{`{"id":"q2","values":{"name":"x","count":"0"}}`, `"field":"count"`},
	} {
		p := answer(t, a.post("answer", c.body, nil))
		b, _ := json.Marshal(p.body)
		if p.code != http.StatusUnprocessableEntity || !strings.Contains(string(b), c.want) {
			t.Errorf("%s: %d %s", c.body, p.code, b)
		}
	}
	if a.replied() != 0 {
		t.Fatal("an answer that does not fit went to the run")
	}
	got := a.post("answer", `{"id":"q2","values":{"name":"v2","count":"3"}}`, nil)
	r := a.reply(t, 1)
	if v := r["values"].(map[string]any); r["answer"] != "q2" || v["name"] != "v2" || v["count"] != float64(3) {
		t.Errorf("the answer reply %v", r)
	}
	a.feed(t, events.Error{Event: "error", Error: events.BadInput, ID: "q2", Field: "name", Message: "v2 is taken", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(p.body["errors"]), "v2 is taken") {
		t.Errorf("a field the run refused: %d %v", p.code, p.body)
	}
	got = a.post("answer", `{"id":"q1","values":"pg"}`, nil)
	r = a.reply(t, 2)
	if r["values"] != "pg" || r["answer"] != "q1" {
		t.Errorf("the choice reply %v", r)
	}
	a.feed(t, events.Error{Event: "error", Error: events.BadInput, ID: "q1", Field: "values", Message: "the agent moved on", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusConflict || !strings.Contains(fmt.Sprint(p.body["error"]), "the agent moved on") {
		t.Errorf("a refused choice: %d %v", p.code, p.body)
	}
	got = a.post("answer", `{"id":"q1","action":"decline"}`, nil)
	r = a.reply(t, 3)
	if r["action"] != "decline" || r["values"] != nil {
		t.Errorf("the decline reply %v", r)
	}
	a.feed(t, events.Closed{Event: "closed", ID: "q1", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the decline: %d %v", p.code, p.body)
	}
}

// An attachment is served by its question's id and index, from the path
// the question holds and no path the page sends: an image in place, any
// other file only as a download, and nothing once the question closed.
func TestAnAttachmentIsServedByIndex(t *testing.T) {
	dir := t.TempDir()
	plan, shot := filepath.Join(dir, "plan.html"), filepath.Join(dir, "shot.png")
	os.WriteFile(plan, []byte("<script>alert(1)</script>"), 0o644)
	os.WriteFile(shot, []byte("\x89PNG"), 0o644)
	a := attachTo(t, dir)
	a.feed(t, agentQuestion("q1", pickOne, []events.Attachment{{Path: plan, Type: "text/html"}, {Path: shot, Type: "image/png"}}, nil))
	rec := get(a.w, "content?of=attachment&id=q1&index=0&path="+shot, "127.0.0.1:1")
	h := rec.Header()
	if rec.Code != http.StatusOK || rec.Body.String() != "<script>alert(1)</script>" {
		t.Errorf("the first attachment: %d %q", rec.Code, rec.Body)
	}
	if h.Get("Content-Type") != "application/octet-stream" || h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment;") {
		t.Errorf("an HTML attachment is served as %v", h)
	}
	rec = get(a.w, "content?of=attachment&id=q1&index=1", "127.0.0.1:1")
	if rec.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline;") {
		t.Errorf("an image is served as %v", rec.Header())
	}
	for _, q := range []string{"id=q1&index=2", "id=q1&index=-1", "id=q9&index=0", "id=q1"} {
		if rec := get(a.w, "content?of=attachment&"+q, "127.0.0.1:1"); rec.Code == http.StatusOK {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
	a.feed(t, events.Closed{Event: "closed", ID: "q1"})
	if rec := get(a.w, "content?of=attachment&id=q1&index=0", "127.0.0.1:1"); rec.Code != http.StatusNotFound {
		t.Errorf("an attachment of a closed question: %d", rec.Code)
	}
}

// A file a person sends is stored under the question's folder, and the
// answer gives its path; a post from another site, or as a form, is refused.
func TestAnUploadGoesWithTheAnswer(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	text := askhuman.Request{Prompt: "Send the logo.", Kind: askhuman.KindText}
	a.feed(t, agentQuestion("q1", text, nil, nil))
	upload := a.upload
	for name, edit := range map[string]func(*http.Request){
		"another site":  func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") },
		"a cross-site":  func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"a plain form":  func(r *http.Request) { r.Header.Set("Content-Type", "multipart/form-data; boundary=x") },
		"a text upload": func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
	} {
		if rec := upload("evil.txt", "x", edit); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "questions")); !os.IsNotExist(err) {
		t.Error("a refused upload stored a file")
	}
	rec := upload("..%2Flogo.png", "PNG", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"logo.png"`) {
		t.Fatalf("the upload: %d %s", rec.Code, rec.Body)
	}
	stored := filepath.Join(dir, "questions", "q1", "logo.png")
	if b, err := os.ReadFile(stored); err != nil || string(b) != "PNG" {
		t.Errorf("the stored file: %q %v", b, err)
	}
	if up := a.snapshot(t)["requests"].([]any)[0].(map[string]any)["uploads"]; fmt.Sprint(up) != "[logo.png]" {
		t.Errorf("the question's uploads %v", up)
	}
	got := a.post("answer", `{"id":"q1","values":"Here it is."}`, nil)
	r := a.reply(t, 1)
	if r["values"] != "Here it is." || fmt.Sprint(r["files"]) != "["+stored+"]" {
		t.Errorf("the answer reply %v", r)
	}
	a.feed(t, events.Closed{Event: "closed", ID: "q1", Reply: r["id"].(string)})
	answer(t, got)
	if rec := upload("late.png", "x", nil); rec.Code != http.StatusConflict {
		t.Errorf("an upload to a closed question: %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, "questions", "q1", "late.png")); !os.IsNotExist(err) {
		t.Error("an upload to a closed question left its file")
	}
}

// upload posts body as the file name for question q1, as the page does,
// with edit changing the post when it is set.
func (a *attached) upload(name, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/test/upload?id=q1&name="+name, strings.NewReader(body))
	req.Host = "127.0.0.1:1"
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Origin", "http://127.0.0.1:1")
	if edit != nil {
		edit(req)
	}
	a.w.Handler().ServeHTTP(rec, req)
	return rec
}

func TestAQuestionTakesSoManyUploads(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	a.feed(t, agentQuestion("q1", askhuman.Request{Prompt: "Send the logos.", Kind: askhuman.KindText}, nil, nil))
	for i := range askhuman.MaxUploads {
		if rec := a.upload(fmt.Sprintf("logo%d.png", i), "PNG", nil); rec.Code != http.StatusOK {
			t.Fatalf("upload %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	rec := a.upload("one-more.png", "PNG", nil)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), fmt.Sprint(askhuman.MaxUploads)) {
		t.Errorf("upload %d: %d %s", askhuman.MaxUploads+1, rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "questions", "q1", "one-more.png")); !os.IsNotExist(err) {
		t.Error("a refused upload left its file")
	}

	a.feed(t, agentQuestion("q2", askhuman.Request{Prompt: "Send the video.", Kind: askhuman.KindText}, nil, nil))
	a.w.mu.Lock()
	a.w.uploadBytes["q2"] = askhuman.MaxUploadTotal - 2
	a.w.mu.Unlock()
	big := func(r *http.Request) { r.URL.RawQuery = "id=q2&name=big.mp4" }
	rec = a.upload("", "MP4", big)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "100 MiB") {
		t.Errorf("an upload over the total: %d %s", rec.Code, rec.Body)
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "questions", "q2")); err != nil || len(entries) != 0 {
		t.Errorf("an upload over the total left %v (%v)", entries, err)
	}
}

func TestAnUploadWhileTheAnswerIsSentIsRefused(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	a.feed(t, agentQuestion("q1", askhuman.Request{Prompt: "Send the logo.", Kind: askhuman.KindText}, nil, nil))
	if rec := a.upload("logo.png", "PNG", nil); rec.Code != http.StatusOK {
		t.Fatalf("the upload: %d %s", rec.Code, rec.Body)
	}
	got := a.post("answer", `{"id":"q1","values":"Here it is."}`, nil)
	r := a.reply(t, 1)
	if rec := a.upload("late.png", "x", nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already being sent") {
		t.Errorf("an upload while the answer is sent: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "questions", "q1", "late.png")); !os.IsNotExist(err) {
		t.Error("a refused upload left its file")
	}
	logo := filepath.Join(dir, "questions", "q1", "logo.png")
	up := a.snapshot(t)["requests"].([]any)[0].(map[string]any)["uploads"]
	if fmt.Sprint(up) != "[logo.png]" || fmt.Sprint(r["files"]) != "["+logo+"]" {
		t.Errorf("the answer gives %v, the question shows %v", r["files"], up)
	}

	a.feed(t, events.Error{Event: "error", Error: events.BadInput, ID: "q1", Field: "values", Message: "say more", Reply: r["id"].(string)})
	if p := answer(t, got); p.code == http.StatusOK {
		t.Fatalf("a refused answer: %v", p)
	}
	if rec := a.upload("late.png", "x", nil); rec.Code != http.StatusOK {
		t.Errorf("an upload after a refused answer: %d %s", rec.Code, rec.Body)
	}
	got = a.post("answer", `{"id":"q1","values":"Here they are."}`, nil)
	r = a.reply(t, 2)
	want := "[" + logo + " " + filepath.Join(dir, "questions", "q1", "late.png") + "]"
	if fmt.Sprint(r["files"]) != want {
		t.Errorf("the answer gives %v, not %s", r["files"], want)
	}
	a.feed(t, events.Closed{Event: "closed", ID: "q1", Reply: r["id"].(string)})
	answer(t, got)
}

func TestAPageThatLeavesKeepsTheQuestionFromUploadsUntilTheOutcome(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	a.feed(t, agentQuestion("q1", askhuman.Request{Prompt: "Send the logo.", Kind: askhuman.KindText}, nil, nil))
	ctx, cancel := context.WithCancel(t.Context())
	got := a.post("answer", `{"id":"q1","values":"Here it is."}`, func(r *http.Request) { *r = *r.WithContext(ctx) })
	r := a.reply(t, 1)
	cancel()
	answer(t, got)
	if rec := a.upload("late.png", "x", nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already being sent") {
		t.Errorf("an upload once the page left: %d %s", rec.Code, rec.Body)
	}
	a.feed(t, events.Error{Event: "error", Error: events.BadInput, ID: "q1", Field: "values", Message: "say more", Reply: r["id"].(string)})
	if rec := a.upload("late.png", "x", nil); rec.Code != http.StatusOK {
		t.Errorf("an upload after the run refused the answer: %d %s", rec.Code, rec.Body)
	}

	// A run that never settles the answer keeps the question locked for
	// answerWait at most.
	a.w.answerWait = time.Millisecond
	ctx, cancel = context.WithCancel(t.Context())
	got = a.post("answer", `{"id":"q1","values":"Here they are."}`, func(r *http.Request) { *r = *r.WithContext(ctx) })
	a.reply(t, 2)
	cancel()
	answer(t, got)
	waitfor.WaitFor(t, "the unsettled answer to let go of the question", func() bool {
		a.w.mu.Lock()
		defer a.w.mu.Unlock()
		return a.w.answering["q1"] == "" && len(a.w.waiters) == 0
	})
	if rec := a.upload("later.png", "x", nil); rec.Code != http.StatusOK {
		t.Errorf("an upload once the unsettled answer was given up: %d %s", rec.Code, rec.Body)
	}
}
