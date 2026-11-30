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
	Name        string       `json:"name"`
	Type        string       `json:"type"`
	Description string       `json:"description,omitempty"`
	Default     any          `json:"default,omitempty"`
	Values      []string     `json:"values,omitempty"`
	Items       []DesignItem `json:"items,omitempty"`
	// Schema is the entry's JSON Schema, which the keys above spell out in the
	// looprail format of 0.x.
	Schema map[string]any `json:"schema,omitempty"`
}

// DesignItem is one field every item of a list state entry holds.
type DesignItem struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Values      []string `json:"values,omitempty"`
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
		when: "Once, before anything else the run sends and before its first step: the looprail's steps and how they connect, the steps of the looprails its looprail steps run included, and its named agents and limits. It names briefs by their paths and never holds their text.",
		example: Design{Event: "design", Looprail: "change", Description: "Changes the code and checks it.", Path: "/w/.agents/looprails/change.toml",
			State: []DesignState{{Name: "mode", Type: "enum", Description: "How careful the review is.", Default: "quick", Values: []string{"quick", "deep"},
				Schema: map[string]any{"type": "string", "enum": []any{"quick", "deep"}}}},
			Steps: []DesignStep{
				{Step: "code", Kind: "agent", Description: "Writes the change.", Brief: "/w/.agents/briefs/code.md", Agents: []string{"coder"}},
				{Step: "review", Kind: "looprail", Description: "Reviews the change.", Needs: []string{"code"}, ForEach: "{{ steps.code.outputs.parts }}",
					State: []string{"mode"}, Takes: []DesignTake{{Step: "code", Output: "parts"}},
					Runs: &DesignRuns{Looprail: "review", Description: "Reviews one part.", Path: "/w/.agents/looprails/review.toml",
						State: []DesignState{{Name: "errors", Type: "list", Description: "The problems not yet fixed.",
							Items: []DesignItem{{Name: "file", Type: "string"}, {Name: "message", Type: "string"}}}},
						StateOutputs: map[string]string{"open": "errors"}}},
				{Step: "review/check", Kind: "agent-gate", Description: "Checks the part.", OnFail: "review/fix", Brief: "/w/.agents/briefs/check.md", Agents: []string{"coder"},
					State: []string{"errors"}},
				{Step: "review/fix", Kind: "agent", Description: "Fixes what the check found.", Needs: []string{"review/check"}, Brief: "/w/.agents/briefs/fix.md"},
				{Step: "review/clean", Kind: "shell-gate", Description: "Passes once no problem is left.", Needs: []string{"review/fix"}, OnFail: "review/check", StateFile: true},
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

			"state":                   {Type: "array", What: "The entries of the looprail's [state], in the file's order. Absent when it declares none."},
			"state.name":              {Type: "string", What: "The entry's name, as {{ state.<name> }} references it."},
			"state.type":              {Type: "string", What: "The entry's type: string, int, float, bool, enum or list."},
			"state.description":       {Type: "string", What: "What the entry holds."},
			"state.default":           {Type: "any", What: "The value the run starts the entry with. Absent when the file sets none, and the entry starts as its type's empty value."},
			"state.schema":            {Type: "object", What: "The entry's JSON Schema: its type and bounds, as the keys above give them."},
			"state.values":            {Type: "array of string", What: "An enum's values. Absent for any other type."},
			"state.items":             {Type: "array", What: "The fields every item of a list holds, in name order. Absent when the list does not declare them."},
			"state.items.name":        {Type: "string", What: "The field's name."},
			"state.items.type":        {Type: "string", What: "The field's type."},
			"state.items.description": {Type: "string", What: "What the field holds. Absent when it has no description."},
			"state.items.values":      {Type: "array of string", What: "An enum field's values. Absent for any other type."},

			"steps.step":                         {Type: "string", What: "The step's name as a step event names it, without the item: <looprail step>/<step> for a step of a looprail step."},
			"steps.kind":                         {Type: "string", What: "The step's kind."},
			"steps.description":                  {Type: "string", What: "The step's description."},
			"steps.needs":                        {Type: "array of string", What: "The steps it needs, named as steps.step names them. Absent when it needs none."},
			"steps.on_fail":                      {Type: "string", What: "The step a gate's rejection goes to, named as steps.step names it. Absent when none."},
			"steps.for_each":                     {Type: "string", What: "What the step runs once per item of, as the file writes it. Absent for a step that runs once."},
			"steps.brief":                        {Type: "string", What: "The absolute path of the step's brief file. Absent when it has none."},
			"steps.agents":                       {Type: "array of string", What: "The named agents the step and its overrides use. Absent when it names none."},
			"steps.state":                        {Type: "array of string", What: "The state entries the step's text references as {{ state.<name> }}, in its run, when, for_each, brief and request fields, each once, in the order [state] declares them. Absent when it references none."},
			"steps.state_file":                   {Type: "boolean", What: "True on a shell or shell-gate step whose run names $LOOPRAIL_STATE or ${LOOPRAIL_STATE}, the file that holds the state. Writing $LOOPRAIL_STATE_UPDATES alone does not set it. Absent otherwise."},
			"steps.takes":                        {Type: "array", What: "The step outputs the step's text references as {{ steps.<step>.outputs.<name> }}, each once, in the order of the steps they come from. Absent when it references none."},
			"steps.takes.step":                   {Type: "string", What: "The step the output comes from, named as steps.step names it."},
			"steps.takes.output":                 {Type: "string", What: "The output's name."},
			"steps.runs":                         {Type: "object", What: "The looprail a looprail step runs. Absent for any other kind."},
			"steps.runs.looprail":                {Type: "string", What: "Its name."},
			"steps.runs.description":             {Type: "string", What: "Its description. Absent when it has none."},
			"steps.runs.path":                    {Type: "string", What: "Its file's absolute path."},
			"steps.runs.state":                   {Type: "array", What: "The entries of its [state], as state holds the looprail's own. Absent when it declares none."},
			"steps.runs.state.name":              {Type: "string", What: "As state.name."},
			"steps.runs.state.type":              {Type: "string", What: "As state.type."},
			"steps.runs.state.description":       {Type: "string", What: "As state.description."},
			"steps.runs.state.default":           {Type: "any", What: "As state.default."},
			"steps.runs.state.schema":            {Type: "object", What: "As state.schema."},
			"steps.runs.state.values":            {Type: "array of string", What: "As state.values."},
			"steps.runs.state.items":             {Type: "array", What: "As state.items."},
			"steps.runs.state.items.name":        {Type: "string", What: "As state.items.name."},
			"steps.runs.state.items.type":        {Type: "string", What: "As state.items.type."},
			"steps.runs.state.items.description": {Type: "string", What: "As state.items.description."},
			"steps.runs.state.items.values":      {Type: "array of string", What: "As state.items.values."},
			"steps.runs.state_outputs":           {Type: "object", What: "Each of its [outputs] whose from is {{ state.<name> }}, by output name, to the name of the state entry it hands back. Absent when none is."},
			"agents":                             {Type: "array", What: "The named agents the looprail and those it runs define, each once. Absent when none does."},
			"agents.name":                        {Type: "string", What: "The agent's name."},
			"agents.lifetime":                    {Type: "string", What: "How long its session lives: step, item or run."},
			"agents.llm":                         {Type: "array", What: "Its llm rows, in the order a session tries them."},
			"agents.llm.provider":                {Type: "string", What: "The row's provider. Absent when it names a command."},
			"agents.llm.model":                   {Type: "string", What: "The row's model. Absent when it leaves the model to the harness."},
			"agents.llm.command":                 {Type: "array of string", What: "The row's command. Absent when it names a provider."},
			"agents.files":                       {Type: "array of string", What: "The absolute paths of the looprail files that define it."},
			"limits":                             {Type: "object", What: "The max_parallel of each limit key the files set, resolved as the run resolves them: the looprail's own, else the largest a looprail it runs sets. A --limit is not in it; the limits event shows the caps the run counts against. Absent when no file sets one."},
		},
	})
}
