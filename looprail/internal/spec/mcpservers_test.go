package spec

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const (
	msTop  = "[metadata]\nspec_version = \"1.2.6\"\nname = \"t\"\n"
	msStep = "\n[[step.find]]\nkind = \"mcp\"\ndescription = \"Finds.\"\nserver = \"tracker\"\ntool = \"search\"\n"
	msAuth = "\n[mcp-servers.tracker]\nurl = \"https://mcp.example.com/mcp\"\nauth = {\n  type = \"oauth\",\n  scopes = [\"issues:read\"],\n}\n"
)

// msServer is the tracker server with the fields of body.
func msServer(body string) string {
	return "\n[mcp-servers.tracker]\n" + body + "\n"
}

func TestMCPServerRules(t *testing.T) {
	for _, tt := range []struct {
		name, text  string
		rule, field string
		msg         string
	}{
		{name: "a server with auth", text: msTop + msStep + msAuth},
		{name: "a server with no auth and a header", text: msTop + msStep + msServer("url = \"https://x.example.com/mcp\"\nheaders = { Authorization = \"Bearer {{ env.T }}\" }")},
		{name: "a pre-registered client", text: msTop + msStep + msServer("url = \"{{ env.U }}\"\nauth = { type = \"oauth\", client = { id = \"{{ env.ID }}\", secret = \"{{ env.S }}\", issuer = \"https://login.example.com\" } }")},
		{name: "an address from a derived input", text: msTop + "\n[inputs.static]\nteam = { description = \"T.\", schema = { type = \"string\" } }\n\n[inputs.derived]\nu = \"https://{{ inputs.team }}.example.com/mcp\"\n" + msStep + msServer("url = \"{{ inputs.u }}\"\nauth = { type = \"oauth\" }")},

		{name: "mcp-server none", text: msTop + "\n[[step.find]]\nkind = \"mcp\"\ndescription = \"Finds.\"\ntool = \"search\"\n", rule: "mcp-server", field: "step.find", msg: "needs url, command or server"},
		{name: "mcp-server url and server", text: msTop + msStep + "url = \"https://x.example.com\"\n" + msAuth, rule: "mcp-server", field: "step.find", msg: "sets both url and server; set one"},
		{name: "mcp-step-server no such server", text: msTop + strings.Replace(msStep, `"tracker"`, `"other"`, 1) + "\n[[step.b]]\nkind = \"mcp\"\ndescription = \"B.\"\nserver = \"tracker\"\ntool = \"t\"\n" + msAuth, rule: "mcp-step-server", field: "step.find.server", msg: `no server is named "other"`},
		{name: "mcp-step-server headers", text: msTop + msStep + "headers = { A = \"b\" }\n" + msAuth, rule: "mcp-step-server", field: "step.find.headers", msg: "headers go on the server"},
		{name: "mcp-step-server env", text: msTop + msStep + "env = { A = \"b\" }\n" + msAuth, rule: "mcp-step-server", field: "step.find.env", msg: "env goes with command"},
		{name: "mcp-servers-name", text: msTop + strings.Replace(msStep, `"tracker"`, `"a{b"`, 1) + "\n[mcp-servers.\"a{b\"]\nurl = \"https://x.example.com\"\n", rule: "mcp-servers-name", field: `mcp-servers."a{b"`, msg: "must not be empty"},
		{name: "mcp-servers-table no url", text: msTop + msStep + msServer("auth = { type = \"oauth\" }"), rule: "mcp-servers-table", field: "mcp-servers.tracker.url", msg: "is required"},
		{name: "mcp-servers-table other key", text: msTop + msStep + msServer("url = \"https://x.example.com\"\ncommand = [\"x\"]"), rule: "mcp-servers-table", field: "mcp-servers.tracker.command", msg: `"command" is not a field of a server`},
		{name: "mcp-servers-table header no string", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nheaders = { A = 1 }"), rule: "mcp-servers-table", field: "mcp-servers.tracker.headers.A", msg: "not a string"},
		{name: "mcp-servers-refs a step", text: msTop + msStep + msServer("url = \"https://x.example.com/{{ steps.find.outputs.text }}\""), rule: "mcp-servers-refs", field: "mcp-servers.tracker.url", msg: "may only reference env and inputs"},
		{name: "mcp-servers-refs an input in the client", text: msTop + "\n[inputs.static]\nid = { description = \"I.\", schema = { type = \"string\" } }\n" + msStep + msServer("url = \"https://x.example.com\"\nauth = { type = \"oauth\", client = { id = \"{{ inputs.id }}\" } }"), rule: "mcp-servers-refs", field: "mcp-servers.tracker.auth.client.id", msg: "may only reference env"},
		{name: "mcp-servers-unused", text: msTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"A.\"\nrun = [\"true\"]\n" + msAuth, rule: "mcp-servers-unused", field: "mcp-servers.tracker", msg: `no step names the server "tracker"`},
		{name: "mcp-servers-auth type", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nauth = { type = \"basic\" }"), rule: "mcp-servers-auth", field: "mcp-servers.tracker.auth.type", msg: `is "basic"; the only type is "oauth"`},
		{name: "mcp-servers-auth no type", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nauth = { scopes = [\"a\"] }"), rule: "mcp-servers-auth", field: "mcp-servers.tracker.auth.type", msg: "is required"},
		{name: "mcp-servers-auth blank scope", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nauth = { type = \"oauth\", scopes = [\" \"] }"), rule: "mcp-servers-auth", field: "mcp-servers.tracker.auth.scopes[0]", msg: "is blank"},
		{name: "mcp-servers-auth client with no id", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nauth = { type = \"oauth\", client = { secret = \"s\" } }"), rule: "mcp-servers-auth", field: "mcp-servers.tracker.auth.client.id", msg: "is required"},
		{name: "mcp-servers-auth client other key", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nauth = { type = \"oauth\", client = { id = \"i\", name = \"n\" } }"), rule: "mcp-servers-auth", field: "mcp-servers.tracker.auth.client.name", msg: `"name" is not a field of client`},
		{name: "mcp-servers-auth http issuer", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nauth = { type = \"oauth\", client = { id = \"i\", issuer = \"http://login.example.com\" } }"), rule: "mcp-servers-auth", field: "mcp-servers.tracker.auth.client.issuer", msg: "is not an https URL"},
		{name: "mcp-servers-auth issuer with a query", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nauth = { type = \"oauth\", client = { id = \"i\", issuer = \"https://login.example.com?a=b\" } }"), rule: "mcp-servers-auth", field: "mcp-servers.tracker.auth.client.issuer", msg: "has a query"},
		{name: "mcp-servers-auth issuer with a fragment", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nauth = { type = \"oauth\", client = { id = \"i\", issuer = \"https://login.example.com#a\" } }"), rule: "mcp-servers-auth", field: "mcp-servers.tracker.auth.client.issuer", msg: "has a fragment"},
		{name: "mcp-servers-auth other key", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nauth = { type = \"oauth\", flow = \"device\" }"), rule: "mcp-servers-auth", field: "mcp-servers.tracker.auth.flow", msg: `"flow" is not a field of auth`},
		{name: "mcp-servers-auth-header", text: msTop + msStep + msServer("url = \"https://x.example.com\"\nheaders = { authorization = \"Bearer x\" }\nauth = { type = \"oauth\" }"), rule: "mcp-servers-auth-header", field: "mcp-servers.tracker.headers.authorization", msg: "drop the header"},
		{name: "env-ref-place in a shell step", text: msTop + msStep + msAuth + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"B.\"\nrun = [\"echo {{ env.A }}\"]\n", rule: "env-ref-place", field: "step.b.run[0]", msg: "or a server's url, headers or client"},
		{name: "spec-since", text: strings.Replace(msTop, "1.2.6", "1.2.5", 1) + msStep + msAuth, rule: "spec-since", field: "mcp-servers", msg: "1.2.6"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := loadAgents(t, tt.text, map[string]string{})
			if tt.rule == "" {
				if err != nil {
					t.Fatalf("should load, but: %v", err)
				}
				return
			}
			var errs Errors
			if !errors.As(err, &errs) {
				t.Fatalf("should fail with %s, but: %v", tt.rule, err)
			}
			for _, e := range errs {
				if e.Rule != tt.rule {
					t.Errorf("breaks %s, want only %s: %v", e.Rule, tt.rule, errs)
				}
			}
			if !slices.ContainsFunc(errs, func(e FieldError) bool { return e.Field == tt.field && strings.Contains(e.Msg, tt.msg) }) {
				t.Errorf("no error on %s with %q: %v", tt.field, tt.msg, errs)
			}
		})
	}
}

func TestAStepThatNamesAServerTakesItsVariables(t *testing.T) {
	f, err := Parse([]byte(msTop+msStep+"arguments = { q = \"{{ env.Q }}\" }\n"+msServer("url = \"{{ env.U }}\"\nheaders = { X = \"{{ env.H }}\" }\nauth = { type = \"oauth\", client = { id = \"{{ env.ID }}\", secret = \"{{ env.S }}\" } }")), Source{})
	if err != nil {
		t.Fatal(err)
	}
	s := f.Step("find")
	if s.MCPServer == nil || s.MCPServer.Name != "tracker" {
		t.Fatalf("server: %+v", s.MCPServer)
	}
	if want := []string{"H", "ID", "Q", "S", "U"}; !slices.Equal(s.EnvRefs, want) {
		t.Errorf("env refs %v, want %v", s.EnvRefs, want)
	}
	if got := f.AuthServers(); len(got) != 1 || got[0].Name != "tracker" {
		t.Errorf("auth servers %v", got)
	}
}
