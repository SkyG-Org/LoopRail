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
}

// DesignRuns is the looprail a looprail step runs.
type DesignRuns struct {
	Looprail    string `json:"looprail"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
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
			Steps: []DesignStep{
				{Step: "code", Kind: "agent", Description: "Writes the change.", Brief: "/w/.agents/briefs/code.md", Agents: []string{"coder"}},
				{Step: "review", Kind: "looprail", Description: "Reviews the change.", Needs: []string{"code"}, ForEach: "{{ steps.code.outputs.parts }}",
					Runs: &DesignRuns{Looprail: "review", Description: "Reviews one part.", Path: "/w/.agents/looprails/review.toml"}},
				{Step: "review/check", Kind: "agent-gate", Description: "Checks the part.", OnFail: "review/fix", Brief: "/w/.agents/briefs/check.md", Agents: []string{"coder"}},
				{Step: "review/fix", Kind: "agent", Description: "Fixes what the check found.", Needs: []string{"review/check"}, Brief: "/w/.agents/briefs/fix.md"},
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

			"steps.step":             {Type: "string", What: "The step's name as a step event names it, without the item: <looprail step>/<step> for a step of a looprail step."},
			"steps.kind":             {Type: "string", What: "The step's kind."},
			"steps.description":      {Type: "string", What: "The step's description."},
			"steps.needs":            {Type: "array of string", What: "The steps it needs, named as steps.step names them. Absent when it needs none."},
			"steps.on_fail":          {Type: "string", What: "The step a gate's rejection goes to, named as steps.step names it. Absent when none."},
			"steps.for_each":         {Type: "string", What: "What the step runs once per item of, as the file writes it. Absent for a step that runs once."},
			"steps.brief":            {Type: "string", What: "The absolute path of the step's brief file. Absent when it has none."},
			"steps.agents":           {Type: "array of string", What: "The named agents the step and its overrides use. Absent when it names none."},
			"steps.runs":             {Type: "object", What: "The looprail a looprail step runs. Absent for any other kind."},
			"steps.runs.looprail":    {Type: "string", What: "Its name."},
			"steps.runs.description": {Type: "string", What: "Its description. Absent when it has none."},
			"steps.runs.path":        {Type: "string", What: "Its file's absolute path."},
			"agents":                 {Type: "array", What: "The named agents the looprail and those it runs define, each once. Absent when none does."},
			"agents.name":            {Type: "string", What: "The agent's name."},
			"agents.lifetime":        {Type: "string", What: "How long its session lives: step, item or run."},
			"agents.llm":             {Type: "array", What: "Its llm rows, in the order a session tries them."},
			"agents.llm.provider":    {Type: "string", What: "The row's provider. Absent when it names a command."},
			"agents.llm.model":       {Type: "string", What: "The row's model. Absent when it leaves the model to the harness."},
			"agents.llm.command":     {Type: "array of string", What: "The row's command. Absent when it names a provider."},
			"agents.files":           {Type: "array of string", What: "The absolute paths of the looprail files that define it."},
			"limits":                 {Type: "object", What: "The max_parallel of each limit key the files set, resolved as the run resolves them: the looprail's own, else the largest a looprail it runs sets. A --limit is not in it; the limits event shows the caps the run counts against. Absent when no file sets one."},
		},
	})
}
