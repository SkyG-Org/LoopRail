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

	"github.com/charmbracelet/lipgloss"
	"github.com/google/jsonschema-go/jsonschema"

	"github.com/SkyG-Org/Looprail/looprail/internal/install"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// helpSchemaVersion is the version of help --json's own shape. Its fields
// are only ever added to, and a change that removes or renames one bumps it.
const helpSchemaVersion = 1

// argument is one positional argument of a command.
type argument struct {
	name     string
	required bool
	variadic bool
	choices  []string
	about    string
}

type exitCode struct {
	code    int
	meaning string
}

// commandDetail is what help --json says of a command beyond its help
// text and its flag set: its arguments, the flags that go together, its
// exit codes and the shape of its --json output.
type commandDetail struct {
	arguments []argument
	// conflicts holds sets of flags of which a call passes at most one.
	conflicts [][]string
	// requires maps a flag to the flags it needs one of.
	requires   map[string][]string
	deprecated []string
	exits      []exitCode
	// output is the JSON Schema of what --json prints.
	output func() (*jsonschema.Schema, error)
}

var (
	exitsDone = []exitCode{
		{0, "Done."},
		{2, "The invocation was wrong, or a folder that exists could not be read."},
	}
	exitsQuiet = []exitCode{
		{0, "Done, even on an error, which prints nothing."},
		{2, "The invocation was wrong."},
	}
	exitsRun = []exitCode{
		{0, "Every step passed or was skipped."},
		{1, "A step failed and the file sent it nowhere else."},
		{2, "The invocation or the file was wrong, no mode was picked at the prompt, or the run could not start."},
		{130, "A person cancelled the run before any step: at the offer to update a looprail of an older spec major, at the confirmation of --web, --web2 or --tui, or at its inputs, on the page, in the terminal UI or with a --std inputs reply that has \"cancel\": true."},
	}
)

// commandDetails holds every command of commandGroups, by name.
var commandDetails = map[string]commandDetail{
	"run": {
		arguments: []argument{
			{name: "looprail", about: "A looprail file, or a name: an argument with no folder, no .toml or .json ending and no such file here, found by file name or name in the project's and your home's .agents/looprails. - or none reads stdin, which the looprail then uses up, so with --std nothing can answer."},
			{name: "inputs-json", about: "The looprail's inputs as a JSON object. A lone argument that starts with { is the inputs, and the looprail comes from stdin. Flags and the two arguments come in any order."},
		},
		conflicts: [][]string{{"web", "web2", "tui", "std", "detach"}, {"continue", "fresh"}, {"continue", "migrate"}, {"offer-migrate", "migrate"}, {"offer-migrate", "yes"}, {"offer-migrate", "unattended"}, {"offer-migrate", "continue"}},
		requires:  map[string][]string{"addr": {"web", "web2"}, "force": {"continue"}, "redo": {"continue"}, "offer-migrate": {"std"}, "stop-with-parent": {"std"}},
		exits:     exitsRun,
	},
	"runs": {
		exits:  exitsDone,
		output: outputOf[[]runInfo],
	},
	"runs resume": {
		arguments: []argument{{name: "run", about: "The run's name or a prefix of it. At a terminal, picked from the runs table when left out. Needed with --std."}},
		conflicts: [][]string{{"web", "web2", "tui", "std", "detach"}},
		requires:  map[string][]string{"addr": {"web", "web2"}, "stop-with-parent": {"std"}},
		exits: []exitCode{
			exitsRun[0], exitsRun[1],
			{2, "The invocation was wrong, no resumable run matched, no mode was picked at the prompt, or the run could not continue, as when its looprail changed without --force, or the looprail, or one it runs, declares an older spec major, which run --fresh starts over."},
			{130, "A person declined the run's inputs, before any step."},
		},
	},
	"status": {
		arguments: []argument{{name: "run", about: "A run folder, or the id of a run under --project. Needed when --dir is not given."}},
		conflicts: [][]string{{"json", "watch", "web", "web2"}},
		requires:  map[string][]string{"addr": {"web", "web2"}},
		exits: []exitCode{
			{0, "Printed the run, or with --watch, --web or --web2, the run passed."},
			{1, "With --watch, --web or --web2, the run failed or its process died."},
			{2, "The invocation was wrong, or the run folder could not be read."},
			{130, "Ctrl-C stopped watching. The run goes on."},
		},
		output: outputOf[statusReport],
	},
	"answer": {
		arguments: []argument{
			{name: "run", required: true, about: "A run folder, or the id of a run under --project."},
			{name: "action", about: "One of the question's choices, such as retry, skip, stop, feedback or fix; for a step's agent's question, yes or no for a confirm, an option id for a choice, or decline, which leaves the answer to the agent. Needed unless --text or --value gives the answer. Not with --value."},
			{name: "text", about: "The text that goes with the action: a retry's or feedback's text, or the edited command or brief of a fix. Not with --text."},
		},
		exits: []exitCode{
			{0, "The run took the answer and recorded it."},
			{1, "Nothing was answered: no process runs the run, nothing waits, the id is not open, or more than one question waits and --id was left out. Or the question does not offer the action, --value is null or not JSON, or the run refused the answer, such as a value of the wrong kind; it still waits."},
			{2, "The invocation was wrong, or the run folder could not be found or read."},
		},
	},
	"ask": {
		arguments: []argument{
			{name: "run", required: true, about: "A run folder, or the id of a run under --project."},
			{name: "question", required: true, variadic: true, about: "The question to the operator. Words after the run are joined with spaces."},
		},
		exits: []exitCode{
			{0, "The operator answered, and the answer was printed."},
			{1, "No answer: the run's looprail has no enabled operator, or the operator failed or gave no answer."},
			{2, "The invocation was wrong, or the run folder could not be found or read."},
		},
	},
	"reflect": {
		arguments: []argument{{name: "run", required: true, about: "A run folder, or the id of a run under --project. The run must have ended."}},
		exits: []exitCode{
			{0, "The operator reflected, and the reflection was printed."},
			{1, "No reflection: the run is still going, its looprail has no enabled operator, or the operator failed or wrote none."},
			{2, "The invocation was wrong, or the run folder could not be found or read."},
		},
	},
	"list": {
		exits: []exitCode{
			{0, "Done, or the run the table started in the terminal UI or on the page passed, or started detached."},
			{1, "The run the table started failed."},
			{2, "The invocation was wrong, a folder that exists could not be read, or the run the table started could not start."},
			{130, "A person cancelled the run the table started, before any step."},
		},
		output: outputOf[catalog.Listing],
	},
	"validate": {
		arguments: []argument{{name: "looprail", required: true, about: "The looprail file to check, with every looprail it runs."}},
		exits: []exitCode{
			{0, "The file and every file it runs are valid."},
			{2, "The file or a file it runs is not valid, or the invocation was wrong."},
		},
		output: outputOf[catalog.Validation],
	},
	"render": {
		arguments: []argument{{name: "looprail", about: "A looprail file, or a folder of looprails. The project's .agents/looprails when left out."}},
		conflicts: [][]string{{"raw", "out"}},
		exits: []exitCode{
			{0, "The page was written, printed or served. For a folder, at least one looprail rendered."},
			{1, "The page could not be written, printed or served."},
			{2, "The invocation was wrong, the looprail did not load, or no looprail of the folder rendered."},
		},
	},
	"doctor": {
		arguments: []argument{{name: "looprail", about: "The looprail whose harnesses and models to check. The harnesses on PATH when left out, which --set needs."}},
		exits: []exitCode{
			{0, "Every harness and model checked out."},
			{1, "A harness or model failed, or the config file cannot be used."},
			{2, "The invocation or the file was wrong."},
		},
		output: outputOf[doctorReport],
	},
	"migrate": {
		arguments: []argument{{name: "looprail", required: true, about: "A looprail file, with every looprail its looprail steps run, or a folder, with every looprail file under it."}},
		exits: []exitCode{
			{0, "Nothing is left by hand: every file is at the target, or can be updated to it, and loads."},
			{1, "A step is left by hand, or a file does not load once updated."},
			{2, "The invocation was wrong, a file could not be read, planned or written, a file is of a spec above the target, or the folder holds no looprail file."},
		},
		output: outputOf[migrate.Result],
	},
	"spec": {
		arguments: []argument{{name: "page", about: "A page of the format, such as kinds/api. The index when left out. Not with --all, --json or --std."}},
		conflicts: [][]string{{"json", "all", "std"}},
		exits: []exitCode{
			{0, "Printed."},
			{1, "It could not print."},
			{2, "No such page, or the invocation was wrong."},
		},
		output: func() (*jsonschema.Schema, error) {
			return &jsonschema.Schema{
				Ref:         "https://json-schema.org/draft/2020-12/schema",
				Description: "The looprail file format, or with --std the --std protocol's lines, as a JSON Schema.",
			}, nil
		},
	},
	"install": {
		exits: []exitCode{
			{0, "Every file was written or already right; with --check, the install is current or there is none."},
			{1, "A file could not be merged or removed; with --check, the install is outdated."},
			{2, "The invocation was wrong."},
		},
		output: outputOf[install.Report],
	},
	"mcp": {
		deprecated: []string{"max-concurrent-runs"},
		exits: []exitCode{
			{0, "Stdin ended."},
			{1, "The session failed."},
			{2, "The invocation was wrong."},
		},
	},
	"statusline":         {exits: exitsQuiet},
	"hook post-tool-use": {exits: exitsQuiet},
	"config": {
		arguments: []argument{
			{name: "action", choices: configSubcommands, about: "list, the default, prints every setting; get one value; set and unset change the file; path prints where it is; edit opens the settings at a terminal."},
			{name: "key", about: "With get, set, unset and edit, a setting such as notify.events or global_limits.agent, as config list names it."},
			{name: "value", about: "With set, the value, checked as the setting's flag checks it: true or false, a whole number of at least 1 for a global limit, or text; set refuses an empty notify.events or notify.command."},
		},
		exits: []exitCode{
			{0, "Done."},
			{1, "It could not write the file."},
			{2, "The invocation, the key or the value was wrong, or the config file cannot be used: other users can read or write it, it does not parse, or it is managed and the action writes."},
		},
		output: outputOf[configReport],
	},
	"completion": {
		arguments: []argument{{name: "shell", required: true, choices: completionShells, about: "The shell whose completion script to print."}},
		exits: []exitCode{
			{0, "Printed the script."},
			{2, "The shell was missing or is not one of bash, zsh and fish."},
		},
	},
	"telemetry": {
		arguments: []argument{{name: "action", required: true, choices: []string{"off", "on", "status", "show"}, about: "off or on turns telemetry off or on, status says whether it is on and why, and show prints the queued events."}},
		exits: []exitCode{
			{0, "Done."},
			{1, "It could not write its switch."},
			{2, "The action or a flag was missing or wrong, or the config file cannot be used."},
		},
	},
	"notify": {
		arguments: []argument{
			{name: "action", required: true, choices: []string{"on", "off", "detail", "command", "status", "test"}, about: "on or off turns notifications on or off, detail on or off adds or takes away the first line of a question or an error, command sets, clears or shows the notify command, status says how they stand, and test sends a sample."},
			{name: "value", about: "With on, the events: comma-separated event keys and the groups needs-input, error and done, with default, all and -key; the default events when left out. With detail, on or off. With command, set and the command, clear, or show."},
		},
		exits: []exitCode{
			{0, "Done."},
			{1, "It could not write its switch, or test sent nothing or the notify command failed."},
			{2, "The action, an event or a flag was missing or wrong, or the config file cannot be used."},
		},
		output: outputOf[notifyStatus],
	},
	"version": {exits: []exitCode{
		{versionCurrent, "Printed; with --check, this build is the latest release or newer, or no release build."},
		{versionOutdated, "With --check, a newer release is out."},
		{versionUncheckable, "The invocation was wrong, or --check could not reach GitHub or read its answer."},
	}},
}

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

// cutJSONFlag takes --json out of args, and says whether it was there.
func cutJSONFlag(args []string) ([]string, bool) {
	rest := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--json" || a == "-json" })
	return rest, len(rest) < len(args)
}

// HelpDocument is what help --json prints: every command, in the order of
// the overview.
func HelpDocument(ctx context.Context) (HelpDoc, error) {
	return helpDocument(ctx, "")
}

// helpDocument holds every command, or only the one name names.
func helpDocument(ctx context.Context, name string) (HelpDoc, error) {
	doc := HelpDoc{SchemaVersion: helpSchemaVersion, Version: version, SpecVersion: spec.Version, Commands: []CommandDoc{}}
	for _, g := range commandGroups {
		for _, c := range g.commands {
			if name != "" && c.name != name {
				continue
			}
			d, err := describeCommand(ctx, g.title, c)
			if err != nil {
				return doc, err
			}
			doc.Commands = append(doc.Commands, d)
		}
	}
	return doc, nil
}

// helpJSON prints every command, or the one args names, as JSON.
func helpJSON(ctx context.Context, args []string, stdout io.Writer) int {
	name := strings.Join(args, " ")
	doc, err := helpDocument(ctx, name)
	if err != nil {
		return printJSON(stdout, helpError{Error: err.Error(), Commands: commandNames()}, 1)
	}
	if len(doc.Commands) == 0 {
		return printJSON(stdout, helpError{Error: fmt.Sprintf("%q is not a command", name), Commands: commandNames()}, 2)
	}
	return printJSON(stdout, doc, 0)
}

// cliSchema is what help --json prints for command, and for every command
// when it is empty: the MCP server's CLI tool and resource. A command that
// does not exist is an error that lists the commands.
func cliSchema(ctx context.Context, command string) (string, error) {
	var b strings.Builder
	if helpJSON(ctx, strings.Fields(command), &b) == 0 {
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

func commandNames() []string {
	var out []string
	for _, g := range commandGroups {
		for _, c := range g.commands {
			out = append(out, c.name)
		}
	}
	return out
}

// flagSink is the output a command's flag set is made with to have --help
// hand it the flag set instead of printing its help.
type flagSink struct{ fs *flag.FlagSet }

func (*flagSink) Write(p []byte) (int, error) { return len(p), nil }

// commandFlags is the flag set the command name parses its arguments with,
// or nil for a command with none. It runs the command with --help, which
// every command stops at before it does anything.
func commandFlags(ctx context.Context, name string) *flag.FlagSet {
	sink := &flagSink{}
	dispatch(ctx, processEnviron(), append(strings.Fields(name), "--help"), strings.NewReader(""), io.Discard, sink, &telemetry.CommandEvent{})
	return sink.fs
}

func describeCommand(ctx context.Context, group string, c command) (CommandDoc, error) {
	detail := commandDetails[c.name]
	fs := commandFlags(ctx, c.name)
	d := CommandDoc{
		Name:        c.name,
		Group:       group,
		Summary:     c.summary,
		Description: strings.Join(c.details, " "),
		Details:     nonNil(c.details),
		Example:     c.example,
		Usage:       usageLine(c, fs != nil && hasFlags(fs), lipgloss.NewStyle()),
		Arguments:   []ArgumentDoc{},
		Flags:       []FlagDoc{},
		ExitCodes:   []ExitDoc{},
	}
	for _, a := range detail.arguments {
		d.Arguments = append(d.Arguments, ArgumentDoc{Name: a.name, Required: a.required, Variadic: a.variadic, Choices: nonNil(a.choices), Description: a.about})
	}
	if fs != nil {
		fs.VisitAll(func(f *flag.Flag) { d.Flags = append(d.Flags, describeFlag(f, detail)) })
	}
	for _, e := range detail.exits {
		d.ExitCodes = append(d.ExitCodes, ExitDoc{Code: e.code, Meaning: e.meaning})
	}
	if detail.output != nil {
		s, err := detail.output()
		if err != nil {
			return d, fmt.Errorf("the --json output of %s: %w", c.name, err)
		}
		s.Schema = "https://json-schema.org/draft/2020-12/schema"
		s.ID = "urn:looprail:json-output:" + strings.ReplaceAll(c.name, " ", "-")
		d.JSONOutput = s
	}
	return d, nil
}

func describeFlag(f *flag.Flag, detail commandDetail) FlagDoc {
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
	for _, set := range detail.conflicts {
		if slices.Contains(set, f.Name) {
			for _, other := range set {
				if other != f.Name {
					conflicts = append(conflicts, "--"+other)
				}
			}
		}
	}
	requires := []string{}
	for _, r := range detail.requires[f.Name] {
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
		Deprecated:    slices.Contains(detail.deprecated, f.Name),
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
	if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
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
