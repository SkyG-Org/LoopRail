package mcpserver

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

const (
	// telemetryEvery is how often a session records what it did while it
	// runs.
	telemetryEvery = 10 * time.Minute
	maxClientName  = 40
	// aliasKey is the one key every looprail's own tool counts under, so
	// no looprail's name is ever recorded.
	aliasKey      = AliasPrefix + "<file>"
	unknownKey    = "unknown"
	guidePage     = "guide"
	migrationPage = "migration"
	cliPage       = "cli"
)

// usage counts what one MCP session does, for its mcp events. Agents poll
// get_looprail_status constantly, so nothing is recorded per call: the
// counts are recorded when the session ends and on a timer while it runs.
type usage struct {
	aliases *aliases
	ticked  func()
	stop    chan struct{}
	done    chan struct{}
	ended   sync.Once

	mu     sync.Mutex
	client string
	calls  map[string]int
	errors map[string]int
	pages  map[string]int
	// erred holds every tool that failed in the session, and newErrs those
	// that failed for the first time since the last record.
	erred   map[string]bool
	newErrs []string
	// pending holds the tool calls not answered yet.
	pending map[jsonrpc.ID]pendingCall
}

type pendingCall struct {
	name string
	page string
	ui   bool
}

// newUsage starts counting a session, recording every interval until end.
// ticked, when not nil, is called after each interval's record.
func newUsage(a *aliases, every time.Duration, ticked func()) *usage {
	if every <= 0 {
		every = telemetryEvery
	}
	u := &usage{
		aliases: a,
		ticked:  ticked,
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
		erred:   map[string]bool{},
		pending: map[jsonrpc.ID]pendingCall{},
	}
	u.clear()
	go u.tick(every)
	return u
}

func (u *usage) clear() {
	u.calls, u.errors, u.pages, u.newErrs = map[string]int{}, map[string]int{}, map[string]int{}, nil
}

func (u *usage) tick(every time.Duration) {
	defer close(u.done)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-u.stop:
			return
		case <-t.C:
			if u.record() {
				telemetry.Flush()
			}
			if u.ticked != nil {
				u.ticked()
			}
		}
	}
}

// end stops the timer and records what is left. It runs once.
func (u *usage) end() {
	u.ended.Do(func() {
		close(u.stop)
		<-u.done
		u.record()
	})
}

// record records the counts since the last record, and resets them. It
// records nothing for an interval with no calls.
func (u *usage) record() bool {
	u.mu.Lock()
	ev := telemetry.MCPEvent{Client: u.client, Calls: u.calls, Errors: u.errors, Pages: u.pages}
	errs := u.newErrs
	u.clear()
	u.mu.Unlock()
	if len(ev.Calls)+len(ev.Errors)+len(ev.Pages) == 0 {
		return false
	}
	telemetry.Record(ev)
	for _, key := range errs {
		telemetry.Record(telemetry.ErrorEvent{Class: telemetry.ClassMCPToolError, Where: key})
	}
	return true
}

// named notes the client's name.
func (u *usage) named(name string) {
	if key := clientKey(name); key != "" {
		u.mu.Lock()
		u.client = key
		u.mu.Unlock()
	}
}

// clientKey is the client's name as recorded: lower-cased, at most 40
// characters, each one outside [a-z0-9._-] replaced, since it is the one
// name looprail does not define.
func clientKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if b.Len() >= maxClientName {
			break
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// request notes a call: a tool call, and the page it reads, wait for its
// answer to be counted, so a record between the two never splits one call
// across two events. A resource read is counted at once. ui says whether
// the App UI layer is on, which makes its events tool one of the server's.
func (u *usage) request(req *jsonrpc.Request, ui bool) {
	switch req.Method {
	case "tools/call":
		name := toolOf(req.Params)
		u.mu.Lock()
		u.pending[req.ID] = pendingCall{name: name, page: toolPage(name, req.Params), ui: ui}
		u.mu.Unlock()
	case "resources/read":
		if page := resourcePage(uriOf(req.Params)); page != "" {
			u.mu.Lock()
			u.pages[page]++
			u.mu.Unlock()
		}
	}
}

// answered counts the tool call resp answers, and whether it failed. The
// tool's key is found only now, once a call to a looprail's own tool has
// made the server look at the looprail folders.
func (u *usage) answered(resp *jsonrpc.Response) {
	u.mu.Lock()
	call, ok := u.pending[resp.ID]
	delete(u.pending, resp.ID)
	u.mu.Unlock()
	if !ok {
		return
	}
	key := u.toolKey(call)
	failed := resp.Error != nil || isErrorResult(resp.Result)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls[key]++
	if call.page != "" {
		u.pages[call.page]++
	}
	if !failed {
		return
	}
	u.errors[key]++
	if !u.erred[key] {
		u.erred[key] = true
		u.newErrs = append(u.newErrs, key)
	}
}

// cancelled counts a call the client cancelled, which gets no answer, as
// one that did not fail.
func (u *usage) cancelled(id jsonrpc.ID) {
	u.answered(&jsonrpc.Response{ID: id})
}

// toolKey is the name a call counts under: a built-in tool's own name, the
// one alias key for every looprail's own tool, and unknown for a tool the
// server does not have.
func (u *usage) toolKey(c pendingCall) string {
	switch {
	case slices.Contains(toolNames, c.name), c.ui && c.name == EventsTool:
		return c.name
	case strings.HasPrefix(c.name, AliasPrefix) && u.aliases.has(c.name):
		return aliasKey
	}
	return unknownKey
}

func isErrorResult(raw json.RawMessage) bool {
	if !bytes.Contains(raw, []byte(`"isError"`)) {
		return false
	}
	var res struct {
		IsError bool `json:"isError"`
	}
	return json.Unmarshal(raw, &res) == nil && res.IsError
}

// toolPage is the page a call of the tool name reads, empty for a tool that
// reads none.
func toolPage(name string, params json.RawMessage) string {
	switch name {
	case "get_looprail_file_spec":
		var p struct {
			Arguments struct {
				Page string `json:"page"`
			} `json:"arguments"`
		}
		if json.Unmarshal(params, &p) != nil {
			return unknownKey
		}
		page := specdoc.PageName(cmp.Or(p.Arguments.Page, specdoc.IndexName))
		if slices.Contains(specPages().names, page) {
			return page
		}
		return unknownKey
	case "get_looprail_guide":
		return guidePage
	case "get_looprail_migration":
		return migrationPage
	case "get_looprail_cli":
		return cliPage
	}
	return ""
}

// resourcePage is the page a read of uri reads: empty for a resource that
// is not looprail's, and unknown for a looprail resource the server does
// not have.
func resourcePage(uri string) string {
	switch uri {
	case GuideURI:
		return guidePage
	case CLIURI:
		return cliPage
	}
	if page, ok := specPages().uris[uri]; ok {
		return page
	}
	if strings.HasPrefix(uri, "looprail://") {
		return unknownKey
	}
	return ""
}

type pageSet struct {
	names []string
	uris  map[string]string
}

// specPages is the spec's pages, by name and by resource.
var specPages = sync.OnceValue(func() pageSet {
	s := pageSet{uris: map[string]string{}}
	for _, p := range lrinfo.SpecPages() {
		s.names = append(s.names, p.Name)
		s.uris[SpecPageURI(p.Name)] = p.Name
	}
	return s
})
