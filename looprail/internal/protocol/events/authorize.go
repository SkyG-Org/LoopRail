package events

import (
	"errors"
	"slices"
	"strings"
)

// Authorize is the authorize event (LRP-0046): the servers with auth of a
// looprail file a person signs in to before its steps start, or the one
// whose grant stopped working while a step called it, with where each
// stands and the link to open.
type Authorize struct {
	Event string `json:"event"`
	ID    string `json:"id"`
	// File is the looprail file the servers are of.
	File string `json:"file,omitempty"`
	// Step is the looprail step a nested file runs under, as checks[1], or
	// the mcp step whose grant stopped working; empty for the run's own
	// file before its steps.
	Step    string            `json:"step,omitempty"`
	Servers []AuthorizeServer `json:"servers"`
	// Redirect is the address on this machine the browser comes back to.
	Redirect string `json:"redirect"`
}

// AuthorizeServer is one server, or servers with one url and client, of
// the authorize event.
type AuthorizeServer struct {
	// Name names the server as the file does, or the servers that share
	// the url and client, joined by commas.
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	Issuer string   `json:"issuer,omitempty"`
	Scopes []string `json:"scopes,omitempty"`
	State  string   `json:"state"`
	// Link is the address to open in a browser to sign in, while State is
	// open.
	Link  string `json:"link,omitempty"`
	Error string `json:"error,omitempty"`
}

// The states of a server of the authorize event.
const (
	// AuthorizePending is a server whose sign-in comes after the one open.
	AuthorizePending = "pending"
	// AuthorizeWaiting is a server another looprail process signs in to,
	// or holds the redirect address for: this run waits for it.
	AuthorizeWaiting = "waiting"
	// AuthorizeOpen is the server being signed in to: its link is out.
	AuthorizeOpen = "open"
	// AuthorizeFailed is a server whose sign-in failed; a retry makes a
	// new link.
	AuthorizeFailed = "failed"
	// AuthorizeSignedIn is a server with a grant that covers its scopes.
	AuthorizeSignedIn = "signed-in"
)

// The actions of an authorize reply.
const (
	// AuthorizeRetry signs in again, with a new link, to the server whose
	// link is out or whose sign-in failed.
	AuthorizeRetry = "retry"
	// AuthorizeCancel ends the run, or fails the step, with no sign-in.
	AuthorizeCancel = "cancel"
	// AuthorizePaste hands over the address the browser ended on.
	AuthorizePaste = "paste"
)

// AuthorizeActions are the actions an authorize reply may take.
var AuthorizeActions = []string{AuthorizeRetry, AuthorizeCancel, AuthorizePaste}

// ErrAuthorizeDeclined is the error of an authorize event a person
// cancelled.
var ErrAuthorizeDeclined = errors.New("cancelled at the sign-in, before any step ran")

// AuthorizeReply is the authorize reply: a person's answer to the authorize
// event.
type AuthorizeReply struct {
	ReplyMeta
	Authorize *AuthorizeChoice `json:"authorize"`
}

// AuthorizeChoice is what an authorize reply holds.
type AuthorizeChoice struct {
	// Form is the id of the authorize event it answers.
	Form   string `json:"form"`
	Action string `json:"action"`
	// URL is the address the browser ended on, with a paste.
	URL string `json:"url,omitempty"`
}

// AuthorizeRefusal is what is wrong with an authorize reply, naming the
// field of it that is wrong.
type AuthorizeRefusal struct {
	// Field is authorize.action or authorize.url.
	Field  string
	Reason string
}

func (r *AuthorizeRefusal) Error() string { return r.Field + ": " + r.Reason }

// Check says what is wrong with c as the answer to an authorize form, the
// rule every front end applies: its action is one of AuthorizeActions, and
// a paste carries the address the browser ended on. It trims the address,
// and drops it from any other action, so that only a paste delivers one.
func (c *AuthorizeChoice) Check() *AuthorizeRefusal {
	if !slices.Contains(AuthorizeActions, c.Action) {
		return &AuthorizeRefusal{Field: "authorize.action", Reason: "action is " + strings.Join(AuthorizeActions, ", ")}
	}
	c.URL = strings.TrimSpace(c.URL)
	if c.Action != AuthorizePaste {
		c.URL = ""
		return nil
	}
	if c.URL == "" {
		return &AuthorizeRefusal{Field: "authorize.url", Reason: "paste the whole address the browser ended on"}
	}
	return nil
}

func init() {
	register(entry{
		order: 36, name: "authorize", direction: DirEvent,
		summary: "Before a file's steps start, when a server with auth one of them names has no grant that covers its scopes, and when a grant stops working mid-run.",
		details: []string{
			"Nothing of the file runs until every server is signed in. Each change of a server's state sends the event again with the same id, and the event that ends it is closed, with that id.",
			"The browser comes back to redirect, on this machine, where looprail takes the answer itself.",
			"Elsewhere, an authorize reply with paste hands over the address the browser ended on. It goes to redirect, and never into replies.jsonl.",
			"A run nobody watches, with --unattended or --detach, never sends it: the run, or the looprail step, fails naming each server.",
		},
		example: Authorize{Event: "authorize", ID: "authorize-1", File: "triage.toml", Redirect: "http://127.0.0.1:33418/callback",
			Servers: []AuthorizeServer{
				{Name: "tracker", URL: "https://mcp.example.com/mcp", Issuer: "https://login.example.com", Scopes: []string{"issues:read"}, State: AuthorizeOpen, Link: "https://login.example.com/authorize?client_id=c1&state=s1"},
				{Name: "notes", URL: "https://notes.example.com/mcp", State: AuthorizePending},
			},
		},
		fields: map[string]Doc{
			"event":          {Type: "string", What: "Always authorize."},
			"id":             {Type: "string", What: "The form's id, which a reply names in form and the closed event that ends it carries."},
			"file":           {Type: "string", What: "The looprail file whose servers these are."},
			"step":           {Type: "string", What: "The looprail step a nested file runs under, as checks[1], or the mcp step whose grant stopped working. Absent for the run's own file before its steps."},
			"redirect":       {Type: "string", What: "The address on this machine the browser comes back to."},
			"servers":        {Type: "array", What: "One entry per server to sign in to, or per servers that share a url and client."},
			"servers.name":   {Type: "string", What: "The server's name in the file, or the names of the servers that share it, joined by commas."},
			"servers.url":    {Type: "string", What: "The server's address."},
			"servers.issuer": {Type: "string", What: "The server's authorization server, once looprail found it."},
			"servers.scopes": {Type: "array of string", What: "The scopes asked for. Absent, those the server asks for."},
			"servers.state":  {Type: "string", What: "Where the server stands: pending, waiting (another looprail process signs in), open (its link is out), failed or signed-in."},
			"servers.link":   {Type: "string", What: "The address to open in a browser to sign in, while state is open."},
			"servers.error":  {Type: "string", What: "Why the sign-in failed, while state is failed, or what the run waits for, while it is waiting."},
		},
	})
	register(entry{
		order: 25, name: "authorize", direction: DirReply, key: "authorize",
		summary: "Answers an authorize event: hands over the address the browser ended on, signs in again with a new link, or cancels.",
		details: []string{
			"paste hands url to the run's redirect address, as the browser would have. It goes to redirect, and never into replies.jsonl.",
			"A paste with no url is refused on authorize.url.",
			"retry signs in again, with a new link, to the server whose state is open or failed; the link that was out no longer ends the sign-in. cancel ends the run before any step, or fails the step that asked.",
			"A reply whose form is no open authorize event gets not waiting.",
		},
		example: AuthorizeReply{Authorize: &AuthorizeChoice{Form: "authorize-1", Action: AuthorizePaste, URL: "http://127.0.0.1:33418/callback?code=c2&state=s1"}},
		fields: map[string]Doc{
			"authorize":        {Type: "object", What: "The answer."},
			"authorize.form":   {Type: "string", What: "The id of the authorize event it answers."},
			"authorize.action": {Type: "string", What: "paste, retry or cancel."},
			"authorize.url":    {Type: "string", What: "The address the browser ended on. Required with paste."},
		},
	})
}

// Acting is the server of the form a person acts on, and its index: the
// one whose link is out, or that failed or waits, else the first not
// signed in; -1 when every server is signed in.
func (a *Authorize) Acting() (AuthorizeServer, int) {
	for i, s := range a.Servers {
		switch s.State {
		case AuthorizeOpen, AuthorizeFailed, AuthorizeWaiting:
			return s, i
		}
	}
	for i, s := range a.Servers {
		if s.State != AuthorizeSignedIn {
			return s, i
		}
	}
	return AuthorizeServer{}, -1
}
