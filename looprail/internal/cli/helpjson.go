package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

// helpSchemaVersion is the version of help --json's own shape. Its fields
// are only ever added to, and a change that removes or renames one bumps it.
const helpSchemaVersion = 1

// The JSON help --json prints, which HelpDocument returns. Fields are only
// ever added.
type (
	HelpDoc struct {
		SchemaVersion int          `json:"schema_version"`
		Version       string       `json:"version"`
		SpecVersion   string       `json:"spec_version"`
		Commands      []CommandDoc `json:"commands"`
	}

	CommandDoc struct {
		Name    string `json:"name"`
		Group   string `json:"group"`
		Summary string `json:"summary"`
		// Description is the details joined into one paragraph.
		Description string   `json:"description"`
		Details     []string `json:"details"`
		// Example is a call of the command.
		Example   string        `json:"example"`
		Usage     string        `json:"usage"`
		Arguments []ArgumentDoc `json:"arguments"`
		Flags     []FlagDoc     `json:"flags"`
		ExitCodes []ExitDoc     `json:"exit_codes"`
		// JSONOutput is the JSON Schema of what --json prints, and null for
		// a command with no --json.
		JSONOutput *jsonschema.Schema `json:"json_output"`
		// Aliases are the old paths that still call the command until a
		// date, or that were removed and only say what replaced them.
		Aliases []AliasDoc `json:"aliases"`
		// ReplacedBy is the command that replaces this one, and empty for
		// none.
		ReplacedBy string `json:"replaced_by"`
	}

	AliasDoc struct {
		// Name is the old path, such as runs resume.
		Name string `json:"name"`
		// Until is the date, YYYY-MM-DD, it works until.
		Until   string `json:"until"`
		Removed bool   `json:"removed"`
	}

	ArgumentDoc struct {
		Name        string   `json:"name"`
		Required    bool     `json:"required"`
		Variadic    bool     `json:"variadic"`
		Choices     []string `json:"choices"`
		Description string   `json:"description"`
	}

	FlagDoc struct {
		Name string `json:"name"`
		// Value is the value's type: bool, string or int.
		Value string `json:"value"`
		// ValueName names the value in the usage, and is empty for a bool.
		ValueName string `json:"value_name"`
		// ValueCount is how many arguments the flag takes after it: 0 for a
		// bool, 2 for --set's step and settings, and 1 otherwise. Its
		// first value may also follow an = in the flag itself.
		ValueCount int `json:"value_count"`
		// ValueNames names each of those arguments.
		ValueNames []string `json:"value_names"`
		// ValueOptional is set for a flag that stands alone, with a
		// value_count of 0, and takes its value, value_name, only after an
		// = in the flag itself, as --stop-with-parent=30s.
		ValueOptional bool     `json:"value_optional"`
		Repeatable    bool     `json:"repeatable"`
		Default       any      `json:"default"`
		Description   string   `json:"description"`
		ConflictsWith []string `json:"conflicts_with"`
		// Requires is the flags this one needs one of.
		Requires   []string `json:"requires"`
		Deprecated bool     `json:"deprecated"`
	}

	ExitDoc struct {
		Code    int    `json:"code"`
		Meaning string `json:"meaning"`
	}

	helpError struct {
		Error    string   `json:"error"`
		Commands []string `json:"commands"`
	}
)

// HelpDocument is what help --json prints: every command, in the order of
// the overview.
func HelpDocument(context.Context) (HelpDoc, error) {
	return helpDocument("")
}

// helpDocument holds every listed command, or only the node whose path name
// is: as help names it, that may be a hidden one, or one that only holds
// its children.
func helpDocument(name string) (HelpDoc, error) {
	doc := HelpDoc{SchemaVersion: helpSchemaVersion, Version: version, SpecVersion: spec.Version, Commands: []CommandDoc{}}
	nodes := listedCommands()
	if name != "" {
		nodes = nil
		if n := commandNode(name); n != nil {
			nodes = []*node{n}
		}
	}
	for _, n := range nodes {
		d, err := describeCommand(n)
		if err != nil {
			return doc, err
		}
		doc.Commands = append(doc.Commands, d)
	}
	return doc, nil
}

// helpJSON prints every command, or the one args names, as JSON.
func helpJSON(args []string, stdout io.Writer) int {
	name := strings.Join(args, " ")
	if n := helpTarget(args); n != nil {
		name = n.path
	}
	doc, err := helpDocument(name)
	if err != nil {
		return printJSON(stdout, helpError{Error: err.Error(), Commands: commandNames()}, 1)
	}
	if len(doc.Commands) == 0 {
		return printJSON(stdout, helpError{Error: fmt.Sprintf("%q is not a command", strings.Join(args, " ")), Commands: commandNames()}, 2)
	}
	return printJSON(stdout, doc, 0)
}

// cliSchema is what help --json prints for command, and for every command
// when it is empty: the MCP server's CLI tool and resource. A command that
// does not exist is an error that lists the commands.
func cliSchema(_ context.Context, command string) (string, error) {
	var b strings.Builder
	if helpJSON(strings.Fields(command), &b) == 0 {
		return b.String(), nil
	}
	var e helpError
	if err := json.Unmarshal([]byte(b.String()), &e); err != nil {
		return "", err
	}
	return "", fmt.Errorf("%s; the commands are %s", e.Error, strings.Join(e.Commands, ", "))
}

func printJSON(w io.Writer, v any, code int) int {
	b, _ := json.MarshalIndent(v, "", "  ")
	w.Write(append(b, '\n'))
	return code
}

func describeCommand(n *node) (CommandDoc, error) {
	fs := n.flagSet()
	d := CommandDoc{
		Name:        n.path,
		Group:       n.groupName(),
		Summary:     n.summary,
		Description: strings.Join(n.details, " "),
		Details:     nonNil(n.details),
		Example:     n.example,
		Usage:       usageLine(n),
		Arguments:   []ArgumentDoc{},
		Flags:       []FlagDoc{},
		ExitCodes:   []ExitDoc{},
		Aliases:     []AliasDoc{},
		ReplacedBy:  n.replacedBy,
	}
	for _, a := range n.arguments {
		d.Arguments = append(d.Arguments, ArgumentDoc{Name: a.name, Required: a.required, Variadic: a.variadic, Choices: nonNil(a.choices), Description: a.about})
	}
	fs.VisitAll(func(f *flag.Flag) { d.Flags = append(d.Flags, describeFlag(f, n)) })
	for _, e := range n.exits {
		d.ExitCodes = append(d.ExitCodes, ExitDoc{Code: e.code, Meaning: e.meaning})
	}
	for _, a := range n.aliases {
		d.Aliases = append(d.Aliases, AliasDoc{Name: a.path, Until: a.until, Removed: a.removed})
	}
	if n.output != nil {
		s, err := n.output()
		if err != nil {
			return d, fmt.Errorf("the --json output of %s: %w", n.path, err)
		}
		s.Schema = "https://json-schema.org/draft/2020-12/schema"
		s.ID = "urn:looprail:json-output:" + strings.ReplaceAll(n.path, " ", "-")
		d.JSONOutput = s
	}
	return d, nil
}

func describeFlag(f *flag.Flag, n *node) FlagDoc {
	valueName, text := flagUsage(f)
	typ, def := flagValue(f)
	names := []string{valueName}
	optional := optionalValue(f)
	switch {
	case optional:
		names = []string{}
	case typ == "bool":
		valueName, names = "", []string{}
	case f.Name == setName:
		names = strings.Fields(valueName)
	}
	conflicts := []string{}
	for _, set := range n.conflicts {
		if slices.Contains(set, f.Name) {
			for _, other := range set {
				if other != f.Name {
					conflicts = append(conflicts, "--"+other)
				}
			}
		}
	}
	requires := []string{}
	for _, r := range n.requires[f.Name] {
		requires = append(requires, "--"+r)
	}
	return FlagDoc{
		Name:          "--" + f.Name,
		Value:         typ,
		ValueName:     valueName,
		ValueCount:    len(names),
		ValueNames:    names,
		ValueOptional: optional,
		Repeatable:    strings.Contains(f.Usage, "(repeatable)"),
		Default:       def,
		Description:   text,
		ConflictsWith: conflicts,
		Requires:      requires,
		Deprecated:    slices.Contains(n.deprecated, f.Name),
	}
}

// optionalValue says f stands alone and takes its value only after an =.
func optionalValue(f *flag.Flag) bool {
	_, ok := f.Value.(interface{ optionalValue() })
	return ok
}

// flagValue is the type of f's value and its default.
func flagValue(f *flag.Flag) (string, any) {
	if optionalValue(f) {
		return "string", f.DefValue
	}
	if isBoolFlag(f) {
		v, _ := strconv.ParseBool(f.DefValue)
		return "bool", v
	}
	g, ok := f.Value.(flag.Getter)
	if !ok {
		return "string", f.DefValue
	}
	if _, ok := g.Get().(int); ok {
		n, _ := strconv.Atoi(f.DefValue)
		return "int", n
	}
	return "string", f.DefValue
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// loadErrorRef stands for catalog.LoadError, which holds itself, in the
// schemas: each schema that uses it defines it under $defs.
const loadErrorRef = "#/$defs/load_error"

// outputOf is the JSON Schema of T as encoding/json writes it. Fields may
// be added later, so it leaves additional properties open.
func outputOf[T any]() (*jsonschema.Schema, error) {
	ref := &jsonschema.Schema{Ref: loadErrorRef}
	opts := &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[[]catalog.LoadError](): {Type: "array", Items: ref},
		// help --json holds JSON Schemas, which hold themselves.
		reflect.TypeFor[jsonschema.Schema](): {Type: "object"},
	}}
	s, err := jsonschema.For[T](opts)
	if err != nil {
		return nil, err
	}
	if b, _ := json.Marshal(s); strings.Contains(string(b), loadErrorRef) {
		le, err := jsonschema.For[catalog.LoadError](opts)
		if err != nil {
			return nil, err
		}
		s.Defs = map[string]*jsonschema.Schema{"load_error": le}
	}
	walkSchema(s, openProperties)
	walkSchema(s, arraysNotNull)
	return s, nil
}

// walkSchema calls fn on s and then on every schema under it that outputOf
// builds: its additional properties, items, properties and $defs.
func walkSchema(s *jsonschema.Schema, fn func(*jsonschema.Schema)) {
	if s == nil {
		return
	}
	fn(s)
	walkSchema(s.AdditionalProperties, fn)
	walkSchema(s.Items, fn)
	for _, p := range s.Properties {
		walkSchema(p, fn)
	}
	for _, d := range s.Defs {
		walkSchema(d, fn)
	}
}

// openProperties drops an additionalProperties: false.
func openProperties(s *jsonschema.Schema) {
	if a := s.AdditionalProperties; a != nil && a.Not != nil && reflect.ValueOf(*a.Not).IsZero() {
		s.AdditionalProperties = nil
	}
}

// arraysNotNull turns the ["null", "array"] jsonschema.For gives a slice
// into "array". Every command's --json prints a list it has nothing in as
// [], or leaves it out when it is omitempty, and never prints null for it.
func arraysNotNull(s *jsonschema.Schema) {
	if slices.Equal(s.Types, []string{"null", "array"}) {
		s.Type, s.Types = "array", nil
	}
}
