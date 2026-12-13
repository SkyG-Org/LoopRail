package migrate

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

var v1_0_0 = Migrator{
	From: "0.10.0",
	To:   "1.0.0",
	Fixes: []Fix{
		specVersion("1.0.0"),
		{ID: "schema-from-type", Auto: true, Find: typedDecls, Apply: schemaFromType},
		{ID: "items-to-object", Auto: true, Find: itemDecls, Apply: itemsToObject},
		{ID: "state-default", Find: stateWithoutDefault},
		{ID: "shell-boolean", Find: shellBooleans},
		{ID: "agent-named", Auto: true, Find: inlineAgents, Apply: nameAgent},
		{ID: "llm-removed-provider", Find: removedProviders},
		{ID: "command-endpoint", Auto: true, Find: commandEndpoints, Apply: removeEndpoint},
	},
}

// specVersionFix is the id of the fix every migrator starts with, which
// sets specVersionKey.
const specVersionFix = "spec-version"

var specVersionKey = Key{"metadata", "spec_version"}

func specVersionNote(from, to string) string {
	return fmt.Sprintf("spec_version %q is now %q", from, to)
}

// specVersion sets [metadata].spec_version to to.
func specVersion(to string) Fix {
	key := specVersionKey
	return Fix{
		ID:   specVersionFix,
		Auto: true,
		Find: func(d *Doc) []Place {
			if v, _ := d.GetString(key); v == to {
				return nil
			}
			return []Place{{Key: key, Line: d.Line(key)}}
		},
		Apply: func(d *Doc, p Place) string {
			from, _ := d.GetString(p.Key)
			_ = d.Set(p.Key, to)
			return specVersionNote(from, to)
		},
	}
}

// declarations lists the declarations of d in file order: each entry of
// [inputs.static], each output of each step, and each [state] entry.
func declarations(d *Doc) []Key {
	var out []Key
	for _, name := range d.Keys(Key{"inputs", "static"}) {
		out = append(out, Key{"inputs", "static", name})
	}
	for _, s := range steps(d) {
		for _, name := range d.Keys(s.Add("outputs")) {
			out = append(out, s.Add("outputs", name))
		}
	}
	for _, name := range d.Keys(Key{"state"}) {
		out = append(out, Key{"state", name})
	}
	return out
}

// steps lists the key of each step of d, as step.code[0], in file order.
func steps(d *Doc) []Key {
	var out []Key
	for _, name := range d.Keys(Key{"step"}) {
		for i := range d.Len(Key{"step", name}) {
			out = append(out, Key{"step", name, i})
		}
	}
	return out
}

// schemaTypes is the JSON Schema type each 0.x type became.
var schemaTypes = map[string]string{
	"string": "string",
	"enum":   "string",
	"bool":   "boolean",
	"int":    "integer",
	"float":  "number",
	"list":   "array",
}

// bounds are the 0.x bounds, each with the keyword it became.
var bounds = []struct{ old, keyword string }{
	{"min_length", "minLength"},
	{"max_length", "maxLength"},
	{"min", "minimum"},
	{"max", "maximum"},
}

// oldSchema is the schema the 0.x type, values and bounds of the
// declaration at key say, without items.
func oldSchema(d *Doc, key Key) Table {
	typ, _ := d.GetString(key.Add("type"))
	out := Table{{Key: "type", Value: typ}}
	if t, ok := schemaTypes[typ]; ok {
		out[0].Value = t
	}
	if v, ok := d.Get(key.Add("values")); ok {
		out = append(out, KV{Key: "enum", Value: v})
	}
	for _, b := range bounds {
		if v, ok := d.Get(key.Add(b.old)); ok {
			out = append(out, KV{Key: b.keyword, Value: v})
		}
	}
	return out
}

func typedDecls(d *Doc) []Place {
	var out []Place
	for _, key := range declarations(d) {
		if d.Has(key.Add("type")) && !d.Has(key.Add("schema")) {
			out = append(out, Place{Key: key, Line: d.Line(key.Add("type"))})
		}
	}
	return out
}

// schemaFromType writes schema where type was, so the declaration keeps its
// layout, and takes out the bounds it moved.
func schemaFromType(d *Doc, p Place) string {
	typ, _ := d.GetString(p.Key.Add("type"))
	s := oldSchema(d, p.Key)
	_ = d.Rename(p.Key.Add("type"), "schema")
	_ = d.Set(p.Key.Add("schema"), s)
	for _, old := range append([]string{"values"}, boundNames()...) {
		if d.Has(p.Key.Add(old)) {
			_ = d.Remove(p.Key.Add(old))
		}
	}
	text, _ := tomlValue(s)
	return fmt.Sprintf("type %q is now schema = %s", typ, text)
}

func boundNames() []string {
	out := make([]string, len(bounds))
	for i, b := range bounds {
		out[i] = b.old
	}
	return out
}

func itemDecls(d *Doc) []Place {
	var out []Place
	for _, key := range declarations(d) {
		if d.Has(key.Add("items")) {
			out = append(out, Place{Key: key, Line: d.Line(key.Add("items"))})
		}
	}
	return out
}

func itemsToObject(d *Doc, p Place) string {
	obj := objectSchema(d, p.Key.Add("items"))
	_ = d.Remove(p.Key.Add("items"))
	_ = d.Set(p.Key.Add("schema", "items"), obj)
	return "items is now schema.items, an object schema that requires every field items named"
}

// objectSchema is the object schema of the 0.x items at key, its fields
// required in the order the file names them.
func objectSchema(d *Doc, key Key) Table {
	var required []any
	props := Table{}
	for _, name := range d.Keys(key) {
		required = append(required, name)
		props = append(props, KV{Key: name, Value: fieldSchema(d, key.Add(name))})
	}
	return Table{
		{Key: "type", Value: "object"},
		{Key: "required", Value: required},
		{Key: "properties", Value: props},
	}
}

func fieldSchema(d *Doc, key Key) Table {
	s := oldSchema(d, key)
	if d.Has(key.Add("items")) {
		s = append(s, KV{Key: "items", Value: objectSchema(d, key.Add("items"))})
	}
	if v, ok := d.Get(key.Add("description")); ok {
		s = append(s, KV{Key: "description", Value: v})
	}
	return s
}

// stateWithoutDefault finds each state entry with no default that cannot
// start from the empty value of its schema, which 1.0.0 requires a default
// of.
func stateWithoutDefault(d *Doc) []Place {
	var out []Place
	for _, name := range d.Keys(Key{"state"}) {
		key := Key{"state", name}
		if d.Has(key.Add("default")) {
			continue
		}
		written, ok := d.Get(key.Add("schema"))
		if !ok {
			continue
		}
		s, problems := schema.Parse(plainValue(written))
		if len(problems) > 0 || s == nil {
			continue
		}
		empty, ok := s.Empty()
		if !ok {
			out = append(out, Place{Key: key, Line: d.Line(key), Note: fmt.Sprintf("state %s has no default, and its schema has no one empty value to start from: give it a default", name)})
			continue
		}
		if _, err := s.Check(empty); err != nil {
			out = append(out, Place{Key: key, Line: d.Line(key), Note: fmt.Sprintf("state %s has no default, and the empty value of its schema fails it (%v): give it a default the schema takes", name, err)})
		}
	}
	return out
}

// plainValue turns the lists of tables TOML decodes into the []any of a
// schema.
func plainValue(v any) any {
	switch v := v.(type) {
	case []map[string]any:
		out := make([]any, len(v))
		for i, m := range v {
			out[i] = plainValue(m)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = plainValue(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = plainValue(e)
		}
		return out
	}
	return v
}

// shellBooleans finds each boolean output of a shell step, and each boolean
// state entry a shell step writes, by its state_update or in
// $LOOPRAIL_STATE_UPDATES, where 1.0.0 takes only true or false.
func shellBooleans(d *Doc) []Place {
	var out []Place
	for _, s := range steps(d) {
		kind, _ := d.GetString(s.Add("kind"))
		if kind != "shell" && kind != "shell-gate" {
			continue
		}
		for _, name := range d.Keys(s.Add("outputs")) {
			key := s.Add("outputs", name)
			if isBoolean(d, key) {
				out = append(out, Place{Key: key, Line: d.Line(key), Note: fmt.Sprintf("output %s of %s is a boolean: write true or false to $LOOPRAIL_OUTPUTS, not 1 or TRUE", name, s)})
			}
		}
		if kind != "shell" {
			continue
		}
		for _, name := range shellWrites(d, s) {
			key := Key{"state", name}
			if isBoolean(d, key) {
				out = append(out, Place{Key: key, Line: d.Line(key), Note: fmt.Sprintf("%s writes state %s, a boolean: write true or false, not 1 or TRUE", s, name)})
			}
		}
	}
	return out
}

// shellWrites lists the state entries the shell step s writes: those its
// state_update names, and those its run writes a line for to
// $LOOPRAIL_STATE_UPDATES. A line whose name is computed, such as
// "$K=true", may write any entry.
func shellWrites(d *Doc, s Key) []string {
	run := ""
	for i := range d.Len(s.Add("run")) {
		cmd, _ := d.GetString(s.Add("run", i))
		run += cmd + "\n"
	}
	writes, computed := stateWrites(run)
	var out []string
	for _, name := range d.Keys(Key{"state"}) {
		if d.Has(s.Add("state_update", "set", name)) || appends(d, s, name) || computed || writesLine(writes, name) {
			out = append(out, name)
		}
	}
	return out
}

var (
	// stateRedirect is a redirect or a tee to $LOOPRAIL_STATE_UPDATES.
	stateRedirect = regexp.MustCompile(`(>>?|\btee\b(\s+-\w+)*)\s*["']?\$\{?LOOPRAIL_STATE_UPDATES\b`)
	// computedName is a name=value or name+=value whose name is a variable.
	computedName = regexp.MustCompile(`\$\{?\w+\}?\+?=([^=]|$)`)
	// blockEnd is a command that closes a block, whose output is what the
	// block wrote.
	blockEnd = regexp.MustCompile(`^\s*(\}|(done|fi|esac)\b)`)
)

// stateWrites is the text of run that writes lines to
// $LOOPRAIL_STATE_UPDATES: in each command, split on newlines and ;, that
// redirects or tees to it, the text before the redirect. When such a
// command closes a block, or holds a heredoc, which lines it writes is not
// in that command, and the text is the whole run. computed says a command
// writes a line whose name is computed.
func stateWrites(run string) (text string, computed bool) {
	var writes []string
	for unit := range strings.FieldsFuncSeq(strings.ReplaceAll(run, "\\\n", " "), func(r rune) bool { return r == '\n' || r == ';' }) {
		loc := stateRedirect.FindStringIndex(unit)
		if loc == nil {
			continue
		}
		before := unit[:loc[0]]
		if strings.Contains(unit, "<<") || blockEnd.MatchString(before) || strings.Count(before, ")") > strings.Count(before, "(") {
			return run, computed
		}
		computed = computed || computedName.MatchString(before)
		writes = append(writes, before)
	}
	return strings.Join(writes, "\n"), computed
}

// writesLine says whether text holds a name=value or name+=value for the
// state entry name: name starts no longer name, flag or variable, and = is
// not ==. Text that only reads name, or writes an entry whose name holds
// it, holds none.
func writesLine(text, name string) bool {
	return regexp.MustCompile(`(^|[^\w.$-])` + regexp.QuoteMeta(name) + `\+?=([^=]|$)`).MatchString(text)
}

func appends(d *Doc, s Key, name string) bool {
	for i := range d.Len(s.Add("state_update", "append")) {
		if d.Has(s.Add("state_update", "append", i, name)) {
			return true
		}
	}
	return false
}

// isBoolean says whether the declaration at key is a boolean, in either
// shape.
func isBoolean(d *Doc, key Key) bool {
	if t, _ := d.GetString(key.Add("schema", "type")); t == "boolean" {
		return true
	}
	t, _ := d.GetString(key.Add("type"))
	return t == "bool"
}

// inlineFields are the fields of an inline agent, in the order an llm row
// takes them.
var inlineFields = []string{"provider", "command", "model"}

// inlineAgents finds each agent written inline, on a step, an override or
// [operator].
func inlineAgents(d *Doc) []Place {
	var keys []Key
	for _, s := range steps(d) {
		keys = append(keys, s.Add("agent"))
		for j := range d.Len(s.Add("override")) {
			keys = append(keys, s.Add("override", j, "agent"))
		}
	}
	keys = append(keys, Key{"operator", "agent"})
	var out []Place
	for _, key := range keys {
		if slices.ContainsFunc(inlineFields, func(f string) bool { return d.Has(key.Add(f)) }) {
			out = append(out, Place{Key: key, Line: d.Line(key)})
		}
	}
	return out
}

// nameAgent moves the inline agent at p into a named agent with lifetime =
// "step" and one llm row, which it shares with every equal inline agent.
func nameAgent(d *Doc, p Place) string {
	row := Table{}
	for _, f := range inlineFields {
		if v, ok := d.Get(p.Key.Add(f)); ok {
			row = append(row, KV{Key: f, Value: v})
		}
	}
	name, shared := agentFor(d, row)
	if !shared {
		name = freeAgentName(d, agentBase(p.Key))
		addAgent(d, name, row)
	}
	_ = d.Set(p.Key.Add("name"), name)
	for _, f := range inlineFields {
		if d.Has(p.Key.Add(f)) {
			_ = d.Remove(p.Key.Add(f))
		}
	}
	verb := "a new"
	if shared {
		verb = "the equal"
	}
	return fmt.Sprintf("the inline agent is now agent = { name = %q }, %s [agents.%s] with lifetime = \"step\": its session now lasts through the on_fail retries that send the run back to the step", name, verb, tomlKey(name))
}

// addAgent adds [agents.<name>] with lifetime = "step" and row as its one llm
// row: in TOML a table and an [[agents.<name>.llm]] row, as an author writes
// a named agent.
func addAgent(d *Doc, name string, row Table) {
	key := Key{"agents", name}
	_ = d.InsertTable(key)
	_ = d.Set(key.Add("lifetime"), "step")
	if d.JSON() {
		_ = d.Set(key.Add("llm"), []any{row})
		return
	}
	_ = d.InsertTable(key.Add("llm", 0))
	for _, kv := range row {
		_ = d.Set(key.Add("llm", 0, kv.Key), kv.Value)
	}
}

// agentFor finds a named agent of d with lifetime = "step" and row as its one
// llm row.
func agentFor(d *Doc, row Table) (string, bool) {
	want := map[string]any{}
	for _, kv := range row {
		want[kv.Key] = kv.Value
	}
	for _, name := range d.Keys(Key{"agents"}) {
		key := Key{"agents", name}
		if l, _ := d.GetString(key.Add("lifetime")); l != "step" || d.Len(key.Add("llm")) != 1 {
			continue
		}
		if got, _ := d.Get(key.Add("llm", 0)); reflect.DeepEqual(plainValue(got), want) {
			return name, true
		}
	}
	return "", false
}

// agentBase is the name a named agent takes from where its inline agent
// was: the step's name, with -override for an override's, or operator.
func agentBase(key Key) string {
	if key[0] == "operator" {
		return "operator"
	}
	name := key[1].(string)
	if slices.Contains(key, any("override")) {
		return name + "-override"
	}
	return name
}

func freeAgentName(d *Doc, base string) string {
	name := base
	for n := 2; d.Has(Key{"agents", name}); n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	return name
}

// commandEndpoints finds each llm row that sets command with endpoint or
// auth_env, which 1.0.0 has no field for. A removed provider's row, which
// sets no command, is left by hand.
func commandEndpoints(d *Doc) []Place {
	var out []Place
	for _, name := range d.Keys(Key{"agents"}) {
		rows := Key{"agents", name, "llm"}
		for i := range d.Len(rows) {
			row := rows.Add(i)
			if !d.Has(row.Add("command")) || !d.Has(row.Add("endpoint")) && !d.Has(row.Add("auth_env")) {
				continue
			}
			out = append(out, Place{Key: row, Line: d.Line(row)})
		}
	}
	return out
}

func removeEndpoint(d *Doc, p Place) string {
	var gone []string
	for _, f := range []string{"endpoint", "auth_env"} {
		if d.Has(p.Key.Add(f)) {
			_ = d.Remove(p.Key.Add(f))
			gone = append(gone, f)
		}
	}
	return fmt.Sprintf("%s removed: an ACP harness takes neither, and its own configuration holds where it calls and its key", strings.Join(gone, " and "))
}

// removed is what spec 1.0.0 took out: the backends looprail called itself.
var removed = []string{"ollama", "openai", "openrouter", "openai-compatible", "commandcode", "goinfer"}

// removedProviders finds each llm row of a named agent that names a removed
// provider and would not load: a row that sets command, or whose provider
// is a [harnesses] table of the file, still runs.
func removedProviders(d *Doc) []Place {
	var out []Place
	for _, name := range d.Keys(Key{"agents"}) {
		rows := Key{"agents", name, "llm"}
		for i := range d.Len(rows) {
			row := rows.Add(i)
			provider, _ := d.GetString(row.Add("provider"))
			if !slices.Contains(removed, provider) || d.Has(row.Add("command")) || d.Has(Key{"harnesses", provider}) {
				continue
			}
			out = append(out, Place{
				Key:  row,
				Line: d.Line(row.Add("provider")),
				Note: fmt.Sprintf("provider %q is gone in 1.0.0: run the row on an ACP harness, such as pi or goose, and take out endpoint and auth_env", provider),
			})
		}
	}
	return out
}
