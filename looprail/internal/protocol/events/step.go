package events

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Step is the step event: one change of a step's state, or of one of its
// items when Item is set.
type Step struct {
	Event string `json:"event"`
	Step  string `json:"step"`
	// LoopPath is set on a step of a looprail step's run: Step with the
	// loop of each looprail step above it, as w@3[0]/ci for w[0]/ci.
	LoopPath string `json:"loop_path,omitempty"`
	Item     *int   `json:"item,omitempty"`
	// Status is pending, running, passed, failed or skipped.
	Status string `json:"status"`
	Loops  int    `json:"loops"`
	// Accepted is set on a gate only.
	Accepted *bool      `json:"accepted,omitempty"`
	Error    string     `json:"error,omitempty"`
	Outcome  string     `json:"outcome,omitempty"`
	Started  *time.Time `json:"started_at,omitempty"`
	Finished *time.Time `json:"finished_at,omitempty"`
	Model    string     `json:"model,omitempty"`
	Brief    string     `json:"brief,omitempty"`
	Input    string     `json:"input,omitempty"`
	Output   string     `json:"output,omitempty"`
	Tokens   *Tokens    `json:"tokens,omitempty"`
	Changes  *Changes   `json:"changes,omitempty"`
	// Run is the whole run's changes so far.
	Run      *Changes `json:"run_changes,omitempty"`
	Files    *Files   `json:"files,omitempty"`
	Waiting  string   `json:"waiting,omitempty"`
	Retry    int      `json:"retry,omitempty"`
	Feedback string   `json:"feedback,omitempty"`
	Session  string   `json:"session,omitempty"`
	// Log is the folder of the step run's log records, OutputLog a shell
	// step's output.log and StartState the state the step run started
	// with, all relative to the run folder.
	Log        string `json:"log,omitempty"`
	OutputLog  string `json:"output_log,omitempty"`
	StartState string `json:"start_state,omitempty"`
	// Outputs are what the step, or the item, wrote, once it ended.
	Outputs map[string]any `json:"outputs,omitempty"`
	// Label is a for_each item's value, as JSON.
	Label string `json:"label,omitempty"`
	// Title is, on an item of a looprail step, the title of the item's run,
	// which names the item in place of its index, as #1563.
	Title string `json:"title,omitempty"`
	// Tools counts the tool calls the step's agents started.
	Tools int `json:"tools,omitempty"`
	// Note is the operator's latest note on the step, cut to LineMax.
	Note string `json:"note,omitempty"`
	// Failover says how a failure of the step was handled when on_fail did
	// not apply.
	Failover string `json:"failover,omitempty"`
}

// LineMax is how many characters --std keeps of the text of an operator
// event, and of a step's note and label: a longer one is cut to LineMax
// characters plus an ellipsis.
const LineMax = 300

// Files is what a step's agents read and edited and the commands the step
// ran, over all its loops: the files once each, in the order first touched,
// relative to the step's working directory when inside it, and the commands
// in the order run. Each list keeps its first 200 entries and counts the
// rest it dropped.
type Files struct {
	Read            []string `json:"read,omitempty"`
	ReadDropped     int      `json:"read_dropped,omitempty"`
	Edited          []string `json:"edited,omitempty"`
	EditedDropped   int      `json:"edited_dropped,omitempty"`
	Commands        []string `json:"commands,omitempty"`
	CommandsDropped int      `json:"commands_dropped,omitempty"`
}

func init() {
	item := 2
	accepted := true
	register(entry{
		order: 40, name: "step", direction: DirEvent,
		summary: "A step, or one item of a for_each step, changed state.",
		details: []string{
			"It goes out, status unchanged, when a harness reports a turn's context size, waiting changes, a tool call that changed or read files or ran a command finished, or a shell step starts a command.",
			"The first step event of a run comes with one for every other step of the file, in the file's order, the pending ones included, so a reader knows all the steps before any runs.",
			"A continued run starts the token count and the changes again, and sends a step its checkpoint marks finished once, as passed or skipped, as it starts.",
			"What an agent thinks, the tool calls it makes and what a shell step's commands write are not sent: a reader follows them in the folder log names and the file output_log names while the step runs.",
		},
		example: Step{
			Event: "step", Step: "check", Status: "passed", Loops: 1, Accepted: &accepted,
			Item: &item, Started: &exampleSaved, Finished: &exampleLater, Model: "claude-agent-acp opus",
			Brief: "/w/briefs/check.md", Input: "brief check.md", Output: "verdict=pass",
			Log: "logs/0001/check~1~2", Outputs: map[string]any{"verdict": "pass"}, Label: `"internal/check"`, Tools: 14,
			Tokens:  &Tokens{In: 120400, Out: 6100},
			Changes: &Changes{Added: 231, Removed: 23, FilesEdited: 3, FilesRead: 12},
			Run:     &Changes{Added: 1231, Removed: 123, FilesEdited: 17, FilesRead: 42},
			Files: &Files{Read: []string{"go.mod", "internal/check/check.go"}, Edited: []string{"internal/check/check.go"},
				Commands: []string{"go test ./internal/check"}},
		},
		// full lists the step's fields. Its changes leave files_edited out,
		// as the protocol reference always has, so the descriptions of
		// changes.files_edited and run_changes.files_edited are not shown.
		full: Step{
			Event: "step", Step: "check", LoopPath: "l", Status: "failed", Loops: 2, Accepted: &accepted,
			Error: "boom", Outcome: "limited", Item: &item, Started: &exampleSaved, Finished: &exampleLater,
			Model: "m", Brief: "b", Input: "i", Output: "o", Tokens: &Tokens{In: 1, Out: 2, Context: 3, Unknown: true}, Waiting: "w", Retry: 1,
			Feedback: "Run the tests with -count=1.", Session: "a new coder session: the step's cwd differs from the live session's",
			Changes: &Changes{Added: 1, Removed: 2, FilesRead: 3}, Run: &Changes{Added: 4, Removed: 5, FilesRead: 6},
			Files: &Files{Read: []string{"a"}, ReadDropped: 1, Edited: []string{"b"}, EditedDropped: 2, Commands: []string{"c"}, CommandsDropped: 3},
			Log:   "l", OutputLog: "o", StartState: "s", Outputs: map[string]any{"<name>": "v"}, Label: "l", Tools: 1, Note: "n", Failover: "f",
		},
		fields: map[string]Doc{
			"event":                    {Type: "string", What: "Always step."},
			"step":                     {Type: "string", What: "The step's name, or <looprail step>[<item>]/<step> for a step of a looprail step."},
			"loop_path":                {Type: "string", What: "On a looprail step's run, whose loops' steps share step: step with @<loop> from 1 after each looprail step, as wave@1[0]/w@3[0]/ci for wave[0]/w[0]/ci in w's 3rd loop. Absent on the run's own steps."},
			"item":                     {Type: "integer", What: "The for_each item, from 0. Absent for a step that does not run per item."},
			"status":                   {Type: "string", What: "The step's status: pending, running, passed, failed or skipped."},
			"loops":                    {Type: "integer", What: "How many times the step has run, counting the one in flight."},
			"accepted":                 {Type: "boolean", What: "Set on a gate: whether it accepted."},
			"error":                    {Type: "string", What: "Why a failed step failed. A wait step passed when its condition held; failed with no outcome, its condition reported this failure, such as a status or a failure signal's text."},
			"outcome":                  {Type: "string", What: "limited for a usage limit or a 4xx or 5xx API error, rejected for a gate whose verdict or exit was not accepted, timed_out for a wait step whose timeout ran out. Absent otherwise."},
			"started_at":               {Type: "string", What: "When the step started, RFC 3339."},
			"finished_at":              {Type: "string", What: "When the step ended, RFC 3339. Absent while it runs."},
			"model":                    {Type: "string", What: "The harness and model of an agent step. A named agent shows its live llm row, a Claude row with its pinned version, such as `claude-agent-acp claude-opus-5-5`."},
			"brief":                    {Type: "string", What: "The absolute path of an agent step's brief."},
			"input":                    {Type: "string", What: "One line on what the step is given."},
			"output":                   {Type: "string", What: "One line on what the step produced."},
			"tokens":                   {Type: "object", What: "What the step's agents spent over every loop so far."},
			"tokens.in":                {Type: "integer", What: "Input tokens of the turns that ended, cached tokens included."},
			"tokens.out":               {Type: "integer", What: "Output tokens of the turns that ended."},
			"tokens.context":           {Type: "integer", What: "The context size of a turn still running."},
			"tokens.unknown":           {Type: "boolean", What: "Present and true when a turn was cut off, such as by a stop, and its harness did not report what it spent: in and out then leave that turn out."},
			"changes":                  {Type: "object", What: "What the step's agents changed and read over every loop so far, counted from their finished tool calls, not from git. Absent before they changed or read anything."},
			"changes.added":            {Type: "integer", What: "Lines the step's edits added: the lines of a diff's newText outside its common lines with oldText, every line of a new file."},
			"changes.removed":          {Type: "integer", What: "Lines the step's edits removed: the lines of a diff's oldText outside its common lines with newText."},
			"changes.files_edited":     {Type: "integer", What: "Distinct files the step's edit tool calls changed. Left out when none."},
			"changes.files_read":       {Type: "integer", What: "Distinct files the step's read tool calls named."},
			"run_changes":              {Type: "object", What: "The whole run's changes so far, those of its looprail steps included, on every step event once the run's agents changed or read anything. Each count only grows."},
			"run_changes.added":        {Type: "integer", What: "Lines the run's edits added so far."},
			"run_changes.removed":      {Type: "integer", What: "Lines the run's edits removed so far."},
			"run_changes.files_edited": {Type: "integer", What: "Distinct files the run's agents edited so far, each counted once whichever step edited it. Left out when none."},
			"run_changes.files_read":   {Type: "integer", What: "Distinct files the run's agents read so far, each counted once whichever step read it."},
			"files":                    {Type: "object", What: "The files the step's agents read and edited and the commands it ran, over every loop, each list its first 200. Sent when a list or the step's status changed, else absent: keep the last one sent."},
			"files.read":               {Type: "array of string", What: "Distinct files the step's read tool calls named, in the order first read, relative to the step's working directory when inside it."},
			"files.read_dropped":       {Type: "integer", What: "Files read past the first 200, not listed. Left out when none."},
			"files.edited":             {Type: "array of string", What: "Distinct files the step's edit tool calls changed, in the order first edited, relative to the step's working directory when inside it."},
			"files.edited_dropped":     {Type: "integer", What: "Files edited past the first 200, not listed. Left out when none."},
			"files.commands":           {Type: "array of string", What: "The commands the step ran, in order, repeats included: an agent's execute tool calls, failed ones included, and each command of a shell step's run."},
			"files.commands_dropped":   {Type: "integer", What: "Commands run past the first 200, not listed. Left out when none."},
			"waiting":                  {Type: "string", What: "What a running agent step waits for once its agent's turn ended, such as 2 background tasks: looprail-dev test affected, sleep 60. Absent when it waits for nothing, and on a step that ended."},
			"retry":                    {Type: "integer", What: "Which retry of its loop the step runs, after a person answered its failure with the action retry or feedback: 1 for the first. Absent before any retry. Retries do not count in loops."},
			"feedback":                 {Type: "string", What: "What the person who asked for the retry said, in a retry or a feedback answer, absent when they said nothing. The step event of each retry carries its own."},
			"log":                      {Type: "string", What: "Run-folder-relative JSONL log folder of the step's or item's latest run. Absent on a for_each step's own events, and on a step this session did not run, as one a resumed run's checkpoint finished."},
			"output_log":               {Type: "string", What: "The output.log, relative to the run folder, of a shell or shell-gate step's latest run, or an until.command wait's, or the item's: its commands' output. Absent for other steps and wherever log is."},
			"start_state":              {Type: "string", What: "The start-state.json, relative to the run folder, holding as a JSON object the run's [state] as the step's latest run, or the item's, saw it at its start. Absent with no [state] and wherever log is."},
			"outputs":                  {Type: "object", What: "What the step or item wrote once it ended, a looprail step's steps too: its outputs, or a for_each step's entries, each an item's fields and outputs added for it. Absent while running or if none."},
			"outputs.<name>":           {Type: "any", What: "One output, by its name, as the step wrote it."},
			"label":                    {Type: "string", What: "On a for_each item's event: the item's value from the list the step runs over, as JSON, cut to 300 characters."},
			"title":                    {Type: "string", What: "On a looprail step's item's event: the title of the item's run, a person's, else the one the run's operator set, which names the item in place of its index, as single-ticket[#1563] for single-ticket[2]. Absent while it has none."},
			"tools":                    {Type: "integer", What: "How many tool calls the step's agents started over every loop so far, each sending no event of its own; on an item's event, the item's. Absent before the first."},
			"note":                     {Type: "string", What: "The run's operator's latest note on the step, cut to 300 characters as its operator event's text is. Absent before it wrote one."},
			"failover":                 {Type: "string", What: "How a failure of the step was handled when on_fail did not apply and the step passed on: what its agent did once it took the failure over, or a person skipped the failure. Absent when nothing did."},
			"session":                  {Type: "string", What: "Why the named agent got a new session: the harness exited, the row hit a usage limit or an API error, or its cwd, env, MCP servers or temp folder differ. Absent on reuse or a first session."},
		},
	})
}

// ShownName is name, a step's name in the events, as
// run-waves[0]/single-ticket[2]/code, with each for_each item of a looprail
// step in it named by its run's title where title gives one, as
// run-waves[wave 3]/single-ticket[#1563]/code. title takes the name of an
// item's run, as run-waves[0] or run-waves[0]/single-ticket[2], and returns
// "" for a run with no title, which keeps its index.
func ShownName(name string, title func(run string) string) string {
	parts := strings.Split(name, "/")
	shown := slices.Clone(parts)
	for i, p := range parts {
		base, rest, ok := strings.Cut(p, "[")
		if !ok || !strings.HasSuffix(rest, "]") {
			continue
		}
		if t := title(strings.Join(parts[:i+1], "/")); t != "" {
			shown[i] = base + "[" + t + "]"
		}
	}
	return strings.Join(shown, "/")
}

// ItemRun splits the name of a for_each item's run, as
// run-waves[0]/single-ticket[2], into its step's name in the events,
// run-waves[0]/single-ticket, and its item, 2. ok is false for a name that
// ends in no item.
func ItemRun(name string) (step string, item int, ok bool) {
	head, last := "", name
	if i := strings.LastIndex(name, "/"); i >= 0 {
		head, last = name[:i+1], name[i+1:]
	}
	base, rest, cut := strings.Cut(last, "[")
	digits, closed := strings.CutSuffix(rest, "]")
	n, err := strconv.Atoi(digits)
	if !cut || !closed || err != nil || n < 0 || base == "" || strconv.Itoa(n) != digits {
		return "", 0, false
	}
	return head + base, n, true
}

// ItemRunName is the name of the run of item of the for_each step step, as
// ItemRun splits it.
func ItemRunName(step string, item int) string {
	return step + "[" + strconv.Itoa(item) + "]"
}
