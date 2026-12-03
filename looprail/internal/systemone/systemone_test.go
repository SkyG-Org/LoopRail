package systemone_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
	"github.com/SkyG-Org/Looprail/looprail/internal/systemone/systemonetest"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

const model = "jev-latest"

var (
	noul   = systemone.Question{Type: systemone.TypeNoul, Instructions: "Is this about billing?"}
	choice = systemone.Question{
		Type:         systemone.TypeChoice,
		Instructions: "What is the tone?",
		Choices:      map[string]string{"angry": "Upset", "calm": "Polite"},
	}
	score = systemone.Question{
		Type:         systemone.TypeScore,
		Instructions: "How urgent is it?",
		Levels:       []string{"Can wait", "This week", "Today"},
	}
)

func request(questions map[string]systemone.Question) systemone.Request {
	return systemone.Request{Model: model, State: "I was charged twice.", Questions: questions}
}

func oneNoul() systemone.Request {
	return request(map[string]systemone.Question{"billing": noul})
}

type waits struct{ asked []time.Duration }

func start(t *testing.T) (*systemonetest.Server, *systemone.Client, *waits) {
	t.Helper()
	srv := systemonetest.New(t, systemonetest.Options{})
	w := &waits{}
	client := &systemone.Client{
		Endpoint: srv.URL,
		Key:      systemonetest.DefaultKey,
		Wait: func(_ context.Context, d time.Duration) error {
			w.asked = append(w.asked, d)
			return nil
		},
	}
	return srv, client, w
}

func wantFailure(t *testing.T, err error, kind systemone.Kind, status int) *systemone.Error {
	t.Helper()
	failure, ok := errors.AsType[*systemone.Error](err)
	if !ok {
		t.Fatalf("error = %v, want a *systemone.Error", err)
	}
	if failure.Kind != kind || failure.Status != status {
		t.Fatalf("error = %q with status %d, want %q with status %d", failure.Kind, failure.Status, kind, status)
	}
	return failure
}

func wantJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var gotValue, wantValue any
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Fatalf("body %s: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Errorf("body = %s, want %s", got, want)
	}
}

func TestLookup(t *testing.T) {
	want := map[string]systemone.Backend{
		"typesafe":    {Endpoint: "https://api.typesafe.ai/v1/systemone", AuthEnv: "TYPESAFE_API_KEY", Format: systemone.FormatSystemOne, MaxChoices: 255, Verified: true},
		"commandcode": {Endpoint: "https://api.commandcode.ai/provider/v1/systemone", AuthEnv: "COMMAND_CODE_API_KEY", Format: systemone.FormatSystemOne, MaxQuestions: 100, Verified: true},
		"opencode":    {Endpoint: "https://opencode.ai/inference/systemone/v1/systemone", AuthEnv: "OPENCODE_API_KEY", Format: systemone.FormatSystemOne, Verified: true},
		"openrouter":  {Endpoint: "https://openrouter.ai/api/v1/systemone", AuthEnv: "OPENROUTER_API_KEY", Format: systemone.FormatSystemOne, Verified: true},
		"openai":      {Endpoint: "https://api.openai.com/v1/decisions", AuthEnv: "OPENAI_API_KEY", Format: systemone.FormatOpenAI, MaxQuestions: 400, Verified: true},
		"google":      {Endpoint: "https://generativelanguage.googleapis.com/v1beta/decisions", AuthEnv: "GEMINI_API_KEY", AuthHeader: "x-goog-api-key", Format: systemone.FormatGemini},
	}
	names := systemone.Providers()
	if !slices.Equal(names, []string{"typesafe", "commandcode", "opencode", "openrouter", "openai", "google"}) {
		t.Errorf("Providers() = %v", names)
	}
	for _, name := range names {
		if got, ok := systemone.Lookup(name); !ok || got != want[name] {
			t.Errorf("Lookup(%s) = %+v, %v, want %+v", name, got, ok, want[name])
		}
	}
	for _, name := range []string{"jev", "other"} {
		if _, ok := systemone.Lookup(name); ok {
			t.Errorf("Lookup(%s) found a backend", name)
		}
	}
}

func TestKeyHeader(t *testing.T) {
	t.Run("in its own header", func(t *testing.T) {
		srv := systemonetest.New(t, systemonetest.Options{AuthHeader: "x-goog-api-key"})
		client := &systemone.Client{Endpoint: srv.URL, AuthHeader: "x-goog-api-key", Key: systemonetest.DefaultKey}
		if _, err := client.Decide(t.Context(), oneNoul()); err != nil {
			t.Fatal(err)
		}
		if got := srv.Calls()[0].Authorization; got != systemonetest.DefaultKey {
			t.Errorf("x-goog-api-key = %q", got)
		}
	})
	t.Run("no key sends none", func(t *testing.T) {
		var got http.Header
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.Header.Clone()
			_, _ = w.Write([]byte(`{"model":"m","answers":{"billing":{"type":"noul","noul":0.5}}}`))
		}))
		defer srv.Close()
		client := &systemone.Client{Endpoint: srv.URL}
		if _, err := client.Decide(t.Context(), oneNoul()); err != nil {
			t.Fatal(err)
		}
		if _, ok := got["Authorization"]; ok {
			t.Errorf("headers = %v, want no Authorization", got)
		}
	})
}

func TestFailover(t *testing.T) {
	want := map[systemone.Kind]bool{
		systemone.KindKeyRejected:     true,
		systemone.KindUnknownModel:    true,
		systemone.KindOverloaded:      true,
		systemone.KindNetwork:         true,
		systemone.KindUnexpected:      true,
		systemone.KindRequestRejected: false,
		systemone.KindRefused:         false,
	}
	for kind, failover := range want {
		if got := (&systemone.Error{Kind: kind}).Failover(); got != failover {
			t.Errorf("%q: Failover() = %v, want %v", kind, got, failover)
		}
	}
}

func TestDecideSendsTheRequest(t *testing.T) {
	tests := []struct {
		name     string
		question systemone.Question
		want     string
	}{
		{"noul", noul, `{"type":"noul","instructions":"Is this about billing?"}`},
		{"choice", choice, `{"type":"choice","instructions":"What is the tone?","criteria":{"angry":"Upset","calm":"Polite"}}`},
		{"score", score, `{"type":"score","instructions":"How urgent is it?","criteria":["Can wait","This week","Today"]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, client, _ := start(t)
			if _, err := client.Decide(t.Context(), request(map[string]systemone.Question{"q": tt.question})); err != nil {
				t.Fatal(err)
			}
			calls := srv.Calls()
			if len(calls) != 1 {
				t.Fatalf("calls = %d, want 1", len(calls))
			}
			call := calls[0]
			if call.Method != http.MethodPost || call.Path != "/v1/systemone" || call.Model != model {
				t.Errorf("call = %s %s for %q", call.Method, call.Path, call.Model)
			}
			if call.Authorization != "Bearer "+systemonetest.DefaultKey {
				t.Errorf("Authorization = %q", call.Authorization)
			}
			wantJSON(t, call.Body, `{"model":"jev-latest","state":"I was charged twice.","questions":{"q":`+tt.want+`}}`)
		})
	}
}

func TestDecideSendsStructuredState(t *testing.T) {
	srv, client, _ := start(t)
	req := oneNoul()
	req.State = map[string]any{"subject": "Duplicate charge"}
	if _, err := client.Decide(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	wantJSON(t, srv.Calls()[0].Body, `{"model":"jev-latest","state":{"subject":"Duplicate charge"},"questions":{"billing":{"type":"noul","instructions":"Is this about billing?"}}}`)
}

func TestDecideDecodesEachAnswer(t *testing.T) {
	srv, client, _ := start(t)
	want := map[string]systemone.Answer{
		"billing": {Type: systemone.TypeNoul, Noul: 0},
		"tone": {
			Type:          systemone.TypeChoice,
			Choice:        "calm",
			Confidence:    0.7,
			Probabilities: map[string]float64{"angry": 0.2, "calm": 0.8},
		},
		"urgency": {
			Type:          systemone.TypeScore,
			Score:         1.7,
			Confidence:    0.55,
			Legend:        map[string]any{"0": "Can wait", "1": "This week", "2": "Today"},
			Probabilities: map[string]float64{"0": 0.1, "1": 0.1, "2": 0.8},
		},
	}
	for name, a := range want {
		srv.SetAnswer(name, a)
	}
	srv.SetUsage(systemone.Usage{InputTokens: 7, OutputTokens: 3})
	res, err := client.Decide(t.Context(), request(map[string]systemone.Question{"billing": noul, "tone": choice, "urgency": score}))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Answers, want) {
		t.Errorf("answers = %+v, want %+v", res.Answers, want)
	}
	if res.Model != model || res.Usage != (systemone.Usage{InputTokens: 7, OutputTokens: 3}) {
		t.Errorf("model = %q, usage = %+v", res.Model, res.Usage)
	}
}

func TestFakeAnswersFitTheQuestions(t *testing.T) {
	_, client, _ := start(t)
	res, err := client.Decide(t.Context(), request(map[string]systemone.Question{"billing": noul, "tone": choice, "urgency": score}))
	if err != nil {
		t.Fatal(err)
	}
	if n := res.Answers["billing"].Noul; n < 0 || n > 1 {
		t.Errorf("noul = %v", n)
	}
	tone := res.Answers["tone"]
	if _, ok := choice.Choices[tone.Choice]; !ok || tone.Confidence == 0 || len(tone.Probabilities) != len(choice.Choices) {
		t.Errorf("choice answer = %+v", tone)
	}
	urgency := res.Answers["urgency"]
	if urgency.Score < 0 || urgency.Score > 2 || urgency.Confidence == 0 || len(urgency.Probabilities) != 3 || len(urgency.Legend) != 3 {
		t.Errorf("score answer = %+v", urgency)
	}
	if res.Usage.InputTokens == 0 {
		t.Errorf("usage = %+v", res.Usage)
	}
}

func TestFakeEnforcesTheQuestionRules(t *testing.T) {
	tooManyChoices := map[string]string{}
	for i := range systemone.MaxChoices + 1 {
		tooManyChoices[strings.Repeat("c", i+1)] = "a choice"
	}
	tests := []struct {
		name     string
		question systemone.Question
	}{
		{"unknown type", systemone.Question{Type: "box"}},
		{"choice without criteria", systemone.Question{Type: systemone.TypeChoice}},
		{"too many choices", systemone.Question{Type: systemone.TypeChoice, Choices: tooManyChoices}},
		{"score without criteria", systemone.Question{Type: systemone.TypeScore}},
		{"too many levels", systemone.Question{Type: systemone.TypeScore, Levels: make([]string, systemone.MaxLevels+1)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, client, _ := start(t)
			_, err := client.Decide(t.Context(), request(map[string]systemone.Question{"q": tt.question}))
			wantFailure(t, err, systemone.KindRequestRejected, http.StatusUnprocessableEntity)
		})
	}
}

func TestDecideRejectsAnAnswerThatDoesNotFit(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"not JSON", `not json`},
		{"no answer", `{"model":"m","answers":{},"usage":{}}`},
		{"wrong type", `{"model":"m","answers":{"billing":{"type":"choice","choice":"a","confidence":1,"probabilities":{"a":1}}},"usage":{}}`},
		{"noul without its value", `{"model":"m","answers":{"billing":{"type":"noul"}},"usage":{}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, client, _ := start(t)
			srv.Script(systemonetest.Reply{Status: http.StatusOK, Body: tt.body})
			_, err := client.Decide(t.Context(), oneNoul())
			wantFailure(t, err, systemone.KindUnexpected, http.StatusOK)
		})
	}
}

func TestAnswerWithoutARequiredField(t *testing.T) {
	tests := []string{
		`{"type":"choice","confidence":1,"probabilities":{}}`,
		`{"type":"choice","choice":"a","probabilities":{}}`,
		`{"type":"choice","choice":"a","confidence":1}`,
		`{"type":"score","confidence":1,"probabilities":{}}`,
		`{"type":"score","score":1,"probabilities":{}}`,
		`{"type":"score","score":1,"confidence":1}`,
	}
	for _, body := range tests {
		var a systemone.Answer
		if err := json.Unmarshal([]byte(body), &a); err == nil {
			t.Errorf("%s decoded to %+v, want an error", body, a)
		}
	}
}

func TestDecideRefusesAnOversizedResponse(t *testing.T) {
	srv, client, _ := start(t)
	srv.Script(systemonetest.Reply{Status: http.StatusOK, Body: strings.Repeat(" ", 16<<20+1)})
	_, err := client.Decide(t.Context(), oneNoul())
	wantFailure(t, err, systemone.KindUnexpected, http.StatusOK)
}

func TestRejectedKey(t *testing.T) {
	srv, client, w := start(t)
	client.Key = "another-key"
	_, err := client.Decide(t.Context(), oneNoul())
	wantFailure(t, err, systemone.KindKeyRejected, http.StatusUnauthorized)
	if len(srv.Calls()) != 1 || len(w.asked) != 0 {
		t.Errorf("calls = %d, waits = %v, want one call and no wait", len(srv.Calls()), w.asked)
	}
}

func TestUnknownModelFromTheFake(t *testing.T) {
	_, client, _ := start(t)
	req := oneNoul()
	req.Model = "jev-0"
	_, err := client.Decide(t.Context(), req)
	failure := wantFailure(t, err, systemone.KindUnknownModel, http.StatusBadRequest)
	if !strings.Contains(failure.Message, "jev-0") {
		t.Errorf("message = %q, want the model", failure.Message)
	}
}

func TestDecideErrorClasses(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		kind    systemone.Kind
		message string
	}{
		{"404", 404, `{"detail":"Not Found"}`, systemone.KindUnknownModel, "Not Found"},
		{"400 naming the model", 400, `{"detail":"Unknown model: jev-0"}`, systemone.KindUnknownModel, "Unknown model"},
		{"400 model not found", 400, `{"detail":"The model jev-0.9 was not found"}`, systemone.KindUnknownModel, "was not found"},
		{"400 model does not exist", 400, `{"detail":"Model jev-0.9 does not exist"}`, systemone.KindUnknownModel, "does not exist"},
		{"400 with a param", 400, `{"detail":{"param":"model","message":"No such thing"}}`, systemone.KindUnknownModel, "No such thing"},
		{"400 with a code", 400, `{"detail":{"code":"model_not_found"}}`, systemone.KindUnknownModel, "model_not_found"},
		{"422 on the model field", 422, `{"detail":[{"loc":["body","model"],"msg":"Input should be a known model","type":"enum"}]}`, systemone.KindUnknownModel, "body.model: Input should be"},
		{"400", 400, `{"detail":"Invalid UTF-8"}`, systemone.KindRequestRejected, "Invalid UTF-8"},
		{"400 max tokens", 400, `{"detail":{"code":"max_tokens_exceeded","message":"Longer than the model's context length; unsupported model input"}}`, systemone.KindRequestRejected, "context length"},
		{"413", 413, `{"detail":"Too large"}`, systemone.KindRequestRejected, "Too large"},
		{"415", 415, `{"detail":"Bad encoding"}`, systemone.KindRequestRejected, "Bad encoding"},
		{"422", 422, `{"detail":[{"loc":["body","state"],"msg":"Field required","type":"missing"}]}`, systemone.KindRequestRejected, "body.state: Field required"},
		{"422 model left out", 422, `{"detail":[{"loc":["body","model"],"msg":"Field required","type":"missing"}]}`, systemone.KindRequestRejected, "body.model"},
		{"422 question named model", 422, `{"detail":[{"loc":["body","questions","model","type"],"msg":"Invalid model","type":"value_error"}]}`, systemone.KindRequestRejected, "questions.model"},
		{"418", 418, `{"message":"Boom"}`, systemone.KindUnexpected, "Boom"},
		{"403", 403, `{"error":"Forbidden"}`, systemone.KindKeyRejected, "Forbidden"},
		{"auth body on a 400", 400, `{"error":{"type":"authentication_error","message":"Bad key"}}`, systemone.KindKeyRejected, "Bad key"},
		{"not JSON", 418, `bad gateway`, systemone.KindUnexpected, "bad gateway"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, client, w := start(t)
			srv.Script(systemonetest.Reply{Status: tt.status, Body: tt.body})
			_, err := client.Decide(t.Context(), oneNoul())
			failure := wantFailure(t, err, tt.kind, tt.status)
			if !strings.Contains(failure.Message, tt.message) {
				t.Errorf("message = %q, want %q in it", failure.Message, tt.message)
			}
			if len(srv.Calls()) != 1 || len(w.asked) != 0 {
				t.Errorf("calls = %d, waits = %v, want one call and no wait", len(srv.Calls()), w.asked)
			}
		})
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNetworkFailure(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	client := &systemone.Client{Endpoint: gone.URL, Key: "k"}
	_, err := client.Decide(t.Context(), oneNoul())
	failure := wantFailure(t, err, systemone.KindNetwork, 0)
	if failure.Err == nil || !errors.Is(err, failure.Err) {
		t.Errorf("error does not wrap its cause: %v", err)
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	followed := make(chan struct{}, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/systemone", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/elsewhere", func(http.ResponseWriter, *http.Request) { followed <- struct{}{} })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	following := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return nil }}
	client := &systemone.Client{Endpoint: srv.URL + "/systemone", Key: "k", HTTP: following}
	_, err := client.Decide(t.Context(), oneNoul())
	wantFailure(t, err, systemone.KindUnexpected, http.StatusTemporaryRedirect)
	if len(followed) != 0 {
		t.Error("the redirect was followed")
	}
}

func TestRetriesUntilAnAnswer(t *testing.T) {
	for _, status := range []int{429, 500, 503, 529} {
		srv, client, w := start(t)
		srv.Script(systemonetest.Reply{Status: status}, systemonetest.Reply{Status: status})
		srv.SetAnswer("billing", systemone.Answer{Type: systemone.TypeNoul, Noul: 0.25})
		res, err := client.Decide(t.Context(), oneNoul())
		if err != nil {
			t.Fatalf("status %d: %v", status, err)
		}
		if res.Answers["billing"].Noul != 0.25 {
			t.Errorf("status %d: answer = %+v", status, res.Answers["billing"])
		}
		if n := len(srv.Calls()); n != 3 {
			t.Errorf("status %d: calls = %d, want 3", status, n)
		}
		if want := []time.Duration{500 * time.Millisecond, time.Second}; !slices.Equal(w.asked, want) {
			t.Errorf("status %d: waits = %v, want %v", status, w.asked, want)
		}
	}
}

func TestOverloadedAfterTheRetries(t *testing.T) {
	srv, client, w := start(t)
	srv.Script(
		systemonetest.Reply{Status: 429},
		systemonetest.Reply{Status: 529},
		systemonetest.Reply{Status: 429},
		systemonetest.Reply{Status: 529, Body: `{"detail":"Try later"}`},
		systemonetest.Reply{Status: 429},
	)
	_, err := client.Decide(t.Context(), oneNoul())
	failure := wantFailure(t, err, systemone.KindOverloaded, 529)
	if failure.Message != "Try later" {
		t.Errorf("message = %q, want the last answer's", failure.Message)
	}
	if n := len(srv.Calls()); n != 4 {
		t.Errorf("calls = %d, want 4", n)
	}
	if want := []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second}; !slices.Equal(w.asked, want) {
		t.Errorf("waits = %v, want %v", w.asked, want)
	}
}

func TestARetryEndsOnAnotherError(t *testing.T) {
	srv, client, _ := start(t)
	srv.Script(systemonetest.Reply{Status: 429}, systemonetest.Reply{Status: 422})
	_, err := client.Decide(t.Context(), oneNoul())
	wantFailure(t, err, systemone.KindRequestRejected, 422)
	if n := len(srv.Calls()); n != 2 {
		t.Errorf("calls = %d, want 2", n)
	}
}

func wantCancelled(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if failure, ok := errors.AsType[*systemone.Error](err); ok {
		t.Errorf("a cancelled call came back as %q", failure.Kind)
	}
}

func TestCancelDuringAnInjectedWait(t *testing.T) {
	srv, client, _ := start(t)
	srv.Script(systemonetest.Reply{Status: 429})
	ctx, cancel := context.WithCancel(t.Context())
	client.Wait = func(ctx context.Context, _ time.Duration) error {
		cancel()
		<-ctx.Done()
		return ctx.Err()
	}
	_, err := client.Decide(ctx, oneNoul())
	wantCancelled(t, err)
	if n := len(srv.Calls()); n != 1 {
		t.Errorf("calls = %d, want 1", n)
	}
}

func TestCancelDuringTheDefaultWait(t *testing.T) {
	srv, client, _ := start(t)
	srv.FailModel(model, systemonetest.Reply{Status: 529})
	client.Wait = nil
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := client.Decide(ctx, oneNoul())
		result <- err
	}()
	waitfor.WaitFor(t, "the first call", func() bool { return len(srv.Calls()) >= 1 })
	cancel()
	wantCancelled(t, <-result)
}

func TestCancelDuringACall(t *testing.T) {
	srv, client, _ := start(t)
	srv.Hold()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := client.Decide(ctx, oneNoul())
		result <- err
	}()
	waitfor.WaitFor(t, "the call to arrive", func() bool { return srv.InFlight() == 1 })
	cancel()
	wantCancelled(t, <-result)
}

func TestKeyStaysOutOfErrors(t *testing.T) {
	const key = systemonetest.DefaultKey
	longPrefix := strings.Repeat("x", 295)
	tests := []struct {
		name  string
		reply systemonetest.Reply
	}{
		{"in the detail", systemonetest.Reply{Status: 401, Body: `{"detail":"Bad key ` + key + `"}`}},
		{"across the clip", systemonetest.Reply{Status: 400, Body: `{"detail":"` + longPrefix + key + `"}`}},
		{"in a plain body", systemonetest.Reply{Status: 418, Body: "Bearer " + key}},
		{"in a bad answer", systemonetest.Reply{Status: 200, Body: `{"answers":"` + key + `"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, client, _ := start(t)
			srv.Script(tt.reply)
			_, err := client.Decide(t.Context(), oneNoul())
			if err == nil {
				t.Fatal("no error")
			}
			if text := err.Error(); strings.Contains(text, key) || strings.Contains(text, key[:4]+"…") {
				t.Errorf("error holds the key: %s", text)
			}
		})
	}
	t.Run("in a network error", func(t *testing.T) {
		client := &systemone.Client{Endpoint: "http://example.invalid", Key: key, HTTP: &http.Client{
			Transport: roundTrip(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("dial failed for " + key)
			}),
		}}
		_, err := client.Decide(t.Context(), oneNoul())
		failure := wantFailure(t, err, systemone.KindNetwork, 0)
		if strings.Contains(err.Error(), key) || strings.Contains(failure.Err.Error(), key) {
			t.Errorf("error holds the key: %v", err)
		}
	})
	t.Run("in an invalid header", func(t *testing.T) {
		secret := "bad\nkey-secret"
		client := &systemone.Client{Endpoint: "http://example.invalid", Key: secret}
		_, err := client.Decide(t.Context(), oneNoul())
		if err == nil || strings.Contains(err.Error(), "key-secret") {
			t.Errorf("error = %v", err)
		}
	})
}

func TestFakeScriptsOneModel(t *testing.T) {
	srv, client, _ := start(t)
	srv.ScriptModel("jev-1.13.0", systemonetest.Reply{Status: 422})
	srv.FailModel("jev-1.13.0", systemonetest.Reply{Status: 400})
	other := oneNoul()
	other.Model = "jev-1.13.0"

	if _, err := client.Decide(t.Context(), oneNoul()); err != nil {
		t.Fatalf("another model: %v", err)
	}
	_, err := client.Decide(t.Context(), other)
	wantFailure(t, err, systemone.KindRequestRejected, 422)
	for range 2 {
		_, err = client.Decide(t.Context(), other)
		wantFailure(t, err, systemone.KindRequestRejected, 400)
	}
}

func TestFakeRecordsARejectedCall(t *testing.T) {
	srv, client, _ := start(t)
	client.Key = "wrong"
	srv.Script(systemonetest.Reply{Status: 418})
	_, err := client.Decide(t.Context(), oneNoul())
	wantFailure(t, err, systemone.KindKeyRejected, 401)
	call := srv.Calls()[0]
	if call.Authorization != "Bearer wrong" || call.Model != model {
		t.Errorf("call = %+v", call)
	}
	client.Key = systemonetest.DefaultKey
	_, err = client.Decide(t.Context(), oneNoul())
	wantFailure(t, err, systemone.KindUnexpected, 418)
}

func TestFakeHoldsCalls(t *testing.T) {
	srv, client, _ := start(t)
	srv.Hold()
	const calls = 3
	results := make(chan error, calls)
	for range calls {
		go func() {
			_, err := client.Decide(t.Context(), oneNoul())
			results <- err
		}()
	}
	waitfor.WaitFor(t, "every call to be held", func() bool { return srv.InFlight() == calls })
	if len(results) != 0 {
		t.Fatal("a held call returned")
	}
	srv.Release()
	for range calls {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if srv.InFlight() != 0 || srv.MaxInFlight() != calls {
		t.Errorf("in flight = %d, most = %d, want 0 and %d", srv.InFlight(), srv.MaxInFlight(), calls)
	}
	if _, err := client.Decide(t.Context(), oneNoul()); err != nil {
		t.Errorf("a call after Release: %v", err)
	}
}
