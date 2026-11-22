package cli

import (
	"context"
	"encoding/json"
	"flag"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

func helpJSONDoc(t *testing.T, args ...string) helpDoc {
	t.Helper()
	code, out, errOut := runCLI(t, append([]string{"help"}, args...)...)
	if code != 0 || errOut != "" {
		t.Fatalf("help %v: exit %d, stderr %q", args, code, errOut)
	}
	var doc helpDoc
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

// TestHelpJSONOutputSchemasFitTheOutput checks what some commands print
// with --json against the schema help --json gives for it.
func TestHelpJSONOutputSchemasFitTheOutput(t *testing.T) {
	dir := t.TempDir()
	bad := dir + "/bad.toml"
	writeFile(t, bad, "nope = 1\n")
	schemas := map[string]*jsonschema.Schema{}
	for _, c := range helpJSONDoc(t, "--json").Commands {
		schemas[c.Name] = c.JSONOutput
	}
	for _, args := range [][]string{{"validate", "--json", bad}, {"list", "--json", "--dir", dir}, {"runs", "--json", "--dir", dir}} {
		_, out, _ := runCLI(t, args...)
		var got any
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		r, err := schemas[args[0]].Resolve(nil)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if err := r.Validate(got); err != nil {
			t.Errorf("%v does not fit its schema: %v\n%s", args, err, out)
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
	byName := map[string]flagDoc{}
	for _, f := range run.Flags {
		byName[f.Name] = f
	}
	if f := byName["--force"]; !slices.Equal(f.Requires, []string{"--continue"}) || f.Value != "bool" || f.Default != false {
		t.Errorf("--force: %+v", f)
	}
	if f := byName["--web"]; !slices.Equal(f.ConflictsWith, []string{"--std", "--web2"}) {
		t.Errorf("--web: %+v", f)
	}
	if f := byName["--set"]; !f.Repeatable || f.Value != "string" || f.ValueName != "step|*|@agent key=V,..." || f.ValueCount != 2 || !slices.Equal(f.ValueNames, []string{"step|*|@agent", "key=V,..."}) {
		t.Errorf("--set: %+v", f)
	}
	if f := byName["--dir"]; f.ValueCount != 1 || !slices.Equal(f.ValueNames, []string{"path"}) {
		t.Errorf("--dir: %+v", f)
	}
	if f := byName["--std"]; f.ValueCount != 0 || len(f.ValueNames) != 0 {
		t.Errorf("--std: %+v", f)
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
