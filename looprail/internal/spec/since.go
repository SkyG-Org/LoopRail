package spec

import (
	"reflect"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// Since is when a field or a kind entered the format: the spec version, and
// the LRP that brought it in.
type Since struct {
	Version string
	LRP     int
}

// KindPlace is the key of a step kind in SinceTable, as in kind:shell.
func KindPlace(kind string) string { return "kind:" + kind }

// SinceTable holds, for every field and kind, the spec version it entered
// the format in and the LRP that brought it in. A field is keyed by its
// place, its table and its TOML key, as in step.kind or agent.model, and a
// kind by KindPlace. A file with a spec_version may use nothing whose
// version is higher. The generator fails on a field or kind with no entry
// here.
var SinceTable = sinceByLRP(map[string]map[int][]string{"0.1.0": {
	1:  {"metadata", "metadata.spec_version", "metadata.name", "metadata.description"},
	3:  {"config", "config.enable_nix"},
	4:  {"inputs", "inputs.static", "inputs.derived", "input.description", "input.default"},
	6:  {"step", "step.kind", "step.description", "step.needs", "step.cwd", "step.env", "step.provider"},
	7:  {KindPlace(KindAgent), "step.idle_limit"},
	8:  {KindPlace(KindShell), "step.run"},
	9:  {KindPlace(KindAgentGate), "step.accept"},
	10: {KindPlace(KindShellGate), "step.accept_exit"},
	11: {
		KindPlace(KindDecisionModel), "decision-models", "step.decision-model", "step.state", "step.questions",
		"step-decision-model.name", "decision-model.llm", "decision-llm.provider", "decision-llm.model",
		"question.type", "question.instructions", "question.criteria", "question.levels", "question.probabilities",
	},
	12: {KindPlace(KindHuman), "step.ask", "step.choices"},
	13: {KindPlace(KindAPI), "step.method", "step.url", "step.headers", "step.body"},
	14: {KindPlace(KindMCP), "step.command", "step.tool", "step.arguments"},
	15: {KindPlace(KindLooprail), "step.looprail", "step.override", "override.match", "override.agent"},
	16: {
		"agents", "harnesses", "step.agent", "step.brief",
		"agent.name", "agent.lifetime",
		"named-agent.lifetime", "named-agent.llm",
		"llm.provider", "llm.model", "llm.command", "llm.config",
		"harness.command",
	},
	17: {"step.outputs", "output.description", "output.default"},
	19: {"step.when"},
	20: {"step.for_each"},
	22: {"step.on_fail", "step.failover", "step.max_loops", "step.max_retries"},
	23: {"limits", "limits.agent", "limits.shell", "limits.decision-model", "limit.max_parallel"},
}, "0.2.0": {
	24: {"outputs", "looprail-output.description", "looprail-output.from"},
}, "0.3.0": {
	25: {
		"operator", "operator.enabled", "operator.agent", "operator.brief", "operator.stuck_after", "operator.budget",
		"operator-budget.max_turn_seconds", "operator-budget.max_tokens_per_investigation",
	},
}, "0.4.0": {
	26: {"step.timeout", "step.retries", "step.retry_delay"},
}, "0.5.0": {
	29: {"state", "state-value.description", "state-value.default"},
}, "0.6.0": {
	32: {"step.state_update", "state-update.set", "state-update.append"},
}, "0.7.0": {
	34: {"config.tmpdirs", "tmpdir.max_size", "tmpdir.on_full", "tmpdir.share"},
}, "1.0.0": {
	31: {"input.schema", "output.schema", "state-value.schema"},
}, "1.1.0": {
	36: {"decision-providers", "decision-provider.format", "decision-provider.endpoint", "decision-provider.auth_env", "decision-llm.endpoint"},
}, "1.1.2": {
	38: {"operator.status_every"},
}, "1.2.1": {
	40: {
		"step.input", "human-input.kind", "human-input.options", "human-input.schema", "human-input.default", "human-input.attachments",
		"human-attachment.path", "human-attachment.label",
	},
}, "1.2.2": {
	41: {KindPlace(KindWait), "step.until"},
	42: {"wait-until.file", "wait-file.path", "wait-file.delete_file"},
}, "1.2.3": {
	43: {"wait-until.command"},
}, "1.2.4": {
	44: {"wait-until.signal"},
}, "1.2.5": {
	45: {
		"wait-until.api", "wait-api.url", "wait-api.method", "wait-api.headers", "wait-api.body", "wait-api.poll",
		"wait-api.wait_status", "wait-api.fail_status", "wait-api.max_unanswered", "wait-api.done", "wait-api.fail",
		"wait-api-test.status", "wait-api-test.json", "wait-api-test.in",
	},
}, "1.2.6": {
	46: {
		"mcp-servers", "mcp-server.url", "mcp-server.headers", "mcp-server.auth",
		"mcp-auth.type", "mcp-auth.scopes", "mcp-auth.client", "mcp-client.id", "mcp-client.secret", "mcp-client.issuer",
		"step.server",
	},
}, "1.2.7": {
	47: {KindPlace(KindScript), "step.runtime", "step.script", "step.file", "runtimes", "runtime.command", "limits.script"},
}})

// sinceByLRP turns the places each LRP brought in, by the spec version
// that implemented it, into SinceTable.
func sinceByLRP(byVersion map[string]map[int][]string) map[string]Since {
	out := map[string]Since{}
	for version, byLRP := range byVersion {
		for n, places := range byLRP {
			for _, p := range places {
				out[p] = Since{Version: version, LRP: n}
			}
		}
	}
	return out
}

// placeTables names the table the fields of a place's value are keyed
// under, for a shape found in more than one place; a top-level table is
// keyed under its own place. The generator checks that Places names every
// place as its descriptions do.
var placeTables = map[string]string{
	"step":                    "step",
	"agents":                  "named-agent",
	"harnesses":               "harness",
	"decision-models":         "decision-model",
	"decision-providers":      "decision-provider",
	"inputs.static":           "input",
	"limits.agent":            "limit",
	"limits.shell":            "limit",
	"limits.script":           "limit",
	"runtimes":                "runtime",
	"limits.decision-model":   "limit",
	"step.agent":              "agent",
	"step.decision-model":     "step-decision-model",
	"step.questions":          "question",
	"step.outputs":            "output",
	"outputs":                 "looprail-output",
	"step.override":           "override",
	"named-agent.llm":         "llm",
	"decision-model.llm":      "decision-llm",
	"override.agent":          "agent",
	"operator.agent":          "agent",
	"operator.budget":         "operator-budget",
	"state":                   "state-value",
	"step.state_update":       "state-update",
	"config.tmpdirs":          "tmpdir",
	"step.input":              "human-input",
	"human-input.attachments": "human-attachment",
	"step.until":              "wait-until",
	"wait-until.file":         "wait-file",
	"wait-until.api":          "wait-api",
	"wait-api.done":           "wait-api-test",
	"wait-api.fail":           "wait-api-test",
	"mcp-servers":             "mcp-server",
	"mcp-server.auth":         "mcp-auth",
	"mcp-auth.client":         "mcp-client",
}

func placeIn(table, key string) string {
	place := key
	if table != "" {
		place = table + "." + key
	}
	return place
}

// subTable is the table the fields of a place's value are keyed under, or
// "" when they are not fields of the format.
func subTable(table, place string) string {
	if t, ok := placeTables[place]; ok {
		return t
	}
	if table == "" {
		return place
	}
	return ""
}

// fieldOf finds the field of a struct, or of what a pointer, a list or a
// map holds, whose TOML key is key. A map's own key is passed over first.
func fieldOf(t reflect.Type, key string) (reflect.StructField, bool) {
	t = structOf(t)
	if t.Kind() != reflect.Struct {
		return reflect.StructField{}, false
	}
	for i := range t.NumField() {
		if sf := t.Field(i); tomlTag(sf) == key {
			return sf, true
		}
	}
	return reflect.StructField{}, false
}

func structOf(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	return t
}

func tomlTag(sf reflect.StructField) string {
	if sf.Tag.Get("removed") != "" {
		return ""
	}
	tag, _, _ := strings.Cut(sf.Tag.Get("toml"), ",")
	if tag == "-" || !sf.IsExported() {
		return ""
	}
	return tag
}

// placeUse is one field a file sets: where it is, as step.code.agent.model,
// and its place, as agent.model.
type placeUse struct {
	field string
	place string
}

// keyPlaces lists the fields a key of the file passes through, from the
// top level down. It stops at a key that is no field, such as a variable of
// env, or a field the format does not have, which unknown-field reports.
func keyPlaces(k toml.Key) []placeUse {
	var out []placeUse
	t, table := Schema(), ""
	for i := 0; i < len(k); i++ {
		sf, ok := fieldOf(t, k[i])
		if !ok {
			break
		}
		place := placeIn(table, k[i])
		out = append(out, placeUse{field: fieldName(k[:i+1]), place: place})
		t = FieldType(sf)
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() == reflect.Map {
			t = t.Elem()
			i++
		}
		if table = subTable(table, place); table == "" {
			break
		}
	}
	return out
}

func fieldName(k toml.Key) string {
	parts := make([]string, len(k))
	for i, p := range k {
		parts[i] = tmpl.QuoteName(p)
	}
	return strings.Join(parts, ".")
}

// Places lists every place of the format a file may set a field at, sorted.
func Places() []string {
	seen := map[string]bool{}
	var walk func(t reflect.Type, table string)
	walk = func(t reflect.Type, table string) {
		t = structOf(t)
		for i := range t.NumField() {
			sf := t.Field(i)
			key := tomlTag(sf)
			if key == "" {
				continue
			}
			place := placeIn(table, key)
			if seen[place] {
				continue
			}
			seen[place] = true
			ft := FieldType(sf)
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Map {
				ft = ft.Elem()
			}
			if sub := subTable(table, place); sub != "" && structOf(ft).Kind() == reflect.Struct {
				walk(ft, sub)
			}
		}
	}
	walk(Schema(), "")
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// since checks every field and kind a file uses against the
// spec_version it declares.
func (v *validator) since() {
	declared, err := ParseVersion(v.f.SpecVersion)
	if err != nil {
		return
	}
	check := func(field, what, place string) {
		s, ok := SinceTable[place]
		if !ok {
			return
		}
		need, err := ParseVersion(s.Version)
		if err == nil && need.Compare(declared) > 0 {
			v.add(field, ruleSpecSince, what, need, declared)
		}
	}
	for _, u := range v.f.fields {
		check(u.field, "", u.place)
	}
	for _, s := range v.f.Steps {
		if _, ok := KindFields[s.Kind]; ok {
			check(s.Field+".kind", "the kind "+s.Kind+" ", KindPlace(s.Kind))
		}
	}
}

var primitiveType = reflect.TypeFor[toml.Primitive]()

// FieldType is the Go type of what a field of the format holds: its own,
// or for input, which each kind decodes on its own, a human step's input,
// whose fields the format lists. A script step's input holds any value.
func FieldType(sf reflect.StructField) reflect.Type {
	if sf.Type == primitiveType {
		return reflect.TypeFor[*HumanInput]()
	}
	return sf.Type
}
