package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/std"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type aliasHarness struct {
	t       *testing.T
	sess    *mcp.ClientSession
	changed atomic.Int32
	log     *syncBuffer
}

func startAliases(t *testing.T, project, home string, global bool) *aliasHarness {
	t.Helper()
	h := &aliasHarness{t: t, log: &syncBuffer{}}
	scope := project
	if global {
		scope = home
	}
	sup := supervisor.New(supervisor.Config{Scope: scope, Cwd: project, Command: []string{"false"}})
	s := New(Options{Version: "test", Dir: project, Home: home, Global: global, Runs: supervised{sup: sup}, Log: h.log, RescanEvery: 20 * time.Millisecond})
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.Connect(context.Background(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) { h.changed.Add(1) },
	})
	h.sess, err = client.Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		h.sess.Close()
		ss.Wait()
		sup.Shutdown()
		s.Close()
	})
	return h
}

func (h *aliasHarness) tools() map[string]*mcp.Tool {
	h.t.Helper()
	res, err := h.sess.ListTools(context.Background(), nil)
	if err != nil {
		h.t.Fatal(err)
	}
	out := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		out[tool.Name] = tool
	}
	return out
}

func (h *aliasHarness) aliasNames() []string {
	h.t.Helper()
	var names []string
	for name := range h.tools() {
		if strings.HasPrefix(name, AliasPrefix) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func writeLooprail(t *testing.T, dir, file, text string) string {
	t.Helper()
	path := filepath.Join(dir, ".agents", "looprails", file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func looprailText(name, description, inputs string) string {
	return "[metadata]\nspec_version = \"" + spec.Version + "\"\nname = \"" + name + "\"\ndescription = \"" + description + "\"\n" + inputs +
		"\n[[step.hi]]\nkind = \"shell\"\ndescription = \"Runs hi.\"\nrun = [\"true\"]\n"
}

const releaseInputs = `
[inputs.static]
version = { description = "The version to release.", schema = { type = "string" } }
channel = {
  description = "Where it goes.",
  schema = { type = "string", enum = ["stable", "beta"] },
  default = "stable"
}
`

func TestAliasesListTheLooprailsWithTheirInputs(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	release := writeLooprail(t, project, "release.toml", looprailText("release", "Cuts a release.", releaseInputs))
	writeLooprail(t, project, "bad.toml", "[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"bad\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"echo {{ inputs.tag }}\"]\n")
	writeLooprail(t, home, "tidy.toml", looprailText("tidy up", "Tidies.", ""))
	h := startAliases(t, project, home, false)

	tools := h.tools()
	for _, name := range toolNames {
		if tools[name] == nil {
			t.Errorf("the built-in tool %s is missing", name)
		}
	}
	if got := h.aliasNames(); !reflect.DeepEqual(got, []string{"looprail_release", "looprail_tidy_up"}) {
		t.Fatalf("aliases %v", got)
	}
	tool := tools["looprail_release"]
	if !strings.HasPrefix(tool.Description, "Cuts a release.") || !strings.Contains(tool.Description, release) || !strings.Contains(tool.Description, "start_looprail") || !strings.Contains(tool.Description, "resume_looprail") {
		t.Errorf("description %q", tool.Description)
	}
	b, _ := json.Marshal(tool.InputSchema)
	var schema struct {
		Type       string `json:"type"`
		Else       struct{ Required []string }
		Properties map[string]struct {
			Type        string   `json:"type"`
			Description string   `json:"description"`
			Enum        []string `json:"enum"`
			Default     any      `json:"default"`
		}
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Type != "object" || !reflect.DeepEqual(schema.Else.Required, []string{"version"}) || len(schema.Properties) != 3 {
		t.Fatalf("schema %s", b)
	}
	if p := schema.Properties["version"]; p.Type != "string" || p.Description != "The version to release." {
		t.Errorf("version %+v", p)
	}
	if p := schema.Properties["channel"]; p.Type != "string" || !reflect.DeepEqual(p.Enum, []string{"stable", "beta"}) || p.Default != "stable" {
		t.Errorf("channel %+v", p)
	}
	if p := schema.Properties["run_id"]; p.Type != "string" {
		t.Errorf("run_id %+v", p)
	}
	if !strings.Contains(h.log.String(), "bad.toml is not valid, so it has no tool: step.a.run[0]") {
		t.Errorf("log %q", h.log.String())
	}
}

func TestAliasSchemaTakesRunIDAloneOrTheRequiredInputs(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	writeLooprail(t, project, "release.toml", looprailText("release", "Cuts a release.", releaseInputs))
	writeLooprail(t, project, "tidy.toml", looprailText("tidy", "Tidies.", ""))
	tools := startAliases(t, project, home, false).tools()

	cases := []struct {
		tool, args string
		ok         bool
	}{
		{"looprail_release", `{"run_id": "r1"}`, true},
		{"looprail_release", `{"version": "1.4.0"}`, true},
		{"looprail_release", `{"version": "1.4.0", "channel": "beta"}`, true},
		{"looprail_release", `{}`, false},
		{"looprail_release", `{"channel": "beta"}`, false},
		{"looprail_release", `{"run_id": "r1", "version": "1.4.0"}`, false},
		{"looprail_release", `{"version": "1.4.0", "other": 1}`, false},
		{"looprail_tidy", `{}`, true},
		{"looprail_tidy", `{"run_id": "r1"}`, true},
	}
	for _, c := range cases {
		b, _ := json.Marshal(tools[c.tool].InputSchema)
		var schema jsonschema.Schema
		if err := json.Unmarshal(b, &schema); err != nil {
			t.Fatal(err)
		}
		resolved, err := schema.Resolve(nil)
		if err != nil {
			t.Fatalf("%s: %v", c.tool, err)
		}
		var args any
		if err := json.Unmarshal([]byte(c.args), &args); err != nil {
			t.Fatal(err)
		}
		if err := resolved.Validate(args); (err == nil) != c.ok {
			t.Errorf("%s %s: valid %v, want %v (%v)", c.tool, c.args, err == nil, c.ok, err)
		}
	}
}

func TestAliasProjectShadowsHomeAndGlobalUsesHome(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	mine := writeLooprail(t, project, "release.toml", looprailText("release", "Project release.", ""))
	theirs := writeLooprail(t, home, "release.toml", looprailText("release", "Home release.", ""))
	writeLooprail(t, project, "only.toml", looprailText("only", "Project only.", ""))

	h := startAliases(t, project, home, false)
	if got := h.aliasNames(); !reflect.DeepEqual(got, []string{"looprail_only", "looprail_release"}) {
		t.Fatalf("aliases %v", got)
	}
	if d := h.tools()["looprail_release"].Description; !strings.Contains(d, mine) || strings.Contains(d, theirs) {
		t.Errorf("the project file does not win: %q", d)
	}

	g := startAliases(t, project, home, true)
	if got := g.aliasNames(); !reflect.DeepEqual(got, []string{"looprail_release"}) {
		t.Fatalf("global aliases %v", got)
	}
	if d := g.tools()["looprail_release"].Description; !strings.Contains(d, theirs) {
		t.Errorf("--global does not use the home file: %q", d)
	}
}

func TestAliasesFollowTheFolder(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	h := startAliases(t, project, home, false)
	if got := h.aliasNames(); len(got) != 0 {
		t.Fatalf("aliases %v", got)
	}
	notified := func(what string, after int32) {
		t.Helper()
		waitfor.WaitFor(t, what, func() bool { return h.changed.Load() > after })
	}

	n := h.changed.Load()
	path := writeLooprail(t, project, "release.toml", looprailText("release", "Cuts a release.", ""))
	notified("tools/list_changed after a file was added", n)
	if got := h.aliasNames(); !reflect.DeepEqual(got, []string{"looprail_release"}) {
		t.Fatalf("after the add %v", got)
	}

	n = h.changed.Load()
	if err := os.WriteFile(path, []byte(looprailText("release", "Cuts a release, edited.", releaseInputs)), 0o644); err != nil {
		t.Fatal(err)
	}
	notified("tools/list_changed after the file was edited", n)
	tool := h.tools()["looprail_release"]
	if !strings.HasPrefix(tool.Description, "Cuts a release, edited.") {
		t.Errorf("after the edit %q", tool.Description)
	}

	n = h.changed.Load()
	if err := os.WriteFile(path, []byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"release\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	notified("tools/list_changed after the file broke", n)
	if got := h.aliasNames(); len(got) != 0 {
		t.Errorf("a broken file keeps its tool: %v", got)
	}
	if res, err := h.sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_looprails", Arguments: map[string]any{}}); err != nil || res.IsError {
		t.Errorf("the server stopped answering after a broken file: %v %v", err, res)
	}

	writeLooprail(t, project, "other.toml", looprailText("other", "Other.", ""))
	waitfor.WaitFor(t, "the new file's tool", func() bool { return reflect.DeepEqual(h.aliasNames(), []string{"looprail_other"}) })
	n = h.changed.Load()
	if err := os.Remove(filepath.Join(project, ".agents", "looprails", "other.toml")); err != nil {
		t.Fatal(err)
	}
	notified("tools/list_changed after the file was deleted", n)
	if got := h.aliasNames(); len(got) != 0 {
		t.Errorf("after the delete %v", got)
	}
}

func TestAliasNeverReplacesABuiltIn(t *testing.T) {
	for _, name := range toolNames {
		if strings.HasPrefix(name, AliasPrefix) {
			t.Errorf("the built-in %s starts with the alias prefix", name)
		}
	}
	for in, want := range map[string]string{"release": "looprail_release", "repo looprail/2": "looprail_repo_looprail_2", "a.b-c": "looprail_a.b-c"} {
		if got := AliasName(in); got != want {
			t.Errorf("AliasName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAliasRefusesBadArguments(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	writeLooprail(t, project, "release.toml", looprailText("release", "Cuts a release.", releaseInputs))
	h := startAliases(t, project, home, false)
	h.tools()
	for _, args := range []map[string]any{
		{"run_id": 3},
		{"run_id": "release-00000000", "version": "1.0"},
		{"run_id": "nope"},
	} {
		res, err := h.sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "looprail_release", Arguments: args})
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !res.IsError {
			t.Errorf("%v did not fail", args)
		}
	}
}

func TestAliasNameIsNeverBareOrShared(t *testing.T) {
	long := strings.Repeat("a", 200)
	names := []string{"!!!", "ünï", long + "x", long + "y", "release"}
	seen := map[string]string{}
	for _, name := range names {
		got := AliasName(name)
		if got == AliasPrefix || !strings.HasPrefix(got, AliasPrefix) || len(got) > 128 || unsafeToolRune.MatchString(got) {
			t.Errorf("%.20q: tool %q", name, got)
		}
		if prev, ok := seen[got]; ok {
			t.Errorf("%.20q and %.20q share %s", prev, name, got)
		}
		seen[got] = name
	}
	if got := AliasName("!!!"); len(got) != len(AliasPrefix)+12 {
		t.Errorf("a name with no safe character gets %q", got)
	}
	if AliasName("release") != "looprail_release" || AliasName("tidy up") != "looprail_tidy_up" {
		t.Error("a short safe name is not kept as it is")
	}
}

func TestAliasBrokenProjectFileShadowsHome(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	broken := writeLooprail(t, project, "release.toml", "[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"release\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"echo {{ inputs.tag }}\"]\n")
	theirs := writeLooprail(t, home, "release.toml", looprailText("release", "Home release.", ""))
	h := startAliases(t, project, home, false)
	if got := h.aliasNames(); len(got) != 0 {
		t.Fatalf("aliases %v", got)
	}
	if log := h.log.String(); !strings.Contains(log, "looprail_release is the tool of "+broken+", so "+theirs+" has none") {
		t.Errorf("log %q", log)
	}
}

func TestAliasInputsAreTheirSchemasWithDescriptionAndDefault(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	writeLooprail(t, project, "mix.toml", looprailText("mix", "Mixes.", `
[inputs.static]
channel = { description = "Where it goes.", schema = { type = "string", enum = ["stable", "beta"] } }
count = { description = "How many.", schema = { type = "integer", minimum = 1, maximum = 9 } }
dry = { description = "Only show.", schema = { type = "boolean" }, default = false }
`))
	h := startAliases(t, project, home, false)
	tool := h.tools()["looprail_mix"]
	if tool == nil {
		t.Fatalf("no tool: %s", h.log.String())
	}
	b, _ := json.Marshal(tool.InputSchema)
	var schema struct {
		Else       struct{ Required []string }
		Properties map[string]json.RawMessage
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatal(err)
	}
	if want := []string{"channel", "count"}; !reflect.DeepEqual(schema.Else.Required, want) {
		t.Errorf("required %v, want %v", schema.Else.Required, want)
	}
	want := map[string]string{
		"channel": `{"type":"string","enum":["stable","beta"],"description":"Where it goes."}`,
		"count":   `{"type":"integer","minimum":1,"maximum":9,"description":"How many."}`,
		"dry":     `{"type":"boolean","default":false,"description":"Only show."}`,
	}
	for name, w := range want {
		var got, exp any
		if err := json.Unmarshal(schema.Properties[name], &got); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := json.Unmarshal([]byte(w), &exp); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, exp) {
			t.Errorf("%s is %s, want %s", name, schema.Properties[name], w)
		}
	}
}

func TestInputSchemaKeepsAnArraySchemaAsWritten(t *testing.T) {
	table := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	got := inputSchema([]std.Field{{Name: "tags", Description: "Labels.", Schema: table}})
	prop := got["properties"].(map[string]any)["tags"].(map[string]any)
	if prop["type"] != "array" || prop["items"] == nil || prop["description"] != "Labels." {
		t.Errorf("tags %v", prop)
	}
	if _, ok := table["description"]; ok {
		t.Errorf("the field's own schema was changed: %v", table)
	}
}
