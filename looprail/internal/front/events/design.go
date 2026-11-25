package events

// Design is the design event: the looprail a run runs, its steps and how
// they connect, those of the looprails its looprail steps run included, and
// its agents and limits. It names a brief by its path and never holds its
// text.
type Design struct {
	Event       string         `json:"event"`
	Looprail    string         `json:"looprail"`
	Description string         `json:"description,omitempty"`
	Path        string         `json:"path"`
	Steps       []DesignStep   `json:"steps"`
	Agents      []DesignAgent  `json:"agents,omitempty"`
	Limits      map[string]int `json:"limits,omitempty"`
	// State is the looprail's [state], in file order.
	State []DesignState `json:"state,omitempty"`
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
	// Runs is set on a looprail step: the looprail it runs.
	Runs *DesignRuns `json:"runs,omitempty"`
	// State names the [state] entries the step's text references, and
	// StateFile says a shell step's run names $LOOPRAIL_STATE.
	State     []string `json:"state,omitempty"`
	StateFile bool     `json:"state_file,omitempty"`
	// Takes are the outputs of other steps the step's text references.
	Takes []DesignTake `json:"takes,omitempty"`
}

// DesignTake is one output of another step a step references.
type DesignTake struct {
	Step   string `json:"step"`
	Output string `json:"output"`
}

// DesignState is one entry of a looprail's [state].
type DesignState struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
	// Default is the value a run starts the entry from.
	Default any               `json:"default"`
	Values  []string          `json:"values,omitempty"`
	Items   []DesignStateItem `json:"items,omitempty"`
}

// DesignStateItem is one field every item of a list entry has.
type DesignStateItem struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Values      []string `json:"values,omitempty"`
}

// DesignRuns is the looprail a looprail step runs.
type DesignRuns struct {
	Looprail    string `json:"looprail"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
	// State is its [state], in file order, and StateOutputs which of its
	// [outputs] take their from from the state, as output name to entry.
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

// stateDocs are the fields of a [state] entry, under prefix.
func stateDocs(prefix string, docs map[string]Doc) map[string]Doc {
	for k, d := range map[string]Doc{
		"name":              {Type: "string", What: "The entry's name, as state.<name> references it."},
		"type":              {Type: "string", What: "Its type: string, enum, bool, int, float or list."},
		"description":       {Type: "string", What: "Its description."},
		"default":           {Type: "any", What: "The value a run starts it from: its default, or the empty value of its type when it sets none."},
		"values":            {Type: "array of string", What: "An enum's values. Absent for any other type."},
		"items":             {Type: "array", What: "The fields every item of a list holds, by name. Absent for any other type, and for a list that declares none."},
		"items.name":        {Type: "string", What: "The field's name."},
		"items.type":        {Type: "string", What: "The field's type."},
		"items.description": {Type: "string", What: "The field's description. Absent when it has none."},
		"items.values":      {Type: "array of string", What: "An enum field's values. Absent for any other type."},
	} {
		docs[prefix+"."+k] = d
	}
	return docs
}

func init() {
	register(entry{
		order: 5, name: "design", direction: DirEvent,
		when: "Once, before anything else the run sends and before its first step: the looprail's steps and how they connect, the steps of the looprails its looprail steps run included, its named agents and limits, and the [state] of each looprail with what each step reads of it. It names briefs by their paths and never holds their text.",
		example: Design{Event: "design", Looprail: "change", Description: "Changes the code and checks it.", Path: "/w/.agents/looprails/change.toml",
			Steps: []DesignStep{
				{Step: "code", Kind: "agent", Description: "Writes the change.", Brief: "/w/.agents/briefs/code.md", Agents: []string{"coder"}, State: []string{"notes"}},
				{Step: "review", Kind: "looprail", Description: "Reviews the change.", Needs: []string{"code"}, ForEach: "{{ steps.code.outputs.parts }}",
					Takes: []DesignTake{{Step: "code", Output: "parts"}},
					Runs: &DesignRuns{Looprail: "review", Description: "Reviews one part.", Path: "/w/.agents/looprails/review.toml",
						State:        []DesignState{{Name: "errors", Type: "list", Description: "The open errors.", Default: []any{}, Items: []DesignStateItem{{Name: "file", Type: "string"}}}},
						StateOutputs: map[string]string{"left": "errors"}}},
				{Step: "review/check", Kind: "shell-gate", Description: "Checks the part.", OnFail: "review/fix", StateFile: true},
				{Step: "review/fix", Kind: "agent", Description: "Fixes what the check found.", Needs: []string{"review/check"}, Brief: "/w/.agents/briefs/fix.md", State: []string{"errors"}},
			},
			State: []DesignState{{Name: "notes", Type: "string", Description: "What the coder wants the reviewers to know.", Default: ""}},
			Agents: []DesignAgent{{Name: "coder", Lifetime: "run", LLM: []DesignLLM{{Provider: "claude-agent-acp", Model: "opus"}},
				Files: []string{"/w/.agents/looprails/change.toml", "/w/.agents/looprails/review.toml"}}},
			Limits: map[string]int{"agent.claude-agent-acp": 2},
		},
		fields: stateDocs("state", stateDocs("steps.runs.state", map[string]Doc{
			"event":       {Type: "string", What: "Always design."},
			"looprail":    {Type: "string", What: "The looprail's name."},
			"description": {Type: "string", What: "The looprail's description. Absent when it has none."},
			"path":        {Type: "string", What: "The looprail file's absolute path."},
			"steps":       {Type: "array", What: "Every step, in the file's order, each looprail step followed by the steps of the looprail it runs."},

			"steps.step":               {Type: "string", What: "The step's name as a step event names it, without the item: <looprail step>/<step> for a step of a looprail step."},
			"steps.kind":               {Type: "string", What: "The step's kind."},
			"steps.description":        {Type: "string", What: "The step's description."},
			"steps.needs":              {Type: "array of string", What: "The steps it needs, named as steps.step names them. Absent when it needs none."},
			"steps.on_fail":            {Type: "string", What: "The step a gate's rejection goes to, named as steps.step names it. Absent when none."},
			"steps.for_each":           {Type: "string", What: "What the step runs once per item of, as the file writes it. Absent for a step that runs once."},
			"steps.brief":              {Type: "string", What: "The absolute path of the step's brief file. Absent when it has none."},
			"steps.agents":             {Type: "array of string", What: "The named agents the step and its overrides use. Absent when it names none."},
			"steps.runs":               {Type: "object", What: "The looprail a looprail step runs. Absent for any other kind."},
			"steps.runs.looprail":      {Type: "string", What: "Its name."},
			"steps.runs.description":   {Type: "string", What: "Its description. Absent when it has none."},
			"steps.runs.path":          {Type: "string", What: "Its file's absolute path."},
			"steps.runs.state":         {Type: "array", What: "Its [state] entries, in file order, each as state shows one. Absent when it declares none."},
			"steps.runs.state_outputs": {Type: "object", What: "Which of its [outputs] take their from from its state, each output's name to the entry it hands back to the looprail step. Absent when none does."},
			"steps.state":              {Type: "array of string", What: "The [state] entries the step's text references, of the looprail it is a step of, each once, in the order the text first names them. Absent when it references none, and on every step of a run none of whose looprails declares a [state]."},
			"steps.state_file":         {Type: "boolean", What: "Set on a shell or shell-gate step whose run names $LOOPRAIL_STATE, the file it reads the state from. Absent otherwise, and on every step of a run none of whose looprails declares a [state]."},
			"steps.takes":              {Type: "array", What: "The outputs of other steps the step's text references, as steps.<step>.outputs.<name>, each once, in the order the text first names them. Absent when it references none, and on every step of a run none of whose looprails declares a [state]."},
			"steps.takes.step":         {Type: "string", What: "The step the output is of, named as steps.step names it."},
			"steps.takes.output":       {Type: "string", What: "The output's name."},
			"agents":                   {Type: "array", What: "The named agents the looprail and those it runs define, each once. Absent when none does."},
			"agents.name":              {Type: "string", What: "The agent's name."},
			"agents.lifetime":          {Type: "string", What: "How long its session lives: step, item or run."},
			"agents.llm":               {Type: "array", What: "Its llm rows, in the order a session tries them."},
			"agents.llm.provider":      {Type: "string", What: "The row's provider. Absent when it names a command."},
			"agents.llm.model":         {Type: "string", What: "The row's model. Absent when it leaves the model to the harness."},
			"agents.llm.command":       {Type: "array of string", What: "The row's command. Absent when it names a provider."},
			"agents.files":             {Type: "array of string", What: "The absolute paths of the looprail files that define it."},
			"limits":                   {Type: "object", What: "The max_parallel of each limit key the files set, resolved as the run resolves them: the looprail's own, else the largest a looprail it runs sets. A --limit is not in it; the limits event shows the caps the run counts against. Absent when no file sets one."},
			"state":                    {Type: "array", What: "The looprail's [state] entries, in file order. Absent when it declares none."},
		})),
	})
}
