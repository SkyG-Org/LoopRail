package events

import (
	"errors"
	"slices"
	"strings"
)

// Authorize is the authorize event (LRP-0046): the servers with auth of a
// looprail file a person signs in to before its steps start, or the one
// whose grant stopped working while a step called it, with where each
// stands and the link to open. A form of the agent harnesses a file's
// agents run on holds Harnesses instead, and Intake.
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
	// Harnesses are the agent harnesses to sign in to, on a form of
	// harnesses, whose Servers is empty.
	Harnesses []AuthorizeHarness `json:"harnesses,omitempty"`
	// Redirect is the address on this machine the browser comes back to.
	Redirect string `json:"redirect"`
	// Intake is the address on this machine that takes a paste or an input
	// for a harness, on a form of harnesses.
	Intake string `json:"intake,omitempty"`
}

// AuthorizeHarness is one agent harness of the authorize event: the
// command that starts it, and how it signs in.
type AuthorizeHarness struct {
	// Name is the harness as a person knows it: the provider, or the first
	// word of its command.
	Name    string   `json:"name"`
	Command []string `json:"command"`
	// Agents are the named agents that run on it.
	Agents []string `json:"agents,omitempty"`
	State  string   `json:"state"`
	// Methods are the ways the harness offers to sign in.
	Methods []AuthorizeMethod `json:"methods,omitempty"`
	// Method is the id of the method being signed in with.
	Method string `json:"method,omitempty"`
	// Link is the address to open in a browser, once the harness gave one.
	Link string `json:"link,omitempty"`
	// Redirect is the address on this machine the link's browser comes
	// back to, when it is one: a paste then goes to it, through Intake.
	Redirect string `json:"redirect,omitempty"`
	// Terminal is the last lines a terminal method printed.
	Terminal []string `json:"terminal,omitempty"`
	// Hint is how to sign in outside looprail.
	Hint string `json:"hint,omitempty"`
	// Skippable says the agents have another llm row to run on instead.
	Skippable bool   `json:"skippable,omitempty"`
	Error     string `json:"error,omitempty"`
}

// AuthorizeMethod is one way a harness offers to sign in.
type AuthorizeMethod struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Type is agent, where the harness signs in itself, or terminal, where
	// looprail runs its login command.
	Type string `json:"type"`
	// Args are what a terminal method runs after the first word of the
	// harness's command.
	Args []string `json:"args,omitempty"`
}

// The types of a harness's sign-in method.
const (
	MethodAgent    = "agent"
	MethodTerminal = "terminal"
)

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
	// AuthorizeChoose is a harness that offers more than one method: the
	// person picks one.
	AuthorizeChoose = "choose"
	// AuthorizeSkipped is a harness a person skipped: its agents run on
	// another llm row.
	AuthorizeSkipped = "skipped"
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
	// AuthorizeMethodPick picks the method a harness signs in with.
	AuthorizeMethodPick = "method"
	// AuthorizeInput types a line into a harness's terminal sign-in.
	AuthorizeInput = "input"
	// AuthorizeSkip skips a harness whose agents have another llm row.
	AuthorizeSkip = "skip"
)

// AuthorizeActions are the actions an authorize reply may take.
var AuthorizeActions = []string{AuthorizeRetry, AuthorizeCancel, AuthorizePaste, AuthorizeMethodPick, AuthorizeInput, AuthorizeSkip}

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
	// Method is the id of the method picked, with method.
	Method string `json:"method,omitempty"`
	// Text is the line typed, with input.
	Text string `json:"text,omitempty"`
}

// AuthorizeRefusal is what is wrong with an authorize reply, naming the
// field of it that is wrong.
type AuthorizeRefusal struct {
	// Field is authorize.action, authorize.url, authorize.method or
	// authorize.text.
	Field  string
	Reason string
}

func (r *AuthorizeRefusal) Error() string { return r.Field + ": " + r.Reason }

// Check says what is wrong with c as the answer to an authorize form, the
// rule every front end applies: its action is one of AuthorizeActions, a
// paste carries the address the browser ended on, a method the id of one
// and an input its text. It trims the address and the id, and drops each
// from any other action, so that only a paste delivers an address and only
// an input a text.
func (c *AuthorizeChoice) Check() *AuthorizeRefusal {
	if !slices.Contains(AuthorizeActions, c.Action) {
		return &AuthorizeRefusal{Field: "authorize.action", Reason: "action is " + strings.Join(AuthorizeActions, ", ")}
	}
	c.URL, c.Method = strings.TrimSpace(c.URL), strings.TrimSpace(c.Method)
	c.Text = strings.TrimRight(c.Text, "\r\n")
	if c.Action != AuthorizePaste {
		c.URL = ""
	}
	if c.Action != AuthorizeMethodPick {
		c.Method = ""
	}
	if c.Action != AuthorizeInput {
		c.Text = ""
	}
	switch {
	case c.Action == AuthorizePaste && c.URL == "":
		return &AuthorizeRefusal{Field: "authorize.url", Reason: "paste the whole address the browser ended on"}
	case c.Action == AuthorizeMethodPick && c.Method == "":
		return &AuthorizeRefusal{Field: "authorize.method", Reason: "name the id of one of the harness's methods"}
	case c.Action == AuthorizeInput && strings.TrimSpace(c.Text) == "":
		return &AuthorizeRefusal{Field: "authorize.text", Reason: "type the text the harness's sign-in asks for"}
	}
	return nil
}

// Secret says c carries what never goes into replies.jsonl: a pasted
// address or a typed text.
func (c *AuthorizeChoice) Secret() bool {
	return c.URL != "" || c.Text != ""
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
			"A form of agent harnesses holds harnesses, and servers is empty: each harness the file's agents run on that is not signed in, or the one that refused a step's start or prompt, under that step.",
			"A paste or an input for a harness goes to intake, and never into replies.jsonl.",
		},
		example: Authorize{Event: "authorize", ID: "authorize-1", File: "triage.toml", Redirect: "http://127.0.0.1:33418/callback",
			Servers: []AuthorizeServer{
				{Name: "tracker", URL: "https://mcp.example.com/mcp", Issuer: "https://login.example.com", Scopes: []string{"issues:read"}, State: AuthorizeOpen, Link: "https://login.example.com/authorize?client_id=c1&state=s1"},
				{Name: "notes", URL: "https://notes.example.com/mcp", State: AuthorizePending},
			},
		},
		fields: map[string]Doc{
			"event":                         {Type: "string", What: "Always authorize."},
			"id":                            {Type: "string", What: "The form's id, which a reply names in form and the closed event that ends it carries."},
			"file":                          {Type: "string", What: "The looprail file whose servers these are."},
			"step":                          {Type: "string", What: "The looprail step a nested file runs under, as checks[1], or the mcp step whose grant stopped working. Absent for the run's own file before its steps."},
			"redirect":                      {Type: "string", What: "The address on this machine the browser comes back to."},
			"servers":                       {Type: "array", What: "One entry per server to sign in to, or per servers that share a url and client."},
			"servers.name":                  {Type: "string", What: "The server's name in the file, or the names of the servers that share it, joined by commas."},
			"servers.url":                   {Type: "string", What: "The server's address."},
			"servers.issuer":                {Type: "string", What: "The server's authorization server, once looprail found it."},
			"servers.scopes":                {Type: "array of string", What: "The scopes asked for. Absent, those the server asks for."},
			"servers.state":                 {Type: "string", What: "Where the server stands: pending, waiting (another looprail process signs in), open (its link is out), failed or signed-in."},
			"servers.link":                  {Type: "string", What: "The address to open in a browser to sign in, while state is open."},
			"servers.error":                 {Type: "string", What: "Why the sign-in failed, while state is failed, or what the run waits for, while it is waiting."},
			"intake":                        {Type: "string", What: "On a form of harnesses, the address on this machine that takes a paste or an input, as a front end hands it over."},
			"harnesses":                     {Type: "array", What: "On a form of harnesses, one entry per agent harness to sign in to. Absent on a form of servers."},
			"harnesses.name":                {Type: "string", What: "The harness as a person knows it: the provider, or the first word of its command."},
			"harnesses.command":             {Type: "array of string", What: "The command that starts the harness."},
			"harnesses.agents":              {Type: "array of string", What: "The named agents that run on it."},
			"harnesses.state":               {Type: "string", What: "Where the harness stands: pending, waiting (another looprail process signs in to it), choose (a method is to be picked), open (its sign-in runs), failed, signed-in or skipped."},
			"harnesses.methods":             {Type: "array", What: "The ways the harness offers to sign in."},
			"harnesses.methods.id":          {Type: "string", What: "The method's id, which a reply with method names."},
			"harnesses.methods.name":        {Type: "string", What: "The method's name."},
			"harnesses.methods.description": {Type: "string", What: "What the method does, as the harness says it."},
			"harnesses.methods.type":        {Type: "string", What: "agent, where the harness signs in itself, or terminal, where looprail runs its login command."},
			"harnesses.methods.args":        {Type: "array of string", What: "What a terminal method runs after the first word of command, as a front end may run it in a terminal of its own."},
			"harnesses.method":              {Type: "string", What: "The id of the method being signed in with."},
			"harnesses.link":                {Type: "string", What: "The address to open in a browser, once the harness gave one."},
			"harnesses.redirect":            {Type: "string", What: "The address on this machine the link's browser comes back to, when it is one: paste the address the browser ended on."},
			"harnesses.terminal":            {Type: "array of string", What: "The last lines a terminal method printed. What an input typed never shows."},
			"harnesses.hint":                {Type: "string", What: "How to sign in to the harness outside looprail."},
			"harnesses.skippable":           {Type: "boolean", What: "Set when the agents have another llm row, so skip may leave this harness out."},
			"harnesses.error":               {Type: "string", What: "Why the sign-in failed, while state is failed, or what the run waits for, while it is waiting."},
		},
	})
	register(entry{
		order: 25, name: "authorize", direction: DirReply, key: "authorize",
		summary: "Answers an authorize event: hands over the address the browser ended on, signs in again, or cancels; for a harness, picks a method, types a line or skips it.",
		details: []string{
			"paste hands url to the run's redirect address, as the browser would have. It goes to redirect, and never into replies.jsonl.",
			"retry signs in again, with a new link, to the server whose state is open or failed; the link that was out no longer ends the sign-in. cancel ends the run before any step, or fails the step that asked.",
			"A reply whose form is no open authorize event gets not waiting.",
			"On a form of harnesses, method picks the method of the harness in state choose, by its id in method. input types text, one line, into its terminal sign-in.",
			"skip leaves out a skippable harness, for the agents' other llm rows. A harness's paste or input goes to intake, never into replies.jsonl, and the terminal lines hide an input.",
			"A paste with no url is refused on authorize.url, a method with no method on authorize.method, an input with no text on authorize.text.",
		},
		example: AuthorizeReply{Authorize: &AuthorizeChoice{Form: "authorize-1", Action: AuthorizePaste, URL: "http://127.0.0.1:33418/callback?code=c2&state=s1"}},
		fields: map[string]Doc{
			"authorize":        {Type: "object", What: "The answer."},
			"authorize.form":   {Type: "string", What: "The id of the authorize event it answers."},
			"authorize.action": {Type: "string", What: "paste, retry or cancel; on a form of harnesses also method, input or skip."},
			"authorize.url":    {Type: "string", What: "The address the browser ended on. Required with paste."},
			"authorize.method": {Type: "string", What: "The id of the method picked. Required with method."},
			"authorize.text":   {Type: "string", What: "The line to type into the harness's terminal sign-in. Required with input."},
		},
	})
}

// Acting is the server of the form a person acts on, and its index: the
// one whose link is out, or that failed or waits, else the first not
// signed in; -1 when every server is signed in, as on a form of
// harnesses, whose ActingHarness says.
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

// ActingHarness is the harness of the form a person acts on, and its index:
// the one whose sign-in runs, whose method is to be picked, or that failed
// or waits, else the first not settled; -1 when every harness is signed in
// or skipped, as on a form of servers.
func (a *Authorize) ActingHarness() (AuthorizeHarness, int) {
	for i, h := range a.Harnesses {
		switch h.State {
		case AuthorizeOpen, AuthorizeChoose, AuthorizeFailed, AuthorizeWaiting:
			return h, i
		}
	}
	for i, h := range a.Harnesses {
		if h.State != AuthorizeSignedIn && h.State != AuthorizeSkipped {
			return h, i
		}
	}
	return AuthorizeHarness{}, -1
}

// HarnessActions are the actions a person may take on h, the acting
// harness of a form: retry and cancel always, and the others as h's state
// and methods allow.
func HarnessActions(h AuthorizeHarness) []string {
	out := []string{}
	if h.State == AuthorizeChoose || len(h.Methods) > 1 && h.State == AuthorizeFailed {
		out = append(out, AuthorizeMethodPick)
	}
	if h.State == AuthorizeOpen && h.Redirect != "" {
		out = append(out, AuthorizePaste)
	}
	if h.State == AuthorizeOpen && h.Method != "" && h.methodType() == MethodTerminal {
		out = append(out, AuthorizeInput)
	}
	if h.Skippable {
		out = append(out, AuthorizeSkip)
	}
	return append(out, AuthorizeRetry, AuthorizeCancel)
}

// methodType is the type of the method h signs in with, empty with none.
func (h AuthorizeHarness) methodType() string {
	for _, m := range h.Methods {
		if m.ID == h.Method {
			return m.Type
		}
	}
	return ""
}
