package cli

import (
	"strings"
	"testing"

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
	if !strings.Contains(strings.Split(s, "\n")[0], "1 need login") || !strings.Contains(s, "l login") {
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
	if len(servers) != 1 || servers[0].URL != "https://issues.example.com/mcp" || servers[0].Written != "https://{{ inputs.host }}/mcp\n" {
		t.Errorf("servers %+v", servers)
	}
	if strings.Join(unknown, " ") != "each/tracker" {
		t.Errorf("unknown %q", unknown)
	}
}
