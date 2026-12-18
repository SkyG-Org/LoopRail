package cli

import (
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

const loginLooprail = `[metadata]
spec_version = "1.2.6"
name = "tracker"
description = "Finds the open issues."

[mcp-servers.tracker]
url = "https://mcp.example.com/mcp"
auth = { type = "oauth" }

[[step.find]]
kind = "mcp"
description = "Finds."
server = "tracker"
tool = "search"
`

func TestTheListMarksALooprailThatNeedsALogin(t *testing.T) {
	f := listProject(t)
	f.add(t, f.project, "tracker.toml", loginLooprail)
	res := f.listJSON(t)
	for _, l := range res.Looprails {
		switch l.Name {
		case "tracker":
			if l.Login != catalog.LoginNeeded || len(l.Servers) != 1 || l.Servers[0].Login != catalog.LoginNeeded || l.Servers[0].URL != "https://mcp.example.com/mcp" {
				t.Errorf("tracker: %+v", l)
			}
		case "team":
			if l.Login != "" || l.Servers != nil {
				t.Errorf("team names no server, and is marked %q", l.Login)
			}
		}
	}
	v := newTestListView(t, f)
	for i := range v.all {
		if v.all[i].Name == "tracker" {
			v.all[i].Login, v.all[i].Servers = catalog.LoginNeeded, []catalog.ServerLogin{{Name: "tracker", URL: "https://mcp.example.com/mcp", Login: catalog.LoginNeeded}}
		}
	}
	s := screen(v)
	if line := lineWith(s, "tracker ◆"); !strings.Contains(line, "needs login") {
		t.Errorf("the row of tracker: %q\n%s", line, s)
	}
	if !strings.Contains(strings.Split(s, "\n")[0], "◆ 1 needs a login") || !strings.Contains(s, "l login") {
		t.Errorf("the title or keys say nothing of the login:\n%s", s)
	}
	v = selectRow(t, v, "team.toml")
	v = typeKeys(v, "l")
	if v.done || !strings.Contains(v.note, "needs no login") {
		t.Errorf("l on a row with no server: done %v, note %q", v.done, v.note)
	}
	v = selectRow(t, v, "tracker.toml")
	v = typeKeys(v, "space")
	if !strings.Contains(screen(v), "! login tracker (https://mcp.example.com/mcp) needs login") {
		t.Errorf("the opened row:\n%s", screen(v))
	}
	v = typeKeys(v, "l")
	if !v.done || v.next != listLogin || v.signing.entry.Name != "tracker" {
		t.Errorf("l on tracker: done %v, next %v, signing %q", v.done, v.next, v.signing.entry.Name)
	}

	// A harness whose record says it needs a sign-in marks its looprail,
	// which l signs in to too.
	v = newTestListView(t, f)
	for i := range v.all {
		if v.all[i].Name == "team" {
			v.all[i].Login, v.all[i].Harnesses = catalog.LoginNeeded, []catalog.HarnessLogin{{Name: "claude", Command: []string{"claude-agent-acp"}, Agents: []string{"coder"}, Login: catalog.LoginNeeded}}
		}
	}
	v = selectRow(t, v, "team.toml")
	v = typeKeys(v, "space")
	if s := screen(v); !strings.Contains(lineWith(s, "team ◆"), "needs login") || !strings.Contains(s, "! login harness claude (agent coder) needs login") {
		t.Errorf("the opened row of team:\n%s", s)
	}
	v = typeKeys(v, "l")
	if !v.done || v.next != listLogin || v.signing.entry.Name != "team" {
		t.Errorf("l on team: done %v, next %v, signing %q", v.done, v.next, v.signing.entry.Name)
	}
}

// The list's sign-in resolves the servers of a looprail it runs with the
// inputs that run gets, those of the same names, and names those of one
// run once per for_each item, whose inputs only the run knows.
func TestTheListSignsInToTheServersOfTheLooprailsItRunsWithTheirInputs(t *testing.T) {
	f := newListFixture(t)
	f.add(t, f.project, "child.toml", `[metadata]
spec_version = "1.2.6"
name = "child"

[inputs.static]
host = { description = "The host.", schema = { type = "string" } }

[mcp-servers.tracker]
url = "https://{{ inputs.host }}/mcp"
auth = { type = "oauth" }

[[step.find]]
kind = "mcp"
description = "Finds."
server = "tracker"
tool = "search"
`)
	parent := f.add(t, f.project, "parent.toml", `[metadata]
spec_version = "1.2.6"
name = "parent"

[inputs.static]
host = { description = "The host.", schema = { type = "string" } }

[[step.once]]
kind = "looprail"
description = "Runs it once."
looprail = ".agents/looprails/child.toml"

[[step.plan]]
kind = "shell"
description = "Plans."
run = ["true"]

[step.plan.outputs]
items = { description = "Items.", schema = { type = "array" } }

[[step.each]]
kind = "looprail"
description = "Runs it for each item."
looprail = ".agents/looprails/child.toml"
needs = ["plan"]
for_each = "{{ steps.plan.outputs.items }}"
`)
	file, errs := catalog.LoadAll(parent, f.project)
	if errs != nil {
		t.Fatal(errs)
	}
	servers, unknown, err := listServers(file, map[string]any{"host": "issues.example.com"}, environ{})
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0].URL != "https://issues.example.com/mcp" {
		t.Errorf("servers %+v", servers)
	}
	if strings.Join(unknown, " ") != "each/tracker" {
		t.Errorf("unknown %q", unknown)
	}
}

// The list's sign-in form asks only for the inputs a server's address
// needs, through a derived input too, and a required input it does not
// need keeps nothing from signing in.
func TestTheListsSignInAsksOnlyForTheInputsTheAddressNeeds(t *testing.T) {
	f := newListFixture(t)
	path := f.add(t, f.project, "tracker.toml", `[metadata]
spec_version = "1.2.6"
name = "tracker"

[inputs.static]
host = { description = "The host.", schema = { type = "string" } }
org = { description = "The organisation.", schema = { type = "string" } }
topic = { description = "What to find.", schema = { type = "string" } }

[inputs.derived]
base = "https://{{ inputs.host }}"

[mcp-servers.tracker]
url = "{{ inputs.base }}/mcp"
headers = { X-Org = "{{ inputs.org }}" }
auth = { type = "oauth" }

[[step.find]]
kind = "mcp"
description = "Finds."
server = "tracker"
tool = "search"
`)
	e := listEntry{Listed: catalog.Listed{Name: "tracker", File: path}}
	form, err := newRunForm(e, f.project, f.home)
	if err != nil {
		t.Fatal(err)
	}
	form.signIn()
	var asked []string
	for _, fl := range form.fields {
		if fl.kind == fieldInput {
			asked = append(asked, fl.in.Name)
		}
	}
	if strings.Join(asked, " ") != "host org" {
		t.Errorf("the form asks for %q, want host and org", asked)
	}
	v := listView{out: &ui.Out{}, width: 120, form: form}
	if keys := v.keys(); strings.Contains(keys, "start") || !strings.Contains(keys, "ctrl+s sign in") {
		t.Errorf("the keys of the sign-in form: %q", keys)
	}
	form.draft.Set("host", "issues.example.com")
	form.draft.Set("org", "acme")
	if got := form.start(); got != formLogin {
		t.Fatalf("the sign-in did not start: %v, %q", got, form.note)
	}
	file, errs := catalog.LoadAll(path, f.project)
	if errs != nil {
		t.Fatal(errs)
	}
	servers, _, err := listServers(file, form.inputs(), environ{})
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0].URL != "https://issues.example.com/mcp" || servers[0].Headers.Get("X-Org") != "acme" {
		t.Errorf("servers %+v", servers)
	}
}
