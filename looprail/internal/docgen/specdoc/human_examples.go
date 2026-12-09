package specdoc

// exHumanTop is a [metadata] of the spec that brought in a human step's
// input (LRP-0040), and exHuman a human step to add an input to.
const (
	exHumanTop = "\n[metadata]\nspec_version = \"1.2.1\"\nname = \"x\"\n"
	exHuman    = "\n[[step.h]]\nkind = \"human\"\ndescription = \"Asks.\"\nask = \"Which?\"\n"
	exNumbers  = "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n\n[step.a.outputs]\nsizes = { description = \"The sizes.\", schema = { type = \"array\", items = { type = \"integer\" } } }\n"
)

var humanRuleExamples = []example{
	{Name: "human-input", Rule: "human-input", TOML: exHumanTop + exHuman + "input = { options = [\"a\", \"b\"] }\n", Err: "step.h.input.kind: is required", SchemaRejects: true},
	{Name: "human-options-kind", Rule: "human-options-kind", TOML: exHumanTop + exHuman + "input = { kind = \"text\", options = [\"a\", \"b\"] }\n", Err: "step.h.input.options: a text question takes no options"},
	{Name: "human-options-shape", Rule: "human-options-shape", TOML: exHumanTop + exHuman + "input = { kind = \"choice\", options = [\"stable\", { id = \"beta\" }] }\n", Err: "step.h.input.options[1]: is not of the shape of the first; a list of options is all strings or all objects"},
	{Name: "human-options-ref", Rule: "human-options-ref", TOML: exHumanTop + exNumbers + exHuman + "needs = [\"a\"]\ninput = { kind = \"multi_choice\", options = \"{{ steps.a.outputs.sizes }}\" }\n", Err: "step.h.input.options: {{ steps.a.outputs.sizes }} holds items of type number; options are strings or objects"},
	{Name: "human-option", Rule: "human-option", TOML: exHumanTop + exHuman + "input = { kind = \"choice\", options = [\"beta\", \"beta\"] }\n", Err: `step.h.input.options[1]: has the id "beta", which is listed twice`},
	{Name: "human-form", Rule: "human-form", TOML: exHumanTop + exHuman + "input = { kind = \"form\", schema = { type = \"object\", properties = { answer = { type = \"string\" } } } }\n", Err: "step.h.input.schema.properties.answer: answer is an output every human step sets"},
	{Name: "human-default", Rule: "human-default", TOML: exHumanTop + exHuman + "input = { kind = \"choice\", options = [\"stable\", \"beta\"], default = \"beta\" }\n", Err: "step.h.input.default: a choice question takes no default; set selected on its options"},
	{Name: "human-attachments", Rule: "human-attachments", TOML: exHumanTop + exHuman + "input = { kind = \"confirm\", attachments = [{ path = \" \" }] }\n", Err: "step.h.input.attachments[0].path: is required, and must not be blank", SchemaRejects: true},
}
