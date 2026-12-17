package mcpauth

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/oauth2"

	"github.com/SkyG-Org/Looprail/looprail/internal/redact"
)

// maxSaid is the most of a failure the form and the events show.
const maxSaid = 300

// errorCodes are the error codes of RFC 6749 an authorization server
// answers with, which a failure names. It names no other text the server
// sent, which may hold anything.
var errorCodes = []string{
	"invalid_request", "invalid_client", "invalid_grant", "unauthorized_client", "unsupported_grant_type",
	"invalid_scope", "access_denied", "unsupported_response_type", "server_error", "temporarily_unavailable",
}

// say is err as the form, the events and the logs may show it: what a
// token endpoint answered cut to its status and error code, e's secrets
// hidden, text that looks like a secret too, and no longer than maxSaid.
func (s *Session) say(e *entry, err error) string {
	msg := err.Error()
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		msg = strings.Replace(msg, re.Error(), answered(re), 1)
	}
	msg = redact.Text(msg, s.hiding(e).Replace)
	if len(msg) <= maxSaid {
		return msg
	}
	cut := maxSaid
	for cut > 0 && !utf8.RuneStart(msg[cut]) {
		cut--
	}
	return msg[:cut] + "…"
}

// answered is what a token endpoint answered, as a failure names it.
func answered(re *oauth2.RetrieveError) string {
	msg := "the token endpoint answered"
	if re.Response != nil {
		msg += " " + re.Response.Status
	}
	if slices.Contains(errorCodes, re.ErrorCode) {
		msg += " " + re.ErrorCode
	}
	return msg
}

// hiddenError is an error whose text say made.
type hiddenError struct {
	msg string
	err error
}

func (h *hiddenError) Error() string { return h.msg }
func (h *hiddenError) Unwrap() error { return h.err }

// hidden is err with the text say makes of it.
func (s *Session) hidden(e *entry, err error) error {
	return &hiddenError{msg: s.say(e, err), err: err}
}

// hiding hides e's secrets: the values of the variables its server takes,
// as [env.NAME], and its client's secret and the tokens it held, as
// Secrets labels them, each in every form redact.Exact hides.
func (s *Session) hiding(e *entry) *strings.Replacer {
	r, _ := redact.Exact(e.server.Secrets, s.Secrets(e.names[0]))
	return r
}
