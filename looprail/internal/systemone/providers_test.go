package systemone_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
	"github.com/SkyG-Org/Looprail/looprail/internal/systemone/systemonetest"
)

// The trio of the fixtures in testdata/requests: one question of each type.
var trio = map[string]systemone.Question{
	"is_urgent": {Type: systemone.TypeNoul, Instructions: "Does the customer need an answer today?"},
	"dept": {
		Type:         systemone.TypeChoice,
		Instructions: "Which department should take the ticket?",
		Choices:      map[string]string{"billing": "charges and payments", "shipping": "delivery"},
	},
	"anger": {Type: systemone.TypeScore, Instructions: "How angry is the customer?", Levels: []string{"Calm", "Frustrated", "Very angry"}},
}

const trioState = "I was charged twice for one order and nobody answers my emails. Fix it today."

// jevAnswers are what testdata/answers holds for every System One provider.
var jevAnswers = map[string]systemone.Answer{
	"is_urgent": {Type: systemone.TypeNoul, Noul: 0.96},
	"dept":      {Type: systemone.TypeChoice, Choice: "billing", Confidence: 1, Probabilities: map[string]float64{"billing": 1, "shipping": 0}},
	"anger": {
		Type: systemone.TypeScore, Score: 1.05, Confidence: 0.92,
		Legend:        map[string]any{"0": "Calm", "1": "Frustrated", "2": "Very angry"},
		Probabilities: map[string]float64{"0": 0, "1": 0.95, "2": 0.05},
	},
}

type preset struct {
	provider string
	model    string
	answered string
	answers  map[string]systemone.Answer
	usage    systemone.Usage
}

var presets = []preset{
	{"typesafe", "jev-1.14.0", "jev-1.14.0", jevAnswers, systemone.Usage{InputTokens: 393, OutputTokens: 71}},
	{"commandcode", "typesafe/jev-1.14.0", "typesafe/jev-1.14.0", jevAnswers, systemone.Usage{InputTokens: 393, OutputTokens: 71}},
	{"opencode", "jev-1.14", "jev-1.14", jevAnswers, systemone.Usage{InputTokens: 393, OutputTokens: 71}},
	{"openrouter", "typesafe/jev-1.14", "typesafe/jev-1.14-20261014", jevAnswers, systemone.Usage{InputTokens: 393, OutputTokens: 71}},
	{"openai", "gpt-6-luna", "gpt-6-luna", map[string]systemone.Answer{
		"is_urgent": {Type: systemone.TypeNoul, Noul: 1},
		"dept":      {Type: systemone.TypeChoice, Choice: "billing", Confidence: 1, Probabilities: map[string]float64{"billing": 1, "shipping": 0}},
		"anger":     {Type: systemone.TypeScore, Score: 1.07, Confidence: 0.87, Probabilities: map[string]float64{"0": 0.01, "1": 0.91, "2": 0.08}},
	}, systemone.Usage{InputTokens: 396}},
	// google is built from Google's docs; no live call has checked it.
	{"google", "gemini-decision-1", "gemini-decision-1", map[string]systemone.Answer{
		"is_urgent": {Type: systemone.TypeNoul, Noul: 0.9731842},
		"dept":      {Type: systemone.TypeChoice, Choice: "billing", Confidence: 0.9884213, Probabilities: map[string]float64{"billing": 0.9884213, "shipping": 0.0115787}},
		"anger":     {Type: systemone.TypeScore, Score: 1.0834117, Confidence: 0.8412305, Probabilities: map[string]float64{"0": 0.0213411, "1": 0.8740061, "2": 0.1046528}},
	}, systemone.Usage{InputTokens: 401}},
}

func fixture(t *testing.T, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(append([]string{"testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// presetServer starts a fake that speaks the preset's format on the path of
// its endpoint, and a client of the preset aimed at it.
func presetServer(t *testing.T, provider string) (*systemonetest.Server, *systemone.Client) {
	t.Helper()
	b, ok := systemone.Lookup(provider)
	if !ok {
		t.Fatalf("no %s preset", provider)
	}
	u, err := url.Parse(b.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	srv := systemonetest.New(t, systemonetest.Options{Format: b.Format, Path: u.Path, AuthHeader: b.AuthHeader})
	client := &systemone.Client{Endpoint: srv.URL, Format: b.Format, AuthHeader: b.AuthHeader, Key: systemonetest.DefaultKey, Wait: noWait}
	return srv, client
}

func noWait(context.Context, time.Duration) error { return nil }

func wantRequest(t *testing.T, got []byte, format systemone.Format, model string) {
	t.Helper()
	var want map[string]any
	if err := json.Unmarshal([]byte(fixture(t, "requests", string(format)+".json")), &want); err != nil {
		t.Fatal(err)
	}
	want["model"] = model
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, got, string(data))
}

func TestPresetsDecodeTheirAnswers(t *testing.T) {
	for _, p := range presets {
		t.Run(p.provider, func(t *testing.T) {
			srv, client := presetServer(t, p.provider)
			srv.Script(systemonetest.Reply{Status: http.StatusOK, Body: fixture(t, "answers", p.provider+".json")})
			res, err := client.Decide(t.Context(), systemone.Request{Model: p.model, State: trioState, Questions: trio})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(res.Answers, p.answers) {
				t.Errorf("answers = %+v, want %+v", res.Answers, p.answers)
			}
			if res.Model != p.answered || res.Usage != p.usage {
				t.Errorf("model = %q, usage = %+v, want %q and %+v", res.Model, res.Usage, p.answered, p.usage)
			}
			wantRequest(t, srv.Calls()[0].Body, client.Format, p.model)
		})
	}
}

func TestPresetsAnswerFromTheFake(t *testing.T) {
	for _, p := range presets {
		t.Run(p.provider, func(t *testing.T) {
			_, client := presetServer(t, p.provider)
			res, err := client.Decide(t.Context(), systemone.Request{Model: p.model, State: trioState, Questions: trio})
			if err != nil {
				t.Fatal(err)
			}
			for name, q := range trio {
				if a := res.Answers[name]; a.Type != q.Type {
					t.Errorf("%s answered %+v", name, a)
				}
			}
			if res.Answers["dept"].Probabilities == nil || res.Answers["anger"].Probabilities == nil {
				t.Errorf("answers = %+v, want probabilities", res.Answers)
			}
		})
	}
}

func TestOpenRouterAlphaRoute(t *testing.T) {
	b, _ := systemone.Lookup("openrouter")
	srv := systemonetest.New(t, systemonetest.Options{Format: b.Format, Path: "/api/alpha/decisions"})
	client := &systemone.Client{Endpoint: srv.URL, Format: b.Format, Key: systemonetest.DefaultKey}
	if _, err := client.Decide(t.Context(), systemone.Request{Model: "typesafe/jev-1.14", State: trioState, Questions: trio}); err != nil {
		t.Fatal(err)
	}
	if got := srv.Calls()[0].Path; got != "/api/alpha/decisions" {
		t.Errorf("path = %q", got)
	}
}

func TestJSONState(t *testing.T) {
	state := map[string]any{"subject": "Duplicate charge"}
	tests := []struct {
		provider string
		want     string
	}{
		{"typesafe", `{"model":"m","state":{"subject":"Duplicate charge"},"questions":{"billing":{"type":"noul","instructions":"Is this about billing?"}}}`},
		{"openai", `{"model":"m","input":[{"role":"user","content":[{"type":"input_json","data":{"subject":"Duplicate charge"}}]}],` +
			`"questions":[{"type":"predicate","name":"billing","instructions":"Is this about billing?"}]}`},
		{"google", `{"model":"m","input":"{\"subject\":\"Duplicate charge\"}","questions":{"billing":{"type":"noul","instructions":"Is this about billing?"}}}`},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			srv, client := presetServer(t, tt.provider)
			_, _ = client.Decide(t.Context(), systemone.Request{Model: "m", State: state, Questions: map[string]systemone.Question{"billing": noul}})
			wantJSON(t, srv.Calls()[0].Body, tt.want)
		})
	}
}

var kinds = map[string]systemone.Kind{
	"key":        systemone.KindKeyRejected,
	"model":      systemone.KindUnknownModel,
	"overloaded": systemone.KindOverloaded,
	"request":    systemone.KindRequestRejected,
}

func TestProviderErrors(t *testing.T) {
	var cases []struct {
		Provider string          `json:"provider"`
		Name     string          `json:"name"`
		Status   int             `json:"status"`
		Kind     string          `json:"kind"`
		Body     json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal([]byte(fixture(t, "errors.json")), &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Provider+"/"+c.Name, func(t *testing.T) {
			kind, ok := kinds[c.Kind]
			if !ok {
				t.Fatalf("kind %q", c.Kind)
			}
			body := string(c.Body)
			if body == "null" {
				body = ""
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(c.Status)
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			b, _ := systemone.Lookup(c.Provider)
			client := &systemone.Client{Endpoint: srv.URL, Format: b.Format, AuthHeader: b.AuthHeader, Key: "k", Wait: noWait}
			_, err := client.Decide(t.Context(), systemone.Request{Model: "x", State: trioState, Questions: trio})
			failure := wantFailure(t, err, kind, c.Status)
			if want := kind != systemone.KindRequestRejected; failure.Failover() != want {
				t.Errorf("Failover() = %v, want %v", failure.Failover(), want)
			}
		})
	}
}

func TestRefusal(t *testing.T) {
	tests := []struct {
		provider string
		body     string
	}{
		{"openai", `{"model":"gpt-6-luna","answers":[{"type":"predicate","name":"billing","probability":0.5},` +
			`{"type":"refusal","name":"tone","refusal":"I can't help with that."}],"usage":{}}`},
		{"typesafe", `{"model":"jev-1.14.0","answers":{"billing":{"type":"noul","noul":0.5},"tone":{"type":"refusal","refusal":"I can't help with that."}}}`},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			srv, client := presetServer(t, tt.provider)
			srv.Script(systemonetest.Reply{Status: http.StatusOK, Body: tt.body})
			_, err := client.Decide(t.Context(), request(map[string]systemone.Question{"billing": noul, "tone": choice}))
			failure := wantFailure(t, err, systemone.KindRefused, http.StatusOK)
			if failure.Failover() || !strings.Contains(failure.Message, "can't help") {
				t.Errorf("failure = %+v", failure)
			}
		})
	}
}

func TestOpenAIAnswersThatDoNotFit(t *testing.T) {
	bodies := map[string]string{
		"predicate without probability": `{"answers":[{"type":"predicate","name":"billing"}]}`,
		"choice without probabilities":  `{"answers":[{"type":"choice","name":"billing","choice":"a","confidence":1}]}`,
		"wrong type":                    `{"answers":[{"type":"choice","name":"billing","choice":"a","confidence":1,"probabilities":[]}]}`,
		"no answer":                     `{"answers":[]}`,
		"answers as a map":              `{"answers":{"billing":{"type":"predicate","probability":1}}}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			srv, client := presetServer(t, "openai")
			srv.Script(systemonetest.Reply{Status: http.StatusOK, Body: body})
			_, err := client.Decide(t.Context(), oneNoul())
			wantFailure(t, err, systemone.KindUnexpected, http.StatusOK)
		})
	}
}

// Gemini's choice and score shapes are not confirmed, so an answer without
// confidence or probabilities still reads.
func TestGeminiAnswersLeniently(t *testing.T) {
	srv, client := presetServer(t, "google")
	srv.Script(systemonetest.Reply{Status: http.StatusOK, Body: `{"model":"gemini-decision-1","answers":{"tone":{"type":"choice","choice":"calm"},"billing":{"type":"noul","noul":0.4,"confidence":0.7}}}`})
	res, err := client.Decide(t.Context(), request(map[string]systemone.Question{"billing": noul, "tone": choice}))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]systemone.Answer{
		"billing": {Type: systemone.TypeNoul, Noul: 0.4},
		"tone":    {Type: systemone.TypeChoice, Choice: "calm"},
	}
	if !reflect.DeepEqual(res.Answers, want) {
		t.Errorf("answers = %+v, want %+v", res.Answers, want)
	}
}

func TestFakeSpeaksEachFormat(t *testing.T) {
	tests := []struct {
		provider string
		bad      systemone.Question
		status   int
	}{
		{"openai", systemone.Question{Type: systemone.TypeScore, Levels: []string{"only"}}, http.StatusBadRequest},
		{"google", systemone.Question{Type: "box"}, http.StatusUnprocessableEntity},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			_, client := presetServer(t, tt.provider)
			_, err := client.Decide(t.Context(), request(map[string]systemone.Question{"q": tt.bad}))
			wantFailure(t, err, systemone.KindRequestRejected, tt.status)

			req := oneNoul()
			req.Model = "jev-0"
			_, err = client.Decide(t.Context(), req)
			wantFailure(t, err, systemone.KindUnknownModel, http.StatusNotFound)

			client.Key = "wrong"
			_, err = client.Decide(t.Context(), oneNoul())
			if failure := wantFailureKind(t, err, systemone.KindKeyRejected); failure.Failover() != true {
				t.Errorf("a rejected key does not fail over")
			}
		})
	}
}

func wantFailureKind(t *testing.T, err error, kind systemone.Kind) *systemone.Error {
	t.Helper()
	failure, ok := err.(*systemone.Error)
	if !ok || failure.Kind != kind {
		t.Fatalf("error = %v, want %q", err, kind)
	}
	return failure
}
