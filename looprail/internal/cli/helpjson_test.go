package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

func helpJSONDoc(t *testing.T, args ...string) HelpDoc {
	t.Helper()
	code, out, errOut := runCLI(t, append([]string{"help"}, args...)...)
	if code != 0 || errOut != "" {
		t.Fatalf("help %v: exit %d, stderr %q", args, code, errOut)
	}
	var doc HelpDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("help %v: %v\n%s", args, err, out)
	}
	return doc
}

func TestHelpJSONCoversEveryCommand(t *testing.T) {
	doc := helpJSONDoc(t, "--json")
	if doc.SchemaVersion != helpSchemaVersion || doc.Version != version || doc.SpecVersion == "" {
		t.Errorf("schema_version %d, version %q, spec_version %q", doc.SchemaVersion, doc.Version, doc.SpecVersion)
	}
	var got []string
	for _, c := range doc.Commands {
		got = append(got, c.Name)
		if c.Group == "" || c.Summary == "" || !strings.HasPrefix(c.Usage, "looprail "+c.Name) || len(c.ExitCodes) == 0 {
			t.Errorf("%s: group %q, summary %q, usage %q, exit codes %v", c.Name, c.Group, c.Summary, c.Usage, c.ExitCodes)
		}
	}
	if want := commandNames(); !slices.Equal(got, want) {
		t.Errorf("commands %v, want %v", got, want)
	}
	for _, name := range []string{"hook post-tool-use", "runs resume"} {
		if !slices.Contains(got, name) {
			t.Errorf("no %s", name)
		}
	}
}

// helpFlagRE finds a flag in a command's --help.
var helpFlagRE = regexp.MustCompile(`(?m)^  (?:\x1b\[[0-9;]*m)*(--[a-z0-9-]+)`)

// TestHelpJSONHasEveryFlag checks each command's entry against the flags
// its flag set registers and its --help lists.
func TestHelpJSONHasEveryFlag(t *testing.T) {
	doc := helpJSONDoc(t, "--json")
	for _, c := range doc.Commands {
		var inJSON []string
		for _, f := range c.Flags {
			inJSON = append(inJSON, f.Name)
		}
		var registered []string
		if fs := commandFlags(context.Background(), c.Name); fs != nil {
			fs.VisitAll(func(f *flag.Flag) { registered = append(registered, "--"+f.Name) })
		}
		_, help, _ := runCLI(t, append([]string{"help"}, strings.Fields(c.Name)...)...)
		var listed []string
		for _, m := range helpFlagRE.FindAllStringSubmatch(help, -1) {
			listed = append(listed, m[1])
		}
		if !slices.Equal(inJSON, registered) || !slices.Equal(inJSON, listed) {
			t.Errorf("%s: help --json has %v, the flag set %v, --help %v", c.Name, inJSON, registered, listed)
		}
	}
}

func TestCommandDetailsMatchTheCommands(t *testing.T) {
	names := commandNames()
	for _, name := range slices.Sorted(maps.Keys(commandDetails)) {
		if !slices.Contains(names, name) {
			t.Errorf("commandDetails has %s, which is no command", name)
		}
	}
	for _, name := range names {
		d, ok := commandDetails[name]
		if !ok {
			t.Errorf("%s has no commandDetails", name)
			continue
		}
		fs := commandFlags(context.Background(), name)
		has := func(flagName string) bool { return fs != nil && fs.Lookup(flagName) != nil }
		named := slices.Concat(slices.Concat(d.conflicts...), d.deprecated, slices.Collect(maps.Keys(d.requires)))
		for _, r := range d.requires {
			named = append(named, r...)
		}
		for _, f := range named {
			if !has(f) {
				t.Errorf("%s: commandDetails names --%s, which it does not register", name, f)
			}
		}
		if (d.output != nil) != has("json") {
			t.Errorf("%s: a --json output schema is %v, a --json flag %v", name, d.output != nil, has("json"))
		}
	}
}

func TestHelpJSONOutputSchemasAreValid(t *testing.T) {
	for _, c := range helpJSONDoc(t, "--json").Commands {
		if c.JSONOutput == nil {
			continue
		}
		if _, err := c.JSONOutput.Resolve(&jsonschema.ResolveOptions{Loader: func(*url.URL) (*jsonschema.Schema, error) {
			return &jsonschema.Schema{}, nil
		}}); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
	}
}

// outputCase is one call of a command with --json: what it sets up, and
// the fields of its output that must not be empty, so the case shows the
// schema of a list or an object with something in it. An empty field name
// is the output itself.
type outputCase struct {
	name     string
	args     func(t *testing.T) []string
	nonEmpty []string
}

// outputCases are the real-output cases of each command with a --json
// output. TestHelpJSONOutputSchemasFitTheOutput fails on a command that has
// a json_output and none.
var outputCases = map[string][]outputCase{
	"validate": {
		{"not valid", func(t *testing.T) []string {
			bad := filepath.Join(t.TempDir(), "bad.toml")
			writeFile(t, bad, "nope = 1\n")
			return []string{"validate", "--json", bad}
		}, []string{"errors"}},
		{"valid", func(t *testing.T) []string {
			return []string{"validate", "--json", writeLooprail(t, schemaLooprail)}
		}, nil},
	},
	"list": {
		{"no looprails", func(t *testing.T) []string {
			t.Setenv("HOME", t.TempDir())
			return []string{"list", "--json", "--dir", t.TempDir()}
		}, nil},
		{"one loads and one does not", func(t *testing.T) []string {
			t.Setenv("HOME", t.TempDir())
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, ".agents", "looprails", "good.toml"), schemaLooprail)
			writeFile(t, filepath.Join(dir, ".agents", "looprails", "bad.toml"), "nope = 1\n")
			return []string{"list", "--json", "--dir", dir}
		}, []string{"loops"}},
	},
	"config": {
		{"list", func(t *testing.T) []string {
			home := t.TempDir()
			writeUserConfig(t, home, "[notify]\nevents = \"error\"\n[global_limits]\nagent = 2\n")
			t.Setenv("HOME", home)
			t.Setenv("LOOPRAIL_NOTIFY", "done")
			return []string{"config", "list", "--json"}
		}, []string{"settings"}},
		{"get", func(t *testing.T) []string {
			t.Setenv("HOME", t.TempDir())
			return []string{"config", "get", "--json", "update.check"}
		}, []string{"settings"}},
	},
	"notify": {
		{"status", func(t *testing.T) []string {
			t.Setenv("HOME", t.TempDir())
			return []string{"notify", "status", "--json"}
		}, nil},
	},
	"runs": {
		{"no runs", func(t *testing.T) []string {
			p := t.TempDir()
			projectRuns(t, p)
			return []string{"runs", "--json", "--dir", p}
		}, nil},
		{"two runs", func(t *testing.T) []string {
			p := t.TempDir()
			projectRuns(t, p)
			writeRun(t, p, "x-old", `{"loop":"x","started":"2026-11-09T09:00:00Z","exit":0,"steps":[{"name":"a","status":"passed"}]}`, false)
			writeRun(t, p, "x-new", `{"loop":"x","file":"x.toml","inputs":{"k":"v"},"started":"2026-11-09T10:00:00Z","exit":1,"steps":[{"name":"a","status":"failed"}]}`, true)
			return []string{"runs", "--json", "--dir", p}
		}, []string{""}},
	},
	"status": {
		{"a recorded run with a checkpoint", func(t *testing.T) []string {
			dir := filepath.Join(t.TempDir(), "state-run")
			if err := os.CopyFS(dir, os.DirFS(stateRunDir)); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, "checkpoint.json"), `{"loop":"ship-tickets","hash":"h","briefs":{},"inputs":{},"saved":"2026-11-26T00:45:23Z","steps":{"plan":{"status":"passed","loops":1}}}`)
			return []string{"status", "--json", dir}
		}, []string{"state.steps", "checkpoint.finished"}},
		{"a run waiting on a question", func(t *testing.T) []string {
			dir, _, _ := runInAnother(t, `
[metadata]
spec_version = "1.0.0"
name = "fails"

[[step.ci]]
kind = "shell"
description = "Always fails."
run = ["exit 1"]
`)
			waitOpen(t, dir, 1)
			return []string{"status", "--json", dir}
		}, []string{"state.steps", "waiting"}},
	},
	"doctor": {
		{"no looprail", func(t *testing.T) []string {
			fakePath(t, "-models", "small,big")
			return []string{"doctor", "--json"}
		}, []string{"harnesses", "providers", "nix"}},
		{"a looprail with a named agent", func(t *testing.T) []string {
			fakePath(t)
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "brief.md"), "x")
			wf := filepath.Join(dir, "wf.toml")
			writeFile(t, wf, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "d"

[harnesses.claude]
command = %s

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "brief.md"
`, agentVector(t, "-models", "small")))
			return []string{"doctor", "--json", wf}
		}, []string{"harnesses", "steps", "named_agents"}},
	},
	"install": {
		{"a project", func(t *testing.T) []string {
			f := newInstallFixture(t)
			return []string{"install", "--json", "--dir", f.project}
		}, []string{"args", "files", "notes"}},
	},
	"spec": {
		{"the format", func(*testing.T) []string { return []string{"spec", "--json"} }, nil},
		{"the protocol", func(*testing.T) []string { return []string{"spec", "--std"} }, nil},
	},
}

// schemaLooprail is a looprail file that loads, with an input and a step.
const schemaLooprail = `
[metadata]
spec_version = "1.0.0"
name = "good"
description = "Says hello."

[inputs.static.who]
description = "Who to greet."
schema = { type = "string", enum = ["you", "me"] }
default = "you"

[[step.hello]]
kind = "shell"
description = "Says hello."
run = ["echo hello"]
`

// TestHelpJSONOutputSchemasFitTheOutput checks what each command with a
// json_output prints with --json against the schema help --json gives for
// it. The schema of spec is a $ref to the draft 2020-12 metaschema, which
// the test cannot load, so spec's output is instead checked to be a JSON
// Schema that resolves.
func TestHelpJSONOutputSchemasFitTheOutput(t *testing.T) {
	schemas := map[string]*jsonschema.Schema{}
	for _, c := range helpJSONDoc(t, "--json").Commands {
		if c.JSONOutput != nil {
			schemas[c.Name] = c.JSONOutput
		}
	}
	for _, name := range slices.Sorted(maps.Keys(schemas)) {
		if len(outputCases[name]) == 0 {
			t.Errorf("%s has a json_output and no case in outputCases", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(outputCases)) {
		for _, c := range outputCases[name] {
			t.Run(name+"/"+c.name, func(t *testing.T) {
				args := c.args(t)
				_, out, errOut := runCLI(t, args...)
				if name == "spec" {
					var s jsonschema.Schema
					if err := json.Unmarshal([]byte(out), &s); err != nil {
						t.Fatalf("%v is not a JSON Schema: %v\n%s", args, err, errOut)
					}
					if _, err := s.Resolve(nil); err != nil {
						t.Errorf("%v does not resolve: %v", args, err)
					}
					return
				}
				var got any
				if err := json.Unmarshal([]byte(out), &got); err != nil {
					t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
				}
				for _, field := range c.nonEmpty {
					if !nonEmptyAt(got, field) {
						t.Errorf("%v: %q is empty, so the case does not show it\n%s", args, field, out)
					}
				}
				schema, ok := schemas[name]
				if !ok {
					t.Fatalf("%s has a case and no json_output", name)
				}
				r, err := schema.Resolve(nil)
				if err != nil {
					t.Fatal(err)
				}
				if err := r.Validate(got); err != nil {
					t.Errorf("%v does not fit its schema: %v\n%s", args, err, out)
				}
			})
		}
	}
}

// nonEmptyAt says whether the dotted path in v holds a list or an object
// with something in it.
func nonEmptyAt(v any, path string) bool {
	if path != "" {
		for key := range strings.SplitSeq(path, ".") {
			m, ok := v.(map[string]any)
			if !ok {
				return false
			}
			v = m[key]
		}
	}
	switch v := v.(type) {
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}
	return false
}

// TestHelpJSONOutputArraysAreNotNull checks that no json_output lets a
// list be null, since no command prints null for one.
func TestHelpJSONOutputArraysAreNotNull(t *testing.T) {
	_, out, _ := runCLI(t, "help", "--json")
	var doc struct {
		Commands []struct {
			Name       string         `json:"name"`
			JSONOutput map[string]any `json:"json_output"`
		} `json:"commands"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	var walk func(command, path string, s map[string]any)
	walk = func(command, path string, s map[string]any) {
		if types, ok := s["type"].([]any); ok && slices.Contains(types, "array") && slices.Contains(types, "null") {
			t.Errorf("%s: %s may be null: %v", command, path, types)
		}
		for _, key := range []string{"items", "additionalProperties"} {
			if sub, ok := s[key].(map[string]any); ok {
				walk(command, path+"/"+key, sub)
			}
		}
		for _, key := range []string{"properties", "$defs"} {
			subs, _ := s[key].(map[string]any)
			for _, name := range slices.Sorted(maps.Keys(subs)) {
				if sub, ok := subs[name].(map[string]any); ok {
					walk(command, path+"/"+key+"/"+name, sub)
				}
			}
		}
	}
	for _, c := range doc.Commands {
		if c.JSONOutput != nil {
			walk(c.Name, "#", c.JSONOutput)
		}
	}
	runs := helpJSONDoc(t, "--json", "runs").Commands[0].JSONOutput
	if runs.Type != "array" || runs.Types != nil {
		t.Errorf("runs: the root's type is %q %v, want array", runs.Type, runs.Types)
	}
}

func TestHelpJSONResumeStdNeedsTheRun(t *testing.T) {
	c := helpJSONDoc(t, "--json", "runs", "resume").Commands[0]
	if len(c.Arguments) != 1 || !strings.Contains(c.Arguments[0].Description, "Needed with --std.") {
		t.Errorf("arguments %+v", c.Arguments)
	}
	for _, f := range c.Flags {
		if f.Name == "--std" && !strings.Contains(f.Description, "needs the run named") {
			t.Errorf("--std: %q", f.Description)
		}
	}
}

func TestHelpJSONArraysAreNeverNull(t *testing.T) {
	_, out, _ := runCLI(t, "help", "--json")
	var doc struct {
		Commands []map[string]any `json:"commands"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	for _, c := range doc.Commands {
		for _, key := range []string{"arguments", "flags", "exit_codes"} {
			if _, ok := c[key].([]any); !ok {
				t.Errorf("%s: %s is %v", c["name"], key, c[key])
			}
		}
		for _, a := range c["arguments"].([]any) {
			if _, ok := a.(map[string]any)["choices"].([]any); !ok {
				t.Errorf("%s: an argument's choices are %v", c["name"], a)
			}
		}
		for _, f := range c["flags"].([]any) {
			for _, key := range []string{"conflicts_with", "requires", "value_names"} {
				if _, ok := f.(map[string]any)[key].([]any); !ok {
					t.Errorf("%s: %s of %v", c["name"], key, f)
				}
			}
		}
	}
}

func TestHelpJSONNamesOneCommand(t *testing.T) {
	for _, args := range [][]string{{"--json", "runs", "resume"}, {"runs", "resume", "--json"}} {
		doc := helpJSONDoc(t, args...)
		if len(doc.Commands) != 1 || doc.Commands[0].Name != "runs resume" {
			t.Errorf("help %v: %+v", args, doc.Commands)
		}
	}
	run := helpJSONDoc(t, "--json", "run").Commands[0]
	byName := map[string]FlagDoc{}
	for _, f := range run.Flags {
		byName[f.Name] = f
	}
	if f := byName["--force"]; !slices.Equal(f.Requires, []string{"--continue"}) || f.Value != "bool" || f.Default != false {
		t.Errorf("--force: %+v", f)
	}
	if f := byName["--web"]; !slices.Equal(f.ConflictsWith, []string{"--web2", "--tui", "--std", "--detach"}) {
		t.Errorf("--web: %+v", f)
	}
	if f := byName["--set"]; !f.Repeatable || f.Value != "string" || f.ValueName != "step|*|@agent key=V,..." || f.ValueCount != 2 || !slices.Equal(f.ValueNames, []string{"step|*|@agent", "key=V,..."}) {
		t.Errorf("--set: %+v", f)
	}
	if f := byName["--dir"]; f.ValueCount != 1 || !slices.Equal(f.ValueNames, []string{"path"}) {
		t.Errorf("--dir: %+v", f)
	}
	if f := byName["--std"]; f.ValueCount != 0 || len(f.ValueNames) != 0 || f.ValueOptional {
		t.Errorf("--std: %+v", f)
	}
	// A client that builds argv from help --json passes the grace after =,
	// since a grace as the next argument would be the looprail.
	if f := byName["--stop-with-parent"]; f.ValueCount != 0 || len(f.ValueNames) != 0 || !f.ValueOptional || f.ValueName != "grace" || f.Value != "string" {
		t.Errorf("--stop-with-parent: %+v", f)
	}
	if run.JSONOutput != nil || len(run.Arguments) != 2 {
		t.Errorf("run: json_output %v, arguments %+v", run.JSONOutput, run.Arguments)
	}
}

func TestHelpJSONUnknownCommand(t *testing.T) {
	code, out, _ := runCLI(t, "help", "--json", "nope")
	var e helpError
	if err := json.Unmarshal([]byte(out), &e); code != 2 || err != nil || e.Error != `"nope" is not a command` || !slices.Contains(e.Commands, "run") {
		t.Errorf("exit %d, %v, %q", code, err, out)
	}
}

// TestHelpJSONValueCountIsWhatTheFlagTakes passes each flag the arguments
// help --json says it takes, and checks the command's parser takes them all
// as the flag's.
func TestHelpJSONValueCountIsWhatTheFlagTakes(t *testing.T) {
	for _, c := range helpJSONDoc(t, "--json").Commands {
		for _, f := range c.Flags {
			if len(f.ValueNames) != f.ValueCount {
				t.Errorf("%s %s: value_count %d, value_names %v", c.Name, f.Name, f.ValueCount, f.ValueNames)
			}
			if f.Name != "--"+setName {
				continue
			}
			args := []string{f.Name}
			for range f.ValueCount {
				args = append(args, "x")
			}
			if got, err := pairSets(args); err != nil || len(got) != 1 {
				t.Errorf("%s: pairSets(%v) = %q, %v", c.Name, args, got, err)
			}
			if _, err := pairSets(args[:len(args)-1]); err == nil {
				t.Errorf("%s: %s with %d values passed", c.Name, f.Name, f.ValueCount-1)
			}
		}
	}
}
