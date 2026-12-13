package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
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

// A human step's typed question goes to the page as a typed question, with
// no source, and takes values in its kind's shape.
func TestAStepsTypedQuestionIsAnsweredWithValues(t *testing.T) {
	a := attachTo(t, t.TempDir())
	ev := agentQuestion("q1", pickOne, nil, nil)
	ev.Source = ""
	a.feed(t, ev)
	b, _ := json.Marshal(a.snapshot(t)["requests"])
	var reqs []map[string]any
	json.Unmarshal(b, &reqs)
	if q := reqs[0]; q["prompt"] != "Which **database**?" || q["question_kind"] != "choice" || q["source"] != nil || len(q["options"].([]any)) != 2 {
		t.Errorf("the question %v", q)
	}
	if p := answer(t, a.post("answer", `{"id":"q1","values":"mysql"}`, nil)); p.code != http.StatusUnprocessableEntity {
		t.Errorf("a value that is no option: %d %v", p.code, p.body)
	}
	got := a.post("answer", `{"id":"q1","values":"lite"}`, nil)
	r := a.reply(t, 1)
	if r["values"] != "lite" || r["answer"] != "q1" {
		t.Errorf("the choice reply %v", r)
	}
	a.feed(t, events.Closed{Event: "closed", ID: "q1", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the choice: %d %v", p.code, p.body)
	}
}

var lists = askhuman.Request{Prompt: "List the hosts.", Kind: askhuman.KindForm, Schema: json.RawMessage(
	`{"type":"object","properties":{` +
		`"ports":{"type":"array","items":{"type":"integer","minimum":1},"uniqueItems":true,"minItems":1},` +
		`"envs":{"type":"array","items":{"type":"string","enum":["dev","prod"]}},` +
		`"hosts":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string","title":"Host"},"tls":{"type":"boolean"}},"required":["name"],"additionalProperties":false}},` +
		`"tags":{"type":"array","items":{"type":"object","additionalProperties":{"type":"string","maxLength":8}}}}}`)}

// A form's list field reaches the page with what its grid needs, its items'
// type, enum and columns, and a list that does not fit is refused by the
// server whatever the page sent.
func TestAFormsListIsAGridAndCheckedOnTheServer(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, agentQuestion("q1", lists, nil, nil))
	b, _ := json.Marshal(a.snapshot(t)["requests"].([]any)[0].(map[string]any)["form"])
	for _, want := range []string{
		`{"items":{"minimum":1,"type":"integer"},"min_items":1,"name":"ports","type":"array","unique_items":true}`,
		`{"enum":["dev","prod"],"items":{"enum":["dev","prod"],"type":"string"},"name":"envs","type":"array"}`,
		`"items":{"columns":[{"name":"name","required":true,"title":"Host","type":"string"},{"name":"tls","type":"boolean"}],"type":"object"}`,
		`"items":{"extra":{"max_length":8,"type":"string"},"type":"object"}`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the form %s lacks %s", b, want)
		}
	}
	for _, c := range []struct{ body, want string }{
		{`{"id":"q1","values":{"ports":[80,80]}}`, `"field":"ports","msg":"items 0 and 1 are equal"`},
		{`{"id":"q1","values":{"ports":[80,"http"]}}`, `"field":"ports","msg":"[1]: \"http\" is not a whole number"`},
		{`{"id":"q1","values":{"ports":[]}}`, `"field":"ports"`},
		{`{"id":"q1","values":{"envs":["qa"]}}`, `"field":"envs"`},
		{`{"id":"q1","values":{"hosts":[{"tls":true}]}}`, `"field":"hosts"`},
		{`{"id":"q1","values":{"hosts":[{"name":"a","more":{"x":1}}]}}`, `"field":"hosts","msg":"[0]: has more, which the schema does not allow"`},
		{`{"id":"q1","values":{"hosts":"a, b"}}`, `"field":"hosts"`},
		{`{"id":"q1","values":{"ports":[0]}}`, `"field":"ports","msg":"[0]: 0 is below minimum 1"`},
		{`{"id":"q1","values":{"tags":[{"env":"production"}]}}`, `"field":"tags","msg":"[0].env: \"production\" is 10 characters, above maxLength 8"`},
	} {
		p := answer(t, a.post("answer", c.body, nil))
		b, _ := json.Marshal(p.body)
		if p.code != http.StatusUnprocessableEntity || !strings.Contains(string(b), c.want) {
			t.Errorf("%s: %d %s, want %s", c.body, p.code, b, c.want)
		}
	}
	if a.replied() != 0 {
		t.Fatal("a list that does not fit went to the run")
	}
	a.post("answer", `{"id":"q1","values":{"ports":"80, 443","envs":["prod"],"hosts":[{"name":"a","tls":true}]}}`, nil)
	r := a.reply(t, 1)
	if v, _ := json.Marshal(r["values"]); string(v) != `{"envs":["prod"],"hosts":[{"name":"a","tls":true}],"ports":[80,443]}` {
		t.Errorf("the answer reply %s", v)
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

	// The bytes a question takes in all are lowered, so its files add up
	// to them with a few MiB.
	a.w.uploadTotal = 2 << 20
	a.feed(t, agentQuestion("q2", askhuman.Request{Prompt: "Send the videos.", Kind: askhuman.KindText}, nil, nil))
	to := func(name string) func(*http.Request) {
		return func(r *http.Request) { r.URL.RawQuery = "id=q2&name=" + name }
	}
	if rec := a.upload("", strings.Repeat("x", 3<<19), to("a.mp4")); rec.Code != http.StatusOK {
		t.Fatalf("the first video: %d %s", rec.Code, rec.Body)
	}
	rec = a.upload("", strings.Repeat("x", 1<<20), to("b.mp4"))
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "2 MiB") {
		t.Errorf("an upload over the total: %d %s", rec.Code, rec.Body)
	}
	if rec := a.upload("", strings.Repeat("x", 1<<19), to("c.mp4")); rec.Code != http.StatusOK {
		t.Errorf("an upload that fills the total: %d %s", rec.Code, rec.Body)
	}
	if names := stored(t, filepath.Join(dir, "questions", "q2")); fmt.Sprint(names) != "[a.mp4 c.mp4]" {
		t.Errorf("the question's folder holds %v", names)
	}
}

// stored are the names of the files in the folder dir.
func stored(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// Uploads sent at once each hold their room before their file is stored,
// so together they store no more files or bytes than the question takes,
// and those past its files are refused before they send a byte.
func TestUploadsSentAtOnceKeepToTheLimits(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	a.w.uploadTotal = 2 << 20
	a.feed(t, agentQuestion("q1", askhuman.Request{Prompt: "Send the logos.", Kind: askhuman.KindText}, nil, nil))
	n := askhuman.MaxUploads + 2
	bodies := make([]*io.PipeWriter, n)
	codes := make(chan int, n)
	for i := range n {
		r, w := io.Pipe()
		bodies[i] = w
		go func() {
			defer r.Close()
			codes <- a.upload(fmt.Sprintf("logo%d.png", i), "", func(req *http.Request) { req.Body = r }).Code
		}()
	}
	for range n - askhuman.MaxUploads {
		select {
		case code := <-codes:
			if code != http.StatusRequestEntityTooLarge {
				t.Fatalf("an upload past the question's files, while the others are sent: %d", code)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("no upload past the question's files was refused while the others are sent")
		}
	}
	for _, w := range bodies {
		go func() {
			w.Write([]byte(strings.Repeat("x", 1<<20)))
			w.Close()
		}()
	}
	ok := 0
	for range askhuman.MaxUploads {
		if <-codes == http.StatusOK {
			ok++
		}
	}
	var total int64
	names := stored(t, filepath.Join(dir, "questions", "q1"))
	for _, name := range names {
		info, err := os.Stat(filepath.Join(dir, "questions", "q1", name))
		if err != nil {
			t.Fatal(err)
		}
		total += info.Size()
	}
	if ok == 0 || len(names) != ok || total > 2<<20 {
		t.Errorf("%d uploads were taken, and the folder holds %d files of %d bytes", ok, len(names), total)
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

	// An answer the run has not settled keeps the question from uploads
	// however long it waits, and lets go of it once the question closes.
	ctx, cancel = context.WithCancel(t.Context())
	got = a.post("answer", `{"id":"q1","values":"Here they are."}`, func(r *http.Request) { *r = *r.WithContext(ctx) })
	r = a.reply(t, 2)
	cancel()
	answer(t, got)
	if rec := a.upload("later.png", "x", nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already being sent") {
		t.Errorf("an upload while the answer is unsettled: %d %s", rec.Code, rec.Body)
	}
	if files := fmt.Sprint(r["files"]); files != "["+filepath.Join(dir, "questions", "q1", "late.png")+"]" {
		t.Errorf("the answer gives %s", files)
	}
	a.feed(t, events.Closed{Event: "closed", ID: "q1"})
	waitfor.WaitFor(t, "the unsettled answer to let go of the closed question", func() bool {
		a.w.mu.Lock()
		defer a.w.mu.Unlock()
		return a.w.answering["q1"] == "" && len(a.w.waiters) == 0
	})
}

// stepQuestion is the question event of a human step's input q, as the run
// sends it: no source, its kind, and its ask and choices filled for a
// client that reads only those.
func stepQuestion(id string, q askhuman.Request, atts []events.Attachment) events.Question {
	ask, choices := q.Legacy()
	ev := events.Question{Event: "question", ID: id, Step: "pick-" + id, Ask: ask, Choices: choices,
		Kind: string(q.Kind), Schema: q.Schema, Default: q.Default, Attachments: atts}
	for _, o := range q.Options {
		ev.Options = append(ev.Options, events.Option(o))
	}
	return ev
}

var curate = askhuman.Request{Prompt: "Which tickets ship?", Kind: askhuman.KindMultiChoice, Default: []any{"b"},
	Options: []askhuman.Option{{ID: "a", Group: "Now"}, {ID: "b", Label: "Bee", Group: "Later", Selected: true}, {ID: "c"}}}

// A human step's typed question reaches the page as an agent's does, with
// its kind, its options with their group and whether each starts selected,
// and its files by name, but with no source.
func TestAStepsTypedQuestionShowsWhatItAsks(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, stepQuestion("q1", curate, []events.Attachment{{Path: "/secret/w/list.md", Label: "The list"}}))
	b, _ := json.Marshal(a.snapshot(t)["requests"])
	var reqs []map[string]any
	json.Unmarshal(b, &reqs)
	q := reqs[0]
	if q["prompt"] != "Which tickets ship?" || q["question_kind"] != "multi_choice" || q["source"] != nil || fmt.Sprint(q["default"]) != "[b]" {
		t.Errorf("the question %v", q)
	}
	opts, _ := json.Marshal(q["options"])
	if want := `[{"group":"Now","id":"a"},{"group":"Later","id":"b","label":"Bee","selected":true},{"id":"c"}]`; string(opts) != want {
		t.Errorf("the options %s, want %s", opts, want)
	}
	if atts := fmt.Sprint(q["attachments"]); atts != "[map[label:The list name:list.md]]" || strings.Contains(string(b), "/secret/") {
		t.Errorf("the attachments %s", atts)
	}
}

// A human step's typed question takes values, checked before they go, and
// its value alone: decline, a note beside the value and a file are refused
// before anything goes to the run. Its files are served as an agent's are.
func TestAStepsTypedQuestionTakesItsValueAlone(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "list.md")
	os.WriteFile(list, []byte("# Tickets"), 0o644)
	a := attachTo(t, dir)
	a.feed(t, stepQuestion("q1", curate, []events.Attachment{{Path: list, Type: "text/markdown"}}))
	if rec := get(a.w, "content?of=attachment&id=q1&index=0", "127.0.0.1:1"); rec.Code != http.StatusOK || rec.Body.String() != "# Tickets" {
		t.Errorf("the step's attachment: %d %q", rec.Code, rec.Body)
	}
	if rec := a.upload("logo.png", "PNG", nil); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "takes no files") {
		t.Errorf("an upload to a step's question: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "questions")); !os.IsNotExist(err) {
		t.Error("a refused upload stored a file")
	}
	for _, c := range []struct {
		body string
		code int
		want string
	}{
		{`{"id":"q1","action":"decline"}`, http.StatusBadRequest, "cannot be declined"},
		{`{"id":"q1","values":["a"],"text":"ship it"}`, http.StatusBadRequest, "no note beside it"},
		{`{"id":"q1","values":["zz"]}`, http.StatusUnprocessableEntity, "is not an option"},
	} {
		p := answer(t, a.post("answer", c.body, nil))
		b, _ := json.Marshal(p.body)
		if p.code != c.code || !strings.Contains(string(b), c.want) {
			t.Errorf("%s: %d %s, want %d %s", c.body, p.code, b, c.code, c.want)
		}
	}
	if a.replied() != 0 {
		t.Fatal("an answer the step's question refuses went to the run")
	}
	got := a.post("answer", `{"id":"q1","values":["c","a"]}`, nil)
	r := a.reply(t, 1)
	if r["answer"] != "q1" || fmt.Sprint(r["values"]) != "[c a]" || r["files"] != nil || r["text"] != nil {
		t.Errorf("the answer reply %v", r)
	}
	a.feed(t, events.Closed{Event: "closed", ID: "q1", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the answer: %d %v", p.code, p.body)
	}
}
