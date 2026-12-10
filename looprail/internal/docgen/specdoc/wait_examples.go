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
	{Name: "wait-until-empty", Rule: "wait-until", TOML: exWaitTop + exWait + "until = {}\n", Err: "step.w.until: holds no condition; set one of file, command, signal or api", SchemaRejects: true},
	{Name: "wait-until-unknown", Rule: "wait-until", TOML: exWaitTop + exWait + "until = { socket = \"/tmp/s\" }\n", Err: `step.w.until.socket: "socket" is not a condition; until holds one of file, command, signal or api`, SchemaRejects: true},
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

// exAPITop is a [metadata] of the spec that brought in until.api
// (LRP-0045), and exAPIWait a wait step to add one to. exAPI is an
// until.api with the fields it needs and those given.
const (
	exAPITop  = "\n[metadata]\nspec_version = \"1.2.5\"\nname = \"x\"\n"
	exAPIWait = "\n[[step.w]]\nkind = \"wait\"\ndescription = \"The CI build.\"\n"
)

func exAPI(fields string) string {
	return exAPITop + exAPIWait + "until = { api = { url = \"https://ci.example.com/builds/1\", wait_status = [404], fail_status = [401]" + fields + " } }\n"
}

var waitAPIExamples = []example{
	{
		Name: "wait-api-ci", Section: "wait-api",
		Title: "A build on a CI server, asked every 30 seconds with a token from looprail's environment. A `state` of `passed` passes the step and picks `log_url` from the answer, and `failed` or `cancelled` fails it at once and sends the run back to `code`. A 404 before the build exists and a 502 from the server are \"not yet\", and a 401, a 403 or a 500 fails the step.",
		TOML: `
[metadata]
spec_version = "1.2.5"
name = "ci"

[[step.code]]
kind = "shell"
description = "Pushes the change and starts a build."
run = ["./push.sh"]

[step.code.outputs]
build = { description = "The build's id.", schema = { type = "string" } }

[[step.ci]]
kind = "wait"
description = "The CI build of the change"
needs = ["code"]
timeout = "90m"
on_fail = "code"
max_loops = 3
until = {
  api = {
    url = "https://ci.example.com/api/builds/{{ steps.code.outputs.build }}",
    headers = { Authorization = "Bearer {{ env.CI_TOKEN }}" },
    poll = "30s",
    wait_status = [404, 429, 502, 503],
    fail_status = [401, 403],
    done = { status = [200], json = "state", in = ["passed"] },
    fail = { json = "state", in = ["failed", "cancelled"] },
  },
}

[step.ci.outputs]
log_url = { description = "Where the build's log is.", schema = { type = "string" } }
`,
	},
	{
		Name: "wait-api-health", Section: "wait-api",
		Title: "With no `done`, a health check that answers 200 once a deploy is up: any 2xx status ends the wait.",
		TOML: exAPITop + exAPIWait + `timeout = "10m"
until = {
  api = {
    url = "https://app.example.com/healthz",
    poll = "10s",
    wait_status = [502, 503],
    fail_status = [],
  },
}
`,
	},
	{Name: "wait-until-api", Rule: "wait-until-api", TOML: exAPITop + exAPIWait + "until = { api = \"https://example.com\" }\n", Err: "step.w.until.api: is a string, not a table", SchemaRejects: true},
	{Name: "wait-api-fail-status", Rule: "wait-until-api", TOML: exAPITop + exAPIWait + "until = { api = { url = \"https://example.com\", wait_status = [503] } }\n", Err: "step.w.until.api.fail_status: is required", SchemaRejects: true},
	{Name: "wait-api-request", Rule: "wait-api-request", TOML: exAPI(", method = \"FETCH\""), Err: `step.w.until.api.method: "FETCH" is not a method`, SchemaRejects: true},
	{Name: "wait-api-poll", Rule: "wait-api-poll", TOML: exAPI(", poll = \"500ms\""), Err: `step.w.until.api.poll: "500ms" is under 1s`},
	{Name: "wait-api-status", Rule: "wait-api-status", TOML: exAPITop + exAPIWait + "until = { api = { url = \"https://example.com\", wait_status = [503], fail_status = [503] } }\n", Err: "step.w.until.api.fail_status: names 503, which wait_status names too"},
	{Name: "wait-api-unanswered", Rule: "wait-api-unanswered", TOML: exAPI(", max_unanswered = 0"), Err: "step.w.until.api.max_unanswered: is 0; it is at least 1", SchemaRejects: true},
	{Name: "wait-api-test", Rule: "wait-api-test", TOML: exAPI(", done = {}"), Err: "step.w.until.api.done: sets neither status nor json"},
	{Name: "wait-api-test-status", Rule: "wait-api-test-status", TOML: exAPI(", done = { status = [99] }"), Err: "step.w.until.api.done.status[0]: is 99; a status code is a whole number from 100 to 599", SchemaRejects: true},
	{Name: "wait-api-test-json", Rule: "wait-api-test-json", TOML: exAPI(", done = { json = \"state\" }"), Err: "step.w.until.api.done.in: is required with json"},
}
