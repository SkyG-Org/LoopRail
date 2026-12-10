package specdoc

// exWaitTop is a [metadata] of the spec that brought in wait steps
// (LRP-0041 and LRP-0042), exWaitCommandTop one of the spec that brought
// in until.command (LRP-0043), and exWait a wait step to add an until to.
const (
	exWaitTop        = "\n[metadata]\nspec_version = \"1.2.2\"\nname = \"x\"\n"
	exWaitCommandTop = "\n[metadata]\nspec_version = \"1.2.3\"\nname = \"x\"\n"
	exWait           = "\n[[step.w]]\nkind = \"wait\"\ndescription = \"The result file.\"\n"
	exUntil          = "until = { file = \"result.json\" }\n"
)

var waitExamples = []example{
	{
		Name: "wait-device-queue", Section: "wait",
		Title: "A build waits for a scheduler outside the run to test it on a shared device. A failed test sends the run back to `build`, and the wait then removes the old result, so it waits for the next one.",
		TOML: `
[metadata]
spec_version = "1.2.2"
name = "device"

[[step.build]]
kind = "shell"
description = "Builds the app and queues it for the device."
run = ["make app", "./queue-for-device.sh"]

[[step.device]]
kind = "wait"
description = "The device test of the build"
needs = ["build"]
timeout = "12h"
until = {
  file = { path = ".looprail/device_result.json", delete_file = ["on_retry"] }
}

[[step.check]]
kind = "shell-gate"
description = "Passes when the device test passed."
needs = ["device"]
run = ["jq -e .passed .looprail/device_result.json"]
accept_exit = [0]
on_fail = "build"
max_loops = 3
`,
	},
	{
		Name: "wait-window", Section: "wait",
		Title: "A deploy waits for a window, written as the path alone, with two more tries of 4 hours each, 10 minutes apart.",
		TOML: `
[metadata]
spec_version = "1.2.2"
name = "deploy"

[[step.window]]
kind = "wait"
description = "The deploy window to open"
timeout = "4h"
retries = 2
retry_delay = "10m"
until = { file = "/var/run/deploy-window.open" }

[[step.deploy]]
kind = "shell"
description = "Deploys the release."
needs = ["window"]
run = ["./deploy.sh"]
`,
	},
	{
		Name: "wait-ci", Section: "wait",
		Title: "A wait runs a script of the project's that blocks until CI on the pull request has ended. Red CI fails the step at once and sends the run back to `code`, and so does a wait of 90 minutes. The run shows \"waiting for: CI on the pull request\", and the step holds no shell slot.",
		TOML: `
[metadata]
spec_version = "1.2.3"
name = "ci"

[[step.code]]
kind = "shell"
description = "Makes the change."
run = ["sh code.sh"]

[[step.push]]
kind = "shell"
description = "Pushes the branch and opens a pull request."
needs = ["code"]
run = ["sh push.sh"]

[step.push.outputs]
pr = { description = "The pull request's number.", schema = { type = "integer" } }

[[step.ci]]
kind = "wait"
description = "CI on the pull request"
needs = ["push"]
timeout = "90m"
on_fail = "code"
max_loops = 3
until = {
  command = ["sh ci-wait.sh {{ steps.push.outputs.pr }}"],
}
`,
	},
	{Name: "wait-until-empty", Rule: "wait-until", TOML: exWaitTop + exWait + "until = {}\n", Err: "step.w.until: holds no condition; set one of file, command or signal", SchemaRejects: true},
	{Name: "wait-until-unknown", Rule: "wait-until", TOML: exWaitTop + exWait + "until = { socket = \"/tmp/s\" }\n", Err: `step.w.until.socket: "socket" is not a condition; until holds one of file, command or signal`, SchemaRejects: true},
	{Name: "wait-timeout", Rule: "wait-timeout", TOML: exWaitTop + exWait + exUntil + "timeout = \"0s\"\n", Err: `step.w.timeout: "0s" is not a duration above zero`},
	{Name: "wait-retry-delay-alone", Rule: "wait-timeout", TOML: exWaitTop + exWait + exUntil + "retry_delay = \"1m\"\n", Err: "step.w.retry_delay: there is no retry to pause before"},
	{Name: "wait-outputs", Rule: "wait-outputs", TOML: exWaitTop + exWait + exUntil + "\n[step.w.outputs]\nresult = { description = \"The result.\", schema = { type = \"string\" } }\n", Err: "step.w.outputs: a wait on until.file sets no outputs, so it declares none"},
	{Name: "wait-until-file", Rule: "wait-until-file", TOML: exWaitTop + exWait + "until = { file = \"\" }\n", Err: "step.w.until.file: is blank", SchemaRejects: true},
	{Name: "wait-file-path", Rule: "wait-until-file", TOML: exWaitTop + exWait + "until = { file = { delete_file = [\"on_success\"] } }\n", Err: "step.w.until.file.path: is required, and must not be blank", SchemaRejects: true},
	{Name: "wait-delete-file", Rule: "wait-delete-file", TOML: exWaitTop + exWait + "until = { file = { path = \"done\", delete_file = [\"on_fail\"] } }\n", Err: `step.w.until.file.delete_file[0]: "on_fail" is not on_wait_start, on_retry or on_success`, SchemaRejects: true},
	{Name: "wait-until-command-empty", Rule: "wait-until-command", TOML: exWaitCommandTop + exWait + "until = { command = [] }\n", Err: "step.w.until.command: is empty", SchemaRejects: true},
	{Name: "wait-until-command-string", Rule: "wait-until-command", TOML: exWaitCommandTop + exWait + "until = { command = \"sh ci-wait.sh\" }\n", Err: "step.w.until.command: is a string, not a list", SchemaRejects: true},
	{Name: "wait-until-command-blank", Rule: "wait-until-command", TOML: exWaitCommandTop + exWait + "until = { command = [\"sh ci-wait.sh\", \" \"] }\n", Err: "step.w.until.command[1]: is blank", SchemaRejects: true},
}

// exSignalTop is a [metadata] of the spec that brought in until.signal
// (LRP-0044).
const exSignalTop = "\n[metadata]\nspec_version = \"1.2.4\"\nname = \"x\"\n"

var signalExamples = []example{
	{
		Name: "wait-signal-queue", Section: "wait",
		Title: "A build waits for a scheduler outside the run, which releases it once its batch is tested on a shared device, or fails it with the reason.",
		TOML: `
[metadata]
spec_version = "1.2.4"
name = "devqueue"

[[step.devqueue]]
kind = "wait"
description = "Waiting for the next batch device test"
timeout = "24h"
until = {
  signal = true,
}
`,
	},
	{Name: "wait-until-signal", Rule: "wait-until-signal", TOML: exSignalTop + exWait + "until = { signal = false }\n", Err: "step.w.until.signal: is false", SchemaRejects: true},
	{Name: "wait-signal-outputs", Rule: "wait-outputs", TOML: exSignalTop + exWait + "until = { signal = true }\n\n[step.w.outputs]\nresult = { description = \"The result.\", schema = { type = \"string\" } }\n", Err: "step.w.outputs: a wait on until.signal sets no outputs, so it declares none"},
}
