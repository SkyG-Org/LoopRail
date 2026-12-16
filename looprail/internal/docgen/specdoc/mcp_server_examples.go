package specdoc

// exServerTop is a [metadata] of the spec that brought in
// [mcp-servers.<name>] (LRP-0046), exServerStep an mcp step that names the
// server tracker, and exServer that server.
const (
	exServerTop  = "\n[metadata]\nspec_version = \"1.2.6\"\nname = \"x\"\n"
	exServerStep = "\n[[step.find]]\nkind = \"mcp\"\ndescription = \"Finds the open issues.\"\nserver = \"tracker\"\ntool = \"search\"\n"
	exServer     = "\n[mcp-servers.tracker]\nurl = \"https://mcp.example.com/mcp\"\n"
)

var mcpServerExamples = []example{
	{
		Name: "mcp-servers-shared", Section: "mcp-servers",
		Title: "A server that lets clients register themselves, shared by two steps. A person signs in once, before `find` starts.",
		TOML: `
[metadata]
name = "Triage"
description = "Finds the open issues and comments on the oldest."
spec_version = "1.2.6"

[mcp-servers.tracker]
url = "https://mcp.example.com/mcp"
auth = {
  type = "oauth",
  scopes = ["issues:read", "issues:write"],
}

[[step.find]]
kind = "mcp"
description = "Finds the open issues."
server = "tracker"
tool = "search"
arguments = {
  query = "is:open sort:created-asc"
}
outputs = {
  oldest = {
    description = "The id of the oldest open issue.",
    schema = { type = "string" }
  }
}

[[step.comment]]
kind = "mcp"
description = "Comments on the oldest issue."
needs = ["find"]
server = "tracker"
tool = "add_comment"
arguments = {
  issue = "{{ steps.find.outputs.oldest }}",
  body = "Still open: is this one planned?"
}
`,
	},
	{
		Name: "mcp-servers-client", Section: "mcp-servers",
		Title: "A server that needs a client registered ahead of time, with its address and client from the environment.",
		TOML: `
[metadata]
name = "Notes"
description = "Saves a note."
spec_version = "1.2.6"

[inputs.static]
text = {
  description = "The note to save.",
  schema = { type = "string", minLength = 1 },
}

[mcp-servers.notes]
url = "{{ env.NOTES_MCP_URL }}"
auth = {
  type = "oauth",
  client = {
    id = "{{ env.NOTES_CLIENT_ID }}",
    secret = "{{ env.NOTES_CLIENT_SECRET }}",
    issuer = "https://login.example.com",
  },
}

[[step.save]]
kind = "mcp"
description = "Saves the note."
server = "notes"
tool = "create_note"
arguments = {
  text = "{{ inputs.text }}"
}
`,
	},
	{
		Name: "mcp-servers-derived", Section: "mcp-servers",
		Title: "A server whose address differs by run, built from an input by a derived input. Each team's address is a server of its own, so each is signed in to once.",
		TOML: `
[metadata]
name = "Team Board"
description = "Lists a team's open cards."
spec_version = "1.2.6"

[inputs.static]
team = {
  description = "The team whose board is read.",
  schema = { type = "string", pattern = "^[a-z0-9-]+$" },
}

[inputs.derived]
board_url = "https://{{ inputs.team }}.example.com/mcp"

[mcp-servers.board]
url = "{{ inputs.board_url }}"
auth = {
  type = "oauth",
}

[[step.cards]]
kind = "mcp"
description = "Lists the open cards."
server = "board"
tool = "list_cards"
arguments = {
  state = "open"
}
`,
	},

	{Name: "mcp-step-server", Rule: "mcp-step-server", TOML: exServerTop + exServerStep + "headers = {\n  X = \"y\"\n}\n" + exServer, Err: "step.find.headers: headers go on the server the step names"},
	{Name: "mcp-servers-name", Rule: "mcp-servers-name", TOML: exServerTop + "\n[[step.find]]\nkind = \"mcp\"\ndescription = \"Finds.\"\nserver = \"a{b\"\ntool = \"search\"\n\n[mcp-servers.\"a{b\"]\nurl = \"https://mcp.example.com/mcp\"\n", Err: "must not be empty or hold", SchemaRejects: true},
	{Name: "mcp-servers-table", Rule: "mcp-servers-table", TOML: exServerTop + exServerStep + "\n[mcp-servers.tracker]\nauth = {\n  type = \"oauth\"\n}\n", Err: "mcp-servers.tracker.url: is required", SchemaRejects: true},
	{Name: "mcp-servers-refs", Rule: "mcp-servers-refs", TOML: exServerTop + exServerStep + "\n[mcp-servers.tracker]\nurl = \"https://mcp.example.com/{{ state.path }}\"\n\n[state]\npath = {\n  description = \"The path.\",\n  schema = { type = \"string\" }\n}\n", Err: "may only reference env and inputs"},
	{Name: "mcp-servers-unused", Rule: "mcp-servers-unused", TOML: exServerTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n" + exServer, Err: `no step names the server "tracker"`},
	{Name: "mcp-servers-auth", Rule: "mcp-servers-auth", TOML: exServerTop + exServerStep + exServer + "auth = {\n  type = \"basic\"\n}\n", Err: `mcp-servers.tracker.auth.type: is "basic"; the only type is "oauth"`, SchemaRejects: true},
	{Name: "mcp-servers-auth-header", Rule: "mcp-servers-auth-header", TOML: exServerTop + exServerStep + exServer + "headers = {\n  authorization = \"Bearer x\"\n}\nauth = {\n  type = \"oauth\"\n}\n", Err: "the server sets auth, which sends its own Authorization header"},
}
