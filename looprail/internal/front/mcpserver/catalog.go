package mcpserver

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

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
		{"Continue a paused run, or a cancelled, failed or interrupted run from its checkpoint, in its own run folder.",
			[]string{
				"A paused run, which its process still runs, gets the control resume, as control_looprail_run sends it.",
				"A run whose process is gone continues from its checkpoint, in a process the server starts.",
				"The answer is the run's status, then a line that says which of the two it did.",
				"A run another process runs is refused, naming the process and the terminal command.",
			},
			`{"run_id":"release-3f9a01c2"}`, resumeIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.resume)
			}},
		{"Stop a run, and keep its checkpoint so resume_looprail can continue it.",
			[]string{
				"A run that takes controls gets the control kill: it settles its steps and writes its own done event.",
				"Any other run, or one that refuses the kill, has its process and everything it started interrupted.",
				"The answer is the run's status, then a line that says which of the two it did.",
				"A run another process runs is refused, naming the process and the terminal command.",
			},
			`{"run_id":"release-3f9a01c2"}`, cancelIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.cancel)
			}},
		{"Report one run, or every run the server knows, and the call to make next.",
			[]string{
				"With no run_id it lists the runs, each in short. With step, it also lists the files that step read and edited and the commands it ran.",
				"A foreign run, which another process runs, such as looprail run --detach, takes answers and controls from the server too, but only that process can cancel or resume it.",
				"The answer is data: the state, the steps with their times, models, tokens and summaries, pending and next, the call to make next. Show it to the user in the way that suits them.",
				"operator.status holds the operator's latest status update, with its estimate in words and its confidence.",
				"Its last block holds the line looprail-run: <id> <state> <done>/<total> and the run's cursor, which since takes.",
				"A client that sends a progressToken gets progress notifications while it waits, and the guide has the rest.",
			},
			`{"run_id":"release-3f9a01c2","since":41,"wait_for":"step","wait_seconds":10}`, statusIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.status)
			}},
		{"Report a page of a run's events as JSON, oldest first, with its static inputs and the run as a brief status gives it.",
			[]string{
				"Its cursor is the number of the last event it gives, which after takes on the next call.",
				"dropped counts the events after the cursor that the server no longer keeps.",
				"A page stops at limit or before 16 KiB, with one event at least; after is set while more follow. An event too large alone has its largest fields left out, named by left_out.",
				"The run comes as a brief status gives it, and next names get_looprail_status for the rest. Parts of it too large for a page, as inputs or pending, are left out, named by left_out.",
			},
			`{"run_id":"release-3f9a01c2","after":120,"limit":50}`, eventsIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.events)
			}},
		{"Report a run's design as its design event gave it: the looprail's steps and how they connect, and its named agents.",
			[]string{
				"Each step has its kind, description, needs, on_fail, for_each, max_loops, brief, agents, and for a looprail step the looprail it runs.",
				"Each agent has its lifetime, files and models. It is the same JSON as the resource looprail://run/<id>/design.",
			},
			`{"run_id":"release-3f9a01c2"}`, designIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.design)
			}},
		{"Report the steps of a run with every field their events gave, their attempts with feedback, and each for_each item as a row.",
			[]string{
				"Steps come in the design's order, then in earlier the steps of each looprail step's earlier loops, by their loop paths.",
				"An item has its index, label, state, output, times and tries. With since, only the steps that changed come, with the new cursor.",
				"A page stops at limit or before 16 KiB, with one step at least; next_page, as page with the same other arguments, since and step too, gives the rest.",
				"With step, its outputs, items and attempts page so; one too large for a page alone comes in pieces of its JSON text, joined in order. Its fields too large for it, named by left_out, page so too.",
				"A step too large for a page alone comes without its items, counted by items_left_out, then its outputs, its attempts and its largest other fields, named by left_out: step pages them.",
				"It is the same JSON as the resource looprail://run/<id>/steps, or with step as looprail://run/<id>/steps/<step>.",
			},
			`{"run_id":"release-3f9a01c2","step":"rollout[1]"}`, stepsIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.steps)
			}},
		{"Report every request a run waits for a person to answer, of any kind, each with the provide_looprail_input call that answers it.",
			[]string{
				"The kinds are migrate, confirm, inputs, question, checkpoint, proceed and authorize; a question carries the command it asks to run.",
				"It is the same JSON as the resource looprail://run/<id>/requests.",
			},
			`{"run_id":"release-3f9a01c2","id":"confirm"}`, requestsIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.requests)
			}},
		{"Report a run's [state], or that of a looprail step's run, with each entry's value, the steps that wrote it and its history.",
			[]string{
				"The history is each run of a step, or of an item, that changed the state, with its changes to each entry.",
				"It is the same JSON as the resource looprail://run/<id>/state.",
			},
			`{"run_id":"release-3f9a01c2","key":"w@3[0]"}`, stateIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.state)
			}},
		{"Report a run's operator: its state and note, its status updates, and its turns queued, running and ended, or one of them with its transcript.",
			[]string{
				"stop_operator_turn stops a queued or running turn by its id.",
				"It is the same JSON as the resource looprail://run/<id>/operator, or with turn looprail://run/<id>/operator/turns/<turn>.",
			},
			`{"run_id":"release-3f9a01c2","turn":"t4"}`, operatorIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.operator)
			}},
		{"Report a page of a run's trail, the records of its logs, oldest first, paged by record id.",
			[]string{
				"With no after it gives the newest records; more then names the call that reads the trail from its start.",
				"With after it gives the records just after that one, and after and more name the next page while there is one.",
			},
			`{"run_id":"release-3f9a01c2","step":"review","limit":100}`, trailIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.trail)
			}},
		{"Report the newest records of a run's log folder, or of the latest log folder of one of its steps, with the folder.",
			[]string{
				"The records are its agent's thinking, messages and tool calls, its commands, and the output of those that failed.",
				"get_looprail_trail pages through older records.",
			},
			`{"run_id":"release-3f9a01c2","step":"rollout","item":1,"n":100}`, logsIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.logs)
			}},
		{"Report the output log of one of a run's shell or script steps past a byte offset, so a client follows it without reading it again.",
			[]string{
				"The answer gives from, next and the log's size: call again with next as from for only what was written since.",
				"Each answer holds at most 64 KiB.",
			},
			`{"run_id":"release-3f9a01c2","step":"build","from":4096}`, outputIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.output)
			}},
		{"Report the limit slots a run holds and waits for, by limit key.",
			[]string{
				"get_looprail_capacity gives the slots across every run.",
				"It is the same JSON as the resource looprail://run/<id>/limits.",
			},
			`{"run_id":"release-3f9a01c2"}`, limitsIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.limits)
			}},
		{"Report the inputs of a run and of each looprail step's run: the index of their prefixes and sizes, or one run's values whole.",
			[]string{
				"A status gives only the run's own inputs, and input_runs counts the others, which a nested run repeats under each prefix.",
				"It is the same JSON as the resource looprail://run/<id>/inputs, or with prefix looprail://run/<id>/inputs/<prefix>.",
			},
			`{"run_id":"release-3f9a01c2","prefix":"checks[1]/"}`, inputsIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.inputs)
			}},
		{"Answer a run's pending request of any kind: the migrate offer, the confirmation, the input form, a question, a checkpoint, a proceed or a sign-in.",
			[]string{
				"Each kind takes its own arguments, and an argument another kind takes is refused, naming the request's kind. The migrate request takes action update, or cancel.",
				"It answers a waiting run, one another process runs too, and changes no file itself: migrate_looprail is what rewrites files on disk.",
				"An answer the run refuses, such as values of the wrong shape, is an error that says why. One another front end gave first is refused as closed.",
				"A client that sends only text or action still answers a text, confirm or choice question, and the action decline leaves an agent its question.",
				"A question the operator responded to carries its recommended answer, and an agent's question its proposal, each with its call: only a person decides to make it.",
				"On a failure, retry reruns the step, skip passes it, stop ends the run, feedback tells the gate's agent text and reruns the gate, ask asks that agent text, and fix runs the operator's fix step.",
			},
			`{"run_id":"release-3f9a01c2","id":"q2","action":"skip"}`, provideIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.provide)
			}},
		{"Pause, resume or kill a live run, and answer with its status after it.",
			[]string{
				"A pause lets the steps at work finish and starts no other, a resume lets the run go on, and a kill ends it at once, settling its steps.",
				"The run takes controls once its steps start, as its status's controls says, and until it ends.",
				"A control the run refuses, such as a pause of a paused run, is an error that says why.",
				"It works on any live run the server reports, one another process runs too.",
			},
			`{"run_id":"release-3f9a01c2","control":"pause"}`, controlIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.controlRun)
			}},
		{"Rename a live run as a person, with a name every front end shows, and answer with its status after it.",
			[]string{
				"The operator sets no title while a person's stands, and an empty title gives the operator's back.",
				"A run takes a title once its folder is known, and until it ends.",
			},
			`{"run_id":"release-3f9a01c2","title":"Ship 1.4"}`, titleIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.setTitle)
			}},
		{"Stop one of a live run's operator turns, queued or running, and answer with the run's status after it.",
			[]string{
				"get_looprail_operator gives the turns with their ids.",
				"A queued turn leaves the queue without starting, and a running turn ends as stopped.",
			},
			`{"run_id":"release-3f9a01c2","turn":"t4"}`, stopTurnIn{},
			func(s *mcp.Server, h *handlers, name, desc string) {
				mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, h.stopTurn)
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
				"While the run goes, the question joins its operator's queue, and the operator answers in its live session.",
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
				"The kinds are agent, shell, script, mcp and api.",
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
				"It rewrites files on disk; a run waiting on its offer to update its files is answered with provide_looprail_input instead.",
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
	"get_looprail_status", EventsTool,
	"get_looprail_design", "get_looprail_steps", "get_looprail_requests", "get_looprail_state", "get_looprail_operator",
	"get_looprail_trail", "get_looprail_logs", "get_looprail_output", "get_looprail_limits", "get_looprail_inputs",
	"provide_looprail_input", "control_looprail_run", "set_looprail_title", "stop_operator_turn",
	"signal_looprail", "ask_operator", "reflect", "get_looprail_capacity", "get_looprail_file_spec", "get_looprail_guide",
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

// States are the run states the tools report. A state runState gives without a
// line here fails the catalog test.
func States() []State {
	return []State{
		{runAwaitingInputs, "The run waits for its inputs. Nothing has run."},
		{runRunning, "Steps are running, and nothing waits for an answer."},
		{runNeedsInput, "A step asks a person a question, or the run asks whether to continue from a checkpoint."},
		{runWaiting, "Every step at work is a wait step waiting on its condition, listed under waiting, and nothing waits for an answer. No answer ends a wait."},
		{runPassed, "Every step passed or was skipped."},
		{runFailed, "A step failed, the file was not valid, or the run could not start. The last output says why."},
		{runCancelled, "cancel_looprail, the client closing, or a stop signal from outside stopped it. Its checkpoint is kept."},
		{runInterrupted, "Its process stopped before it finished and left a checkpoint. It is never started again on its own."},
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
