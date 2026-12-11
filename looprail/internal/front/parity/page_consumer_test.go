package parity

// pageScript is the TypeScript source of the script of the live page that
// reads the design event itself, from the server's design message, which
// carries it as it came.
const pageScript = "../ts/expert/state/live-design.ts"

// pageConsumer is the live page's JavaScript. It draws the looprail from
// the design event as the runner sent it. Every other event it reads from
// the server's messages, which front/web builds from front/model, so the
// model's declaration covers them.
var pageConsumer = Consumer{
	Name: "page",
	Consumes: []string{
		"design.looprail", "design.description", "design.path", "design.limits",
		"design.steps", "design.steps.step", "design.steps.kind", "design.steps.description", "design.steps.needs",
		"design.steps.on_fail", "design.steps.for_each", "design.steps.brief", "design.steps.agents",
		"design.steps.max_loops",
		"design.steps.runs", "design.steps.runs.looprail", "design.steps.runs.path",
		"design.agents", "design.agents.name", "design.agents.lifetime", "design.agents.files",
		"design.agents.llm", "design.agents.llm.provider", "design.agents.llm.model", "design.agents.llm.command",
	},
	Ignores: map[string]string{
		"design.event":                  "the server's message names the design by its type",
		"design.steps.runs.description": "the card of a looprail step names the looprail it runs and its file, and the Line shows its own steps",
	},
}
