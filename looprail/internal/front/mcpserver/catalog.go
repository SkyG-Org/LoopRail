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
	Name        string `json:"name"`
	Description string `json:"description"`
	Example     string `json:"example,omitempty"`
	Args        []Arg  `json:"args,omitempty"`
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
	desc    string
	example string
	in      any
	add     func(s *mcp.Server, h *handlers, name, desc string)
}

// toolSpecs is the tool list New registers and Catalog documents. The
// arguments come from the handler input, so a new field shows up here.
func toolSpecs() []toolSpec {
	return []toolSpec{
		{"Load a looprail file and every looprail it runs, and list what is wrong with each, naming the field. The same as looprail validate.",
			`{"file":".agents/looprails/release.toml"}`, validateIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.validate)
			}},
		{"List the looprails in .agents/looprails of the project and of the home directory, with their inputs. The same as looprail list.",
			`{"scope":"all"}`, listIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.list)
			}},
		{"Start a run of a looprail file, wait up to wait_seconds (5 by default) for its first change, and answer with its run_id and full status: the steps table to show the user, what it waits for, and the call to make next. When inputs are missing or wrong the run is awaiting_inputs, and its pending request carries the input form's schema. A progressToken gets progress notifications while it waits.",
			`{"file":".agents/looprails/release.toml","inputs":{"version":"1.4.0"},"wait_seconds":5}`, startIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.start)
			}},
		{"Continue a cancelled, failed or interrupted run from its checkpoint, in its own run folder.",
			`{"run_id":"release-3f9a01c2"}`, resumeIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.resume)
			}},
		{"Stop a run: interrupt its process and everything it started, and keep its checkpoint so resume_looprail can continue it.",
			`{"run_id":"release-3f9a01c2"}`, runIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.cancel)
			}},
		{"Report a run, by its id or the path of its run folder, or every run the server owns and every live or interrupted run found in the project's runs folder, including a run another process started (looprail run --detach, another server), which it only reports, marked as run by that process: under Show the user its state, after the run's title once a person or its operator set one, a person's winning, steps table (with the operator's note on each step's line), tokens spent and changes (lines added and removed, files read), the run's outputs once it ended, by name with each value whole, a failed run's those of its passed steps, with step and run_id the files that step read and edited and the commands it ran (each list capped at 200, with how many it left out), then its pending requests (a failed step's with its full error, its explanation, the end of its output, its log, the agent's reply to an ask, the operator's response with any fix step's full command or brief, and the choices it offers; a step's agent's question with its kind, its options or its form's schema, its default, its attachments by path, size and type, and the operator's proposal), details such as the last output and last event time, and under Next the call to make next, and the one that gives the operator's recommended answer or proposal. wait_seconds (5 by default, 0 answers at once, at most 300) waits for a change when nothing needs an answer; use 60 to 120 while a run goes. A progressToken gets progress notifications while it waits.",
			`{"run_id":"release-3f9a01c2","wait_seconds":120}`, statusIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.status)
			}},
		{"Answer a run's pending request: inputs for its input form, action (one of the question's choices, such as retry, skip, stop, feedback or ask for a failed step, or fix once the run's operator proposed a fix step, or finish or close for the operator's question of the turns it has queued once the run ended), text or both for a question (id names the question), or continue for a checkpoint. A step's agent's question also takes values in its kind's shape (a string for text, true or false for confirm, an option id for choice, a list of option ids for multi_choice, an object of the schema's fields for form), files, which are copied into the run folder, or the action decline, which leaves the answer to the agent; an answer the run refuses, as values of the wrong shape, is an error that says why, and the question still waits. A client that sends only text or action still answers a text, confirm or choice question. A question the operator responded to carries its recommended answer, and an agent's question its proposal, and the status gives the call that answers with it; only a person decides to make it. With fix, text replaces the proposed command or brief.",
			`{"run_id":"release-3f9a01c2","id":"q2","action":"skip"}`, provideIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.provide)
			}},
		{"Ask the operator of a running or ended run a question, such as what is going on, and answer with what it says. The run's looprail must enable an operator. While the run goes, its own operator answers in its live session, after the turn it is taking; once it ended, the operator is opened on the run folder for the answer. The answer is also written to operator/answers/<n>.md in the run folder. The operator only answers: it never answers the run's questions, cancels or resumes on its own.",
			`{"run_id":"release-3f9a01c2","question":"What is going on?"}`, askIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.askOperator)
			}},
		{"Have the operator of a run that ended look back at it, and answer with its reflection: a table per step (time, loops, retries, tokens), what went well, what was slow or broke, the changes it proposes to the looprail and its briefs as a diff, and the fix steps worth keeping in the file. It is refused while the run goes, and needs the run's looprail to enable an operator. The reflection is also written to operator/reflection.md, and operator.reflect is recorded in the run's log. It needs no git and opens no pull request; a change it proposes takes a new run, since a resume is refused once the file changed.",
			`{"run_id":"release-3f9a01c2"}`, runIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.reflect)
			}},
		{"Show the active runs, the steps of each kind (agent, shell, mcp, api) running in your home against their kind limits, and per limit key the slots in use and waiting, summed and per run, with each run's own max_parallel.",
			"", struct{}{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.capacity)
			}},
		{"Return the looprail file format, one page at a time. With no page, the index: what a looprail is, a first looprail, and every page with the value of page that returns it and its resource. With page, that page, such as kinds/api or rules/steps, the same text as the resource " + SpecURI + "/<page>; the index is the resource " + SpecURI + ". A page that does not exist is an error that lists the pages.",
			`{"page":"kinds/api"}`, specIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.spec)
			}},
		{"Return the guide to running, writing, updating, stopping and resuming looprails, the same text as the resource " + GuideURI + ".",
			"", struct{}{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.guide)
			}},
		{"Return the migration guides that move a looprail file to the spec this looprail reads. With file, every guide from the spec_version the file declares, in order, after what the plan of that file says: each file it reaches with its counts, the automatic steps migrate_looprail makes, and each place left by hand with its line and guide step. It does not load the file, so it works on one that does not load. With from, and to (the spec this looprail reads by default), the guides between those versions. With nothing, the index of guides. Each guide is the resource " + SpecURI + "/migrations/<version>. The answer ends with the call to make next.",
			`{"file":".agents/looprails/release.toml"}`, migrationIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.migration)
			}},
		{"Move a looprail file of an older spec major, and every looprail it runs, to the spec this looprail reads, by the automatic steps of the migration guides. A file is only rewritten when write is true, so ask the user first: without write it answers with each file's diff and the places left by hand, and changes nothing. With write true it writes each file whole or not at all, and answers with what changed, the copy kept of a file git does not track (<file>.<version>.bak), what is left by hand with its line and guide step, and the call to make next, validate_looprail.",
			`{"file":".agents/looprails/release.toml","write":false}`, migrateIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.migrateFile)
			}},
		{"Return the looprail command line as JSON, the same as looprail help --json: each command's arguments, flags, exit codes and the JSON Schema of its --json output. With command, such as run or runs resume, only that command; a command that does not exist is an error that lists the commands. Every command is the resource " + CLIURI + ".",
			`{"command":"runs resume"}`, cliIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.cli)
			}},
	}
}

var toolNames = []string{
	"validate_looprail", "list_looprails", "start_looprail", "resume_looprail", "cancel_looprail",
	"get_looprail_status", "provide_looprail_input", "ask_operator", "reflect", "get_looprail_capacity", "get_looprail_file_spec", "get_looprail_guide",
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
		out[i] = Tool{Name: toolNames[i], Description: spec.desc, Example: spec.example, Args: args}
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
