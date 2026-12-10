package mcpserver

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

// Tool is one MCP tool, with the arguments its handler reads.
type Tool struct {
	Name string `json:"name"`
	// Summary is the one sentence the server sends as the tool's
	// description.
	Summary string   `json:"summary"`
	Details []string `json:"details,omitempty"`
	Example string   `json:"example,omitempty"`
	Args    []Arg    `json:"args,omitempty"`
}

// Arg is one argument of a tool, taken from the handler's input struct.
type Arg struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	What     string `json:"what"`
	Required bool   `json:"required,omitempty"`
}

// Resource is one MCP resource.
type Resource struct {
	URI         string `json:"uri"`
	Description string `json:"description"`
}

// State is one run state the tools report.
type State struct {
	Name    string `json:"name"`
	Meaning string `json:"meaning"`
}

type toolSpec struct {
	summary string
	details []string
	example string
	in      any
	add     func(s *mcp.Server, h *handlers, name, desc string)
}

// toolSpecs is the tool list New registers and Catalog documents. The
// arguments come from the handler input, so a new field shows up here. What
// an argument means is said once, in its jsonschema tag.
func toolSpecs() []toolSpec {
	return []toolSpec{
		{"Load a looprail and every looprail it runs, and list what is wrong with each, naming the field.",
			[]string{"The same as looprail validate."},
			`{"file":".agents/looprails/release.toml"}`, validateIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.validate)
			}},
		{"List the looprails in .agents/looprails of the project and of the home directory, with their inputs.",
			[]string{
				"Prints the list as text: each looprail as its name, scope and file, with its description, its inputs and its steps.",
				"A file that does not load is listed with its errors, and a name more than one file has as a clash.",
				"The list also comes back as JSON.",
			},
			`{"scope":"all"}`, listIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.list)
			}},
		{"Start a run of a looprail, wait a few seconds for its first change, and answer with its run_id and status.",
			[]string{
				"The status is data: the steps to show the user in the way that suits them, what the run waits for, and the call to make next.",
				"It never waits for the run to finish: the run goes on after the answer.",
				"When inputs are missing or wrong the run is awaiting_inputs, and its pending request carries the input form's schema.",
				"A client that sends a progressToken gets progress notifications while it waits.",
			},
			`{"file":".agents/looprails/release.toml","inputs":{"version":"1.4.0"},"wait_seconds":5}`, startIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.start)
			}},
		{"Continue a cancelled, failed or interrupted run from its checkpoint, in its own run folder.",
			nil,
			`{"run_id":"release-3f9a01c2"}`, resumeIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.resume)
			}},
		{"Stop a run: interrupt its process and everything it started, and keep its checkpoint so resume_looprail can continue it.",
			nil,
			`{"run_id":"release-3f9a01c2"}`, cancelIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.cancel)
			}},
		{"Report one run, or every run the server knows, and the call to make next.",
			[]string{
				"With no run_id it lists the runs, each in short. With step, it also lists the files that step read and edited and the commands it ran.",
				"A foreign run, which another process runs, such as looprail run --detach, is only reported: only that process can answer, cancel or resume it.",
				"The answer is data: the state, the steps with their times, models, tokens and summaries, pending and next, the call to make next. Show it to the user in the way that suits them.",
				"operator.status holds the operator's latest status update, with its estimate in words and its confidence.",
				"Its last block holds the line looprail-run: <id> <state> <done>/<total> and the run's cursor, which since takes.",
				"A client that sends a progressToken gets progress notifications while it waits, and the guide has the rest.",
			},
			`{"run_id":"release-3f9a01c2","since":41,"wait_for":"step","wait_seconds":10}`, statusIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.status)
			}},
		{"Report a run's events as JSON, oldest first, with its static inputs and status.",
			[]string{
				"Its cursor is the number of the last event it gives, which after takes on the next call.",
				"dropped counts the events after the cursor that the server no longer keeps.",
			},
			`{"run_id":"release-3f9a01c2","after":120,"limit":50}`, eventsIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.events)
			}},
		{"Answer a run's pending request: its input form, a question, or a checkpoint.",
			[]string{
				"An answer the run refuses, such as values of the wrong shape, is an error that says why, and the question still waits.",
				"A client that sends only text or action still answers a text, confirm or choice question.",
				"A question the operator responded to carries its recommended answer, and an agent's question its proposal.",
				"The status gives the call that answers with that answer or proposal, and only a person decides to make it.",
			},
			`{"run_id":"release-3f9a01c2","id":"q2","action":"skip"}`, provideIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.provide)
			}},
		{"Send a signal that releases or fails a wait on until.signal, from outside the run, and answer with what became of it.",
			[]string{
				"A waiting step takes the first signal: a release passes it, and a failure fails it with the message as its reason.",
				"A stopped run keeps it for a step that was waiting when it stopped, applied on resume; a later one replaces it.",
				"A refused signal is an error that says why, and changes nothing.",
				"early true marks a refused signal sent before the step waits, which is not kept: send it again until it is taken.",
				"It works on any run the server reports, a foreign one too, as looprail runs signal does.",
			},
			`{"run_id":"release-3f9a01c2","step":"ci","fail":true,"message":"The tests failed."}`, signalIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.signal)
			}},
		{"Ask the operator of a running or ended run something, such as what is going on, and answer with what it says.",
			[]string{
				"The run's looprail must enable an operator.",
				"While the run goes, its own operator answers in its live session, after the turn it is taking.",
				"Once the run ended, the operator is opened on the run folder for the answer.",
				"The answer is also written to operator/answers/<n>.md in the run folder.",
				"The operator only answers: it never answers the run's questions, cancels or resumes on its own.",
			},
			`{"run_id":"release-3f9a01c2","question":"What is going on?"}`, askIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.askOperator)
			}},
		{"Have the operator of a run that ended look back at it, and answer with its reflection.",
			[]string{
				"The reflection holds a table per step (time, loops, retries, tokens), what went well, what was slow or broke, and the fix steps worth keeping in the file.",
				"It proposes changes to the looprail and its briefs as a diff, and such a change takes a new run, since a resume is refused once the file changed.",
				"It is refused while the run goes, and needs the run's looprail to enable an operator.",
				"The reflection is also written to operator/reflection.md, and operator.reflect is recorded in the run's log.",
				"It needs no git and opens no pull request.",
			},
			`{"run_id":"release-3f9a01c2"}`, runIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.reflect)
			}},
		{"Show the active runs, the steps of each kind running in your home against their kind limits, and the limit slots the runs hold.",
			[]string{
				"The kinds are agent, shell, mcp and api.",
				"Per limit key it gives the slots in use and waiting, summed and per run, with each run's own max_parallel.",
			},
			"", struct{}{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.capacity)
			}},
		{"Return the looprail file format, its index or one of its pages.",
			[]string{
				"The index says what a looprail is, shows a first looprail, and names every page with the value of page that returns it and its resource.",
				"The index is the resource " + SpecURI + ", and each page the same text as the resource " + SpecURI + "/<page>.",
				"A page that does not exist is an error that lists the pages.",
			},
			`{"page":"kinds/api"}`, specIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.spec)
			}},
		{"Return the guide to running, writing, updating, stopping and resuming looprails, the same text as the resource " + GuideURI + ".",
			nil,
			"", struct{}{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.guide)
			}},
		{"Return the migration guides that move a looprail onto the spec this looprail reads.",
			[]string{
				"With file, the guides follow that file's plan: each file it reaches with its counts, the automatic steps migrate_looprail makes, and each place left by hand with its line and guide step.",
				"It does not load the file, so it works on one that does not load.",
				"With from and to, it gives the guides between those versions, and with nothing, the index of guides.",
				"Each guide is the resource " + SpecURI + "/migrations/<version>.",
				"The answer ends with the call to make next.",
			},
			`{"file":".agents/looprails/release.toml"}`, migrationIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.migration)
			}},
		{"Move a looprail of an older spec major, and every looprail it runs, onto the spec this looprail reads, by the automatic steps of the migration guides.",
			[]string{
				"The answer gives each file's diff, or what changed once written, and each place left by hand with its line and guide step.",
				"Writing keeps a copy of a file git does not track, as <file>.<version>.bak.",
				"After a write, the call to make next is validate_looprail.",
			},
			`{"file":".agents/looprails/release.toml","write":false}`, migrateIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.migrateFile)
			}},
		{"Return the looprail CLI as JSON, the same as looprail help --json prints.",
			[]string{
				"It gives each command's arguments, flags, exit codes and the JSON Schema of its --json output.",
				"A command that does not exist is an error that lists the commands.",
				"Every command is the resource " + CLIURI + ".",
			},
			`{"command":"runs resume"}`, cliIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.cli)
			}},
	}
}

var toolNames = []string{
	"validate_looprail", "list_looprails", "start_looprail", "resume_looprail", "cancel_looprail",
	"get_looprail_status", EventsTool, "provide_looprail_input", "signal_looprail", "ask_operator", "reflect", "get_looprail_capacity", "get_looprail_file_spec", "get_looprail_guide",
	"get_looprail_migration", "migrate_looprail", "get_looprail_cli",
}

const (
	guideDesc = "How to run, write, update, stop and resume a looprail."
	cliDesc   = "Every command of the looprail command line as JSON: its arguments, flags, exit codes and the shape of its --json output."
)

// Resources the server serves: the guide, the command line, the spec's
// index and each page of the spec.
func Resources() []Resource {
	out := []Resource{{GuideURI, guideDesc}, {CLIURI, cliDesc}}
	for _, p := range lrinfo.SpecPages() {
		out = append(out, Resource{SpecPageURI(p.Name), p.Title + ": " + p.Summary})
	}
	return out
}

// States are the run states the tools report. A state added to the supervisor
// without a line here fails the catalog test.
func States() []State {
	return []State{
		{string(supervisor.AwaitingInputs), "The run waits for its inputs. Nothing has run."},
		{string(supervisor.Running), "Steps are running, and nothing waits for an answer."},
		{string(supervisor.NeedsInput), "A step asks a person a question, or the run asks whether to continue from a checkpoint."},
		{string(supervisor.Waiting), "Every step at work is a wait step waiting on its condition, listed under waiting, and nothing waits for an answer. No answer ends a wait."},
		{string(supervisor.Passed), "Every step passed or was skipped."},
		{string(supervisor.Failed), "A step failed, the file was not valid, or the run could not start. The last output says why."},
		{string(supervisor.Cancelled), "cancel_looprail, the client closing, or a stop signal from outside stopped it. Its checkpoint is kept."},
		{string(supervisor.Interrupted), "Its process stopped before it finished and left a checkpoint. It is never started again on its own."},
	}
}

// Catalog is the tool list, with each tool's arguments read from its handler.
func Catalog() ([]Tool, error) {
	specs := toolSpecs()
	if len(specs) != len(toolNames) {
		return nil, fmt.Errorf("mcp: %d tools and %d names", len(specs), len(toolNames))
	}
	out := make([]Tool, len(specs))
	for i, spec := range specs {
		args, err := argsOf(spec.in)
		if err != nil {
			return nil, fmt.Errorf("mcp: %s: %w", toolNames[i], err)
		}
		if spec.example != "" {
			if err := checkExample(spec.example, spec.in); err != nil {
				return nil, fmt.Errorf("mcp: %s example: %w", toolNames[i], err)
			}
		}
		out[i] = Tool{Name: toolNames[i], Summary: spec.summary, Details: spec.details, Example: spec.example, Args: args}
	}
	return out, nil
}

func argsOf(in any) ([]Arg, error) {
	t := reflect.TypeOf(in)
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("%s is not a struct", t)
	}
	var args []Arg
	for i := range t.NumField() {
		sf := t.Field(i)
		tag := sf.Tag.Get("json")
		name, rest, _ := strings.Cut(tag, ",")
		if name == "" || name == "-" {
			continue
		}
		what := sf.Tag.Get("jsonschema")
		if what == "" {
			return nil, fmt.Errorf("%s has no jsonschema description", name)
		}
		args = append(args, Arg{Name: name, Type: jsonType(sf.Type), What: what, Required: !strings.Contains(rest, "omitempty") && !isPointer(sf.Type)})
	}
	return args, nil
}

func isPointer(t reflect.Type) bool { return t.Kind() == reflect.Pointer }

func jsonType(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int64:
		return "integer"
	case reflect.Map, reflect.Struct:
		return "object"
	case reflect.Slice:
		return "array"
	case reflect.Interface:
		return "any"
	default:
		return t.Kind().String()
	}
}

func checkExample(example string, in any) error {
	dec := json.NewDecoder(strings.NewReader(example))
	dec.DisallowUnknownFields()
	v := reflect.New(reflect.TypeOf(in))
	if err := dec.Decode(v.Interface()); err != nil {
		return err
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(example), &obj); err != nil {
		return err
	}
	args, err := argsOf(in)
	if err != nil {
		return err
	}
	for _, a := range args {
		if a.Required && obj[a.Name] == nil {
			return fmt.Errorf("missing required %s", a.Name)
		}
	}
	return nil
}
