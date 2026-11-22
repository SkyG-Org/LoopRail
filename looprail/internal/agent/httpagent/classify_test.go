package httpagent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openai/openai-go"
)

// refusing answers every request with status and body.
func refusing(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

const goPlan = "You're on the Go plan, which has no API access. Upgrade to GOAT or higher to use the API."

// TestAnAPIErrorIsReadable: a refused request names the provider, the
// status, the provider's message and its code, never openai-go's dump of
// the request, and a rate or plan limit is Limited.
func TestAnAPIErrorIsReadable(t *testing.T) {
	for _, tc := range []struct {
		name, provider string
		status         int
		body, want     string
		limited        bool
	}{
		{
			name: "commandcode 403 upgrade_required", provider: "commandcode", status: http.StatusForbidden,
			body:    `{"error":{"message":"` + goPlan + `","type":"permission_error","code":"upgrade_required","param":null}}`,
			want:    "commandcode refused the request: Forbidden: " + goPlan + " (upgrade_required)",
			limited: true,
		},
		{
			name: "commandcode 403 content_policy_refused", provider: "commandcode", status: http.StatusForbidden,
			body: `{"error":{"message":"The upstream provider refused the content.","type":"permission_error","code":"content_policy_refused"}}`,
			want: "commandcode answered 403 Forbidden: The upstream provider refused the content. (content_policy_refused)",
		},
		{
			name: "commandcode 429 rate_limit_error", provider: "commandcode", status: http.StatusTooManyRequests,
			body:    `{"error":{"message":"Rate limit exceeded, slow down.","type":"rate_limit_error"}}`,
			want:    "commandcode refused the request: Too Many Requests: Rate limit exceeded, slow down. (rate_limit_error)",
			limited: true,
		},
		{
			name: "commandcode 429 daily cap", provider: "commandcode", status: http.StatusTooManyRequests,
			body:    `{"error":{"message":"Daily request limit reached for free models: 1000 requests per day.","type":"rate_limit_error"}}`,
			want:    "commandcode refused the request: Too Many Requests: Daily request limit reached for free models: 1000 requests per day. (rate_limit_error)",
			limited: true,
		},
		{
			name: "commandcode 422 cmd_zdr_no_providers", provider: "commandcode", status: http.StatusUnprocessableEntity,
			body: `{"error":{"message":"No zero data retention provider serves this model.","type":"invalid_request_error","code":"cmd_zdr_no_providers"}}`,
			want: "commandcode answered 422 Unprocessable Entity: No zero data retention provider serves this model. (cmd_zdr_no_providers)",
		},
		{
			name: "openrouter 429", provider: "openrouter", status: http.StatusTooManyRequests,
			body:    `{"error":{"message":"Rate limit exceeded: free-models-per-min.","code":429}}`,
			want:    "openrouter refused the request: Too Many Requests: Rate limit exceeded: free-models-per-min. (429)",
			limited: true,
		},
		{
			name: "openai 403 with no code", provider: "openai", status: http.StatusForbidden,
			body: `{"error":{"message":"Country, region, or territory not supported","type":"request_forbidden"}}`,
			want: "openai answered 403 Forbidden: Country, region, or territory not supported (request_forbidden)",
		},
		{
			name: "a body with no error message", provider: "openai-compatible", status: http.StatusBadGateway,
			body: "<html>\n  bad   gateway\n</html>",
			want: "openai-compatible answered 502 Bad Gateway: <html> bad gateway </html>",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := refusing(t, tc.status, tc.body)
			s := start(t, Spec{Provider: tc.provider, Model: "m", Endpoint: srv.URL + "/v1", AuthEnv: "KEY", Getenv: env(map[string]string{"KEY": "sk"})})
			_, err := s.Prompt(context.Background(), prompt)
			apiErr, ok := errors.AsType[*APIError](err)
			if !ok {
				t.Fatalf("err %v, want an APIError", err)
			}
			if got := apiErr.Error(); got != tc.want {
				t.Errorf("error\n%s\nwant\n%s", got, tc.want)
			}
			if apiErr.Limited != tc.limited {
				t.Errorf("Limited %v, want %v", apiErr.Limited, tc.limited)
			}
			if strings.Contains(err.Error(), "POST") || strings.Contains(err.Error(), srv.URL) {
				t.Errorf("the error dumps the request: %v", err)
			}
			if status, ok := errors.AsType[*openai.Error](err); !ok || status.StatusCode != tc.status {
				t.Errorf("err %v does not wrap the %d openai.Error", err, tc.status)
			}
		})
	}
}

func TestALongBodyIsCut(t *testing.T) {
	srv := refusing(t, http.StatusBadGateway, strings.Repeat("x", 2*maxBody))
	s := start(t, Spec{Provider: "ollama", Model: "m", Endpoint: srv.URL + "/v1", Getenv: noEnv(t)})
	_, err := s.Prompt(context.Background(), prompt)
	if want := "ollama answered 502 Bad Gateway: " + strings.Repeat("x", maxBody) + "…"; !strings.HasSuffix(err.Error(), want) {
		t.Errorf("err %v, want it to end with %q", err, want)
	}
}

func TestCheckModelShowsAReadableRefusal(t *testing.T) {
	srv := refusing(t, http.StatusForbidden, `{"error":{"message":"`+goPlan+`","code":"upgrade_required"}}`)
	err := CheckModel(context.Background(), Spec{Provider: "commandcode", Model: "m", Endpoint: srv.URL + "/v1", Getenv: env(map[string]string{"COMMAND_CODE_API_KEY": "sk"})})
	if want := "listing the models: commandcode refused the request: Forbidden: " + goPlan + " (upgrade_required)"; err == nil || err.Error() != want {
		t.Errorf("err %v, want %q", err, want)
	}
}
