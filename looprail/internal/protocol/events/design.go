package events

// Design is the design event: the looprail a run runs, its steps and how
// they connect, those of the looprails its looprail steps run included, and
// its agents and limits. It names a brief by its path and never holds its
// text.
type Design struct {
	Event       string `json:"event"`
	Looprail    string `json:"looprail"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
	// State holds the entries of the looprail's [state], in file order.
	State  []DesignState  `json:"state,omitempty"`
	Steps  []DesignStep   `json:"steps"`
	Agents []DesignAgent  `json:"agents,omitempty"`
	Limits map[string]int `json:"limits,omitempty"`
}

// DesignState is one entry of a looprail's [state].
type DesignState struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Default     any    `json:"default,omitempty"`
	// Schema is the entry's JSON Schema.
	Schema map[string]any `json:"schema,omitempty"`
}

// DesignStep is one step of the design, named as a step event names it.
type DesignStep struct {
	Step        string   `json:"step"`
	Kind        string   `json:"kind"`
	Description string   `json:"description,omitempty"`
	Needs       []string `json:"needs,omitempty"`
	OnFail      string   `json:"on_fail,omitempty"`
	ForEach     string   `json:"for_each,omitempty"`
	Brief       string   `json:"brief,omitempty"`
	Agents      []string `json:"agents,omitempty"`
	// State names the state entries the step's text references, and
	// StateFile says a shell step's run reads the state's file.
	State     []string     `json:"state,omitempty"`
	StateFile bool         `json:"state_file,omitempty"`
	Takes     []DesignTake `json:"takes,omitempty"`
	// Runs is set on a looprail step: the looprail it runs.
	Runs *DesignRuns `json:"runs,omitempty"`
	// Wait is set on a wait step: its condition and its settings.
	Wait *DesignWait `json:"wait,omitempty"`
	// MaxLoops is a gate's max_loops, zero when the file sets none.
	MaxLoops int `json:"max_loops,omitempty"`
	// Runtime is set on a script step: the runtime it names, a
	// [runtimes.<name>] of its file or a builtin one (LRP-0047).
	Runtime string `json:"runtime,omitempty"`
}

// DesignWait is a wait step's condition and its settings, as the file
// writes them, so a template shows as its text and never as a value.
type DesignWait struct {
	Until      string `json:"until"`
	Timeout    string `json:"timeout,omitempty"`
	Retries    int    `json:"retries,omitempty"`
	RetryDelay string `json:"retry_delay,omitempty"`
	// Path and DeleteFile are until.file's, Command until.command's, and
	// API until.api's request and how it is polled.
	Path       string         `json:"path,omitempty"`
	DeleteFile []string       `json:"delete_file,omitempty"`
	Command    []string       `json:"command,omitempty"`
	API        *DesignWaitAPI `json:"api,omitempty"`
}

// DesignWaitAPI is the request of a wait on until.api and how it is
// polled. It holds no headers or body, which may hold a secret written
// as is.
type DesignWaitAPI struct {
	URL           string `json:"url"`
	Method        string `json:"method"`
	Poll          string `json:"poll"`
	WaitStatus    []int  `json:"wait_status,omitempty"`
	FailStatus    []int  `json:"fail_status,omitempty"`
	MaxUnanswered int    `json:"max_unanswered"`
}

// DesignTake is one step output a step's text references.
type DesignTake struct {
	Step   string `json:"step"`
	Output string `json:"output"`
}

// DesignRuns is the looprail a looprail step runs.
type DesignRuns struct {
	Looprail    string `json:"looprail"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
	// State holds the entries of its [state], and StateOutputs maps each of
	// its [outputs] taken from the state to the entry it is taken from.
	State        []DesignState     `json:"state,omitempty"`
	StateOutputs map[string]string `json:"state_outputs,omitempty"`
}

// DesignAgent is one named agent the looprail, or one it runs, defines.
type DesignAgent struct {
	Name     string      `json:"name"`
	Lifetime string      `json:"lifetime"`
	LLM      []DesignLLM `json:"llm"`
	Files    []string    `json:"files"`
}

// DesignLLM is one llm row of a named agent, in the order a session tries
// them.
type DesignLLM struct {
	Provider string   `json:"provider,omitempty"`
	Model    string   `json:"model,omitempty"`
	Command  []string `json:"command,omitempty"`
}

func init() {
	register(entry{
		order: 5, name: "design", direction: DirEvent,
		summary: "Once, before anything else the run sends and before its first step: the looprail's steps and how they connect, and its named agents and limits.",
		details: []string{
			"Its steps include those of the looprails its looprail steps run.",
			"It names briefs by their paths and never holds their text.",
		},
		example: Design{Event: "design", Looprail: "change", Description: "Changes the code and checks it.", Path: "/w/.agents/looprails/change.toml",
			State: []DesignState{{Name: "mode", Description: "How careful the review is.", Default: "quick",
				Schema: map[string]any{"type": "string", "enum": []any{"quick", "deep"}}}},
			Steps: []DesignStep{
				{Step: "code", Kind: "agent", Description: "Writes the change.", Brief: "/w/.agents/briefs/code.md", Agents: []string{"coder"}},
				{Step: "review", Kind: "looprail", Description: "Reviews the change.", Needs: []string{"code"}, ForEach: "{{ steps.code.outputs.parts }}",
					State: []string{"mode"}, Takes: []DesignTake{{Step: "code", Output: "parts"}},
					Runs: &DesignRuns{Looprail: "review", Description: "Reviews one part.", Path: "/w/.agents/looprails/review.toml",
						State: []DesignState{{Name: "errors", Description: "The problems not yet fixed.",
							Schema: map[string]any{"type": "array", "items": map[string]any{"type": "object", "required": []any{"file", "message"},
								"properties": map[string]any{"file": map[string]any{"type": "string"}, "message": map[string]any{"type": "string"}}}}}},
						StateOutputs: map[string]string{"open": "errors"}}},
				{Step: "review/check", Kind: "agent-gate", Description: "Checks the part.", OnFail: "review/fix", Brief: "/w/.agents/briefs/check.md", Agents: []string{"coder"},
					State: []string{"errors"}},
				{Step: "review/fix", Kind: "agent", Description: "Fixes what the check found.", Needs: []string{"review/check"}, Brief: "/w/.agents/briefs/fix.md"},
				{Step: "review/clean", Kind: "shell-gate", Description: "Passes once no problem is left.", Needs: []string{"review/fix"}, OnFail: "review/check", StateFile: true, MaxLoops: 5},
				{Step: "ci", Kind: "wait", Description: "The CI build of the pull request", Needs: []string{"review"},
					Wait: &DesignWait{Until: "api", Timeout: "90m", Retries: 2, RetryDelay: "5m", API: &DesignWaitAPI{URL: "https://ci.example/builds/{{ env.BUILD }}",
						Method: "GET", Poll: "30s", WaitStatus: []int{404}, FailStatus: []int{401}, MaxUnanswered: 5}}},
				{Step: "count", Kind: "script", Description: "Counts the open problems.", Needs: []string{"review"}, Runtime: "helper"},
			},
			Agents: []DesignAgent{{Name: "coder", Lifetime: "run", LLM: []DesignLLM{{Provider: "claude-agent-acp", Model: "opus"}},
				Files: []string{"/w/.agents/looprails/change.toml", "/w/.agents/looprails/review.toml"}}},
			Limits: map[string]int{"agent.claude-agent-acp": 2},
		},
		fields: map[string]Doc{
			"event":       {Type: "string", What: "Always design."},
			"looprail":    {Type: "string", What: "The looprail's name."},
			"description": {Type: "string", What: "The looprail's description. Absent when it has none."},
			"path":        {Type: "string", What: "The looprail file's absolute path."},
			"steps":       {Type: "array", What: "Every step, in the file's order, each looprail step followed by the steps of the looprail it runs."},

			"state":             {Type: "array", What: "The entries of the looprail's [state], in the file's order. Absent when it declares none."},
			"state.name":        {Type: "string", What: "The entry's name, as {{ state.<name> }} references it."},
			"state.description": {Type: "string", What: "What the entry holds."},
			"state.default":     {Type: "any", What: "The value the run starts the entry with. Absent when the file sets none, and the entry starts as the empty value of its schema's type."},
			"state.schema":      {Type: "object", What: "The entry's JSON Schema: its type and bounds."},

			"steps.step":                    {Type: "string", What: "The step's name as a step event names it, without the item: <looprail step>/<step> for a step of a looprail step."},
			"steps.kind":                    {Type: "string", What: "The step's kind."},
			"steps.description":             {Type: "string", What: "The step's description."},
			"steps.needs":                   {Type: "array of string", What: "The steps it needs, named as steps.step names them. Absent when it needs none."},
			"steps.on_fail":                 {Type: "string", What: "The step a gate's rejection goes to, named as steps.step names it. Absent when none."},
			"steps.for_each":                {Type: "string", What: "What the step runs once per item of, as the file writes it. Absent for a step that runs once."},
			"steps.brief":                   {Type: "string", What: "The absolute path of the step's brief file. Absent when it has none."},
			"steps.agents":                  {Type: "array of string", What: "The named agents the step and its overrides use. Absent when it names none."},
			"steps.state":                   {Type: "array of string", What: "The state entries the step's text references as {{ state.<name> }}, in its run, when, for_each, brief and request fields, each once, in the order [state] declares them. Absent when it references none."},
			"steps.state_file":              {Type: "boolean", What: "True on a shell or shell-gate step whose run names $LOOPRAIL_STATE or ${LOOPRAIL_STATE}, the file that holds the state. Writing $LOOPRAIL_STATE_UPDATES alone does not set it. Absent otherwise."},
			"steps.takes":                   {Type: "array", What: "The step outputs the step's text references as {{ steps.<step>.outputs.<name> }}, each once, in the order of the steps they come from. Absent when it references none."},
			"steps.takes.step":              {Type: "string", What: "The step the output comes from, named as steps.step names it."},
			"steps.takes.output":            {Type: "string", What: "The output's name."},
			"steps.runs":                    {Type: "object", What: "The looprail a looprail step runs. Absent for any other kind."},
			"steps.runs.looprail":           {Type: "string", What: "Its name."},
			"steps.runs.description":        {Type: "string", What: "Its description. Absent when it has none."},
			"steps.runs.path":               {Type: "string", What: "Its file's absolute path."},
			"steps.runs.state":              {Type: "array", What: "The entries of its [state], as state holds the looprail's own. Absent when it declares none."},
			"steps.runs.state.name":         {Type: "string", What: "As state.name."},
			"steps.runs.state.description":  {Type: "string", What: "As state.description."},
			"steps.runs.state.default":      {Type: "any", What: "As state.default."},
			"steps.runs.state.schema":       {Type: "object", What: "As state.schema."},
			"steps.runs.state_outputs":      {Type: "object", What: "Each of its [outputs] whose from is {{ state.<name> }}, by output name, to the name of the state entry it hands back. Absent when none is."},
			"steps.max_loops":               {Type: "integer", What: "A gate's max_loops: how many times its on_fail may send the run back. Absent when the file sets none."},
			"steps.runtime":                 {Type: "string", What: "A script step's runtime, by name: a [runtimes.<name>] of its file, or a builtin runtime. Absent for any other kind."},
			"steps.wait":                    {Type: "object", What: "A wait step's condition and settings, as the file writes them: a template shows as its text, such as {{ env.TOKEN }}, never as its value. Absent for any other kind."},
			"steps.wait.until":              {Type: "string", What: "The condition: file, command, signal or api."},
			"steps.wait.timeout":            {Type: "string", What: "The step's timeout, which caps each attempt, such as 90m. Absent with none."},
			"steps.wait.retries":            {Type: "integer", What: "How many more attempts the step makes when one fails. Absent when 0."},
			"steps.wait.retry_delay":        {Type: "string", What: "The pause between two attempts. Absent with none."},
			"steps.wait.path":               {Type: "string", What: "until.file's path, as written, relative to the step's cwd when not absolute. Else absent."},
			"steps.wait.delete_file":        {Type: "array of string", What: "until.file's delete_file: on_wait_start, on_retry and on_success. Absent when it removes nothing."},
			"steps.wait.command":            {Type: "array of string", What: "until.command's commands, as written, run in order. Else absent."},
			"steps.wait.api":                {Type: "object", What: "until.api's request and how it is polled, without its headers and body. Else absent."},
			"steps.wait.api.url":            {Type: "string", What: "The address asked, as written."},
			"steps.wait.api.method":         {Type: "string", What: "The request's method, GET by default."},
			"steps.wait.api.poll":           {Type: "string", What: "The pause between an answer and the next request, 30s by default."},
			"steps.wait.api.wait_status":    {Type: "array of integer", What: "The status codes that mean not yet. Absent when empty."},
			"steps.wait.api.fail_status":    {Type: "array of integer", What: "The status codes that fail the attempt at once. Absent when empty."},
			"steps.wait.api.max_unanswered": {Type: "integer", What: "How many requests in a row may get no answer before the attempt fails, 5 by default."},
			"agents":                        {Type: "array", What: "The named agents the looprail and those it runs define, each once. Absent when none does."},
			"agents.name":                   {Type: "string", What: "The agent's name."},
			"agents.lifetime":               {Type: "string", What: "How long its session lives: step, item or run."},
			"agents.llm":                    {Type: "array", What: "Its llm rows, in the order a session tries them."},
			"agents.llm.provider":           {Type: "string", What: "The row's provider. Absent when it names a command."},
			"agents.llm.model":              {Type: "string", What: "The row's model. Absent when it leaves the model to the harness."},
			"agents.llm.command":            {Type: "array of string", What: "The row's command. Absent when it names a provider."},
			"agents.files":                  {Type: "array of string", What: "The absolute paths of the looprail files that define it."},
			"limits":                        {Type: "object", What: "The max_parallel of each limit key the files set, the looprail's own or the largest a looprail it runs sets; absent if none does. The caps a run counts against, --limit's too, are the limits event's."},
		},
	})
}
