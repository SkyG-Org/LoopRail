package mcpauth

import (
	"cmp"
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
// Secrets labels them.
func (s *Session) hiding(e *entry) *strings.Replacer {
	return hiding(e.server.Secrets, s.Secrets(e.names[0]))
}

// hiding hides each of values, a variable's name to its value, as
// [env.NAME], and each of labelled, a value to its label, as [label]. A
// longer value is hidden first, so one that holds another is hidden whole.
func hiding(values, labelled map[string]string) *strings.Replacer {
	shown := map[string]string{}
	for v, label := range labelled {
		shown[v] = "[" + label + "]"
	}
	for n, v := range values {
		shown[v] = "[env." + n + "]"
	}
	delete(shown, "")
	texts := make([]string, 0, len(shown))
	for v := range shown {
		texts = append(texts, v)
	}
	slices.SortFunc(texts, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b)) })
	pairs := make([]string, 0, 2*len(texts))
	for _, v := range texts {
		pairs = append(pairs, v, shown[v])
	}
	return strings.NewReplacer(pairs...)
}
