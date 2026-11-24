package events

import "time"

// Step is the step event: one change of a step's state, or of one of its
// items when Item is set.
type Step struct {
	Event string `json:"event"`
	Step  string `json:"step"`
	Item  *int   `json:"item,omitempty"`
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
}

// Files is what a step's agents read and edited and the commands the step
// ran, each list with its first 200 entries and a count of the rest.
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
		when: "A step, or one item of a for_each step, changed state. finished_at is set only once it ended. tokens.in and tokens.out count the turns that ended; tokens.context is the size of a turn still running, and a step event goes out, status unchanged, each time a harness reports one, and each time what an agent step waits for (waiting) changes, and each time an agent's tool call that changed or read files or ran a command finished, and each time a shell step starts a command. A continued run starts the token count and the changes again. The first step event of a run comes with one for every other step of the file, in the file's order, the pending ones included, so a reader knows all the steps before any runs. A step a checkpoint marks finished is sent once, as passed or skipped, when a continued run starts. A looprail step's steps are named <looprail step>[<item>]/<step>.",
		example: Step{
			Event: "step", Step: "check", Status: "passed", Loops: 1, Accepted: &accepted,
			Item: &item, Started: &exampleSaved, Finished: &exampleLater, Model: "claude-agent-acp opus",
			Brief: "/w/briefs/check.md", Input: "brief check.md", Output: "verdict=pass",
			Tokens:  &Tokens{In: 120400, Out: 6100},
			Changes: &Changes{Added: 231, Removed: 23, FilesEdited: 3, FilesRead: 12},
			Run:     &Changes{Added: 1231, Removed: 123, FilesEdited: 17, FilesRead: 42},
			Files: &Files{Read: []string{"go.mod", "internal/check/check.go"}, Edited: []string{"internal/check/check.go"},
				Commands: []string{"go test ./internal/check"}},
		},
		// full lists the step's fields. Its changes leave files_edited out,
		// as PROTOCOL.md always has, so the descriptions of
		// changes.files_edited and run_changes.files_edited are not shown.
		full: Step{
			Event: "step", Step: "check", Status: "failed", Loops: 2, Accepted: &accepted,
			Error: "boom", Outcome: "limited", Item: &item, Started: &exampleSaved, Finished: &exampleLater,
			Model: "m", Brief: "b", Input: "i", Output: "o", Tokens: &Tokens{In: 1, Out: 2, Context: 3}, Waiting: "w", Retry: 1,
			Feedback: "Run the tests with -count=1.", Session: "a new coder session: the step's cwd differs from the live session's",
			Changes: &Changes{Added: 1, Removed: 2, FilesRead: 3}, Run: &Changes{Added: 4, Removed: 5, FilesRead: 6},
			Files: &Files{Read: []string{"a"}, ReadDropped: 1, Edited: []string{"b"}, EditedDropped: 2, Commands: []string{"c"}, CommandsDropped: 3},
		},
		fields: map[string]Doc{
			"event":                    {Type: "string", What: "Always step."},
			"step":                     {Type: "string", What: "The step's name, or <looprail step>[<item>]/<step> for a step of a looprail step."},
			"item":                     {Type: "integer", What: "The for_each item, from 0. Absent for a step that does not run per item."},
			"status":                   {Type: "string", What: "The step's status: pending, running, passed, failed or skipped."},
			"loops":                    {Type: "integer", What: "How many times the step has run, counting the one in flight."},
			"accepted":                 {Type: "boolean", What: "Set on a gate: whether it accepted."},
			"error":                    {Type: "string", What: "Why a failed step failed."},
			"outcome":                  {Type: "string", What: "limited for a usage limit, rejected for a gate whose verdict or exit was not accepted, as against a crash. Absent otherwise."},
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
			"files":                    {Type: "object", What: "Which files the step's agents read and edited and which commands the step ran, over every loop so far: an agent's execute tool calls, failed ones included, and each command of a shell step's run. Sent when a list changed and when the step's status did, absent otherwise: keep the last one sent. Each list keeps its first 200 entries and counts the rest in its _dropped field."},
			"files.read":               {Type: "array of string", What: "Distinct files the step's read tool calls named, in the order first read, relative to the step's working directory when inside it."},
			"files.read_dropped":       {Type: "integer", What: "Files read past the first 200, not listed. Left out when none."},
			"files.edited":             {Type: "array of string", What: "Distinct files the step's edit tool calls changed, in the order first edited, relative to the step's working directory when inside it."},
			"files.edited_dropped":     {Type: "integer", What: "Files edited past the first 200, not listed. Left out when none."},
			"files.commands":           {Type: "array of string", What: "The commands the step ran, in order, repeats included."},
			"files.commands_dropped":   {Type: "integer", What: "Commands run past the first 200, not listed. Left out when none."},
			"waiting":                  {Type: "string", What: "What a running agent step waits for once its agent's turn ended, such as 2 background tasks: looprail-dev test affected, sleep 60. Absent when it waits for nothing, and on a step that ended."},
			"retry":                    {Type: "integer", What: "Which retry of its loop the step runs, after a person answered its failure with the action retry or feedback: 1 for the first. Absent before any retry. Retries do not count in loops."},
			"feedback":                 {Type: "string", What: "What the person who asked for the retry said, in a retry or a feedback answer, absent when they said nothing. The step event of each retry carries its own."},
			"session":                  {Type: "string", What: "Why the step's named agent got a new session in place of the live one its lifetime shares: the harness exited, the live row hit a usage limit, or the step's cwd, env or MCP servers differ from the live session's. Absent when the step reuses the live session or starts the first."},
		},
	})
}
