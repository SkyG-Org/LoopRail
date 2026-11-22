package pi

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// driver runs index.ts whole under node, against a stub pi: it loads the
// extension, then takes the steps of the scenario file in argv[2] one by
// one, and prints what the extension did as JSON. Its clock and timers are
// its own, moved only by a tick step, and fs.watch reports a change only on
// a watch step, so a scenario runs the same every time.
const driver = `import fs from "node:fs";
import * as path from "node:path";
import { syncBuiltinESMExports } from "node:module";
import { pathToFileURL } from "node:url";

const scenario = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
const here = path.dirname(process.argv[1]);

let now = Date.now();
Date.now = () => now;
type Timer = { at: number; every?: number; fn: () => void };
const timers = new Map<number, Timer>();
let nextTimer = 1;
let intervals = 0;
const g = globalThis as any;
g.setTimeout = (fn: () => void, ms?: number) => {
	timers.set(nextTimer, { at: now + (ms ?? 0), fn });
	return nextTimer++;
};
g.setInterval = (fn: () => void, ms: number) => {
	intervals++;
	timers.set(nextTimer, { at: now + ms, every: ms, fn });
	return nextTimer++;
};
g.clearTimeout = g.clearInterval = (id: number) => timers.delete(id);
function advance(ms: number) {
	const until = now + ms;
	for (;;) {
		let next: [number, Timer] | undefined;
		for (const e of timers) if (e[1].at <= until && (!next || e[1].at < next[1].at)) next = e;
		if (!next) break;
		now = next[1].at;
		if (next[1].every) next[1].at += next[1].every;
		else timers.delete(next[0]);
		next[1].fn();
	}
	now = until;
}

const watchers = new Map<string, () => void>();
(fs as any).watch = (dir: string, listener: () => void) => {
	watchers.set(dir, listener);
	return { on() { return this; }, close() { watchers.delete(dir); } };
};
syncBuiltinESMExports();

let step = 0;
const events: any[] = [];
const record = (type: string, more: Record<string, unknown> = {}) => events.push({ step, type, ...more });

let handlers = new Map<string, Function[]>();
let commands = new Map<string, any>();
const servers = new Set<string>();
const pi = {
	registerMcpServer(name: string) {
		record("registerMcpServer", { text: name });
		if (servers.has(name)) throw new Error("MCP server " + JSON.stringify(name) + " is already registered by extension");
		servers.add(name);
	},
	getMcpServers() {
		return [...servers].map((name) => ({ name }));
	},
	registerCommand(name: string, command: unknown) {
		record("registerCommand", { text: name });
		if (!commands.has(name)) commands.set(name, command);
	},
	registerToolRenderer() {},
	on(event: string, fn: Function) {
		if (!handlers.has(event)) handlers.set(event, []);
		handlers.get(event)!.push(fn);
	},
	sendMessage(message: { content: string }) {
		record("sendMessage", { text: message.content });
	},
	sendUserMessage(text: string) {
		record("sendUserMessage", { text });
	},
	exec: async () => ({ code: 1, stdout: "", stderr: "no looprail in the driver" }),
};

const theme = { fg: (_color: string, s: string) => s, bold: (s: string) => s };
let status: string | undefined;
let widget: any;
const ctx = {
	cwd: scenario.cwd,
	hasUI: true,
	mode: "tui",
	isIdle: () => true,
	ui: {
		theme,
		notify(text: string) {
			record("notify", { text });
		},
		setStatus(_key: string, text: string | undefined) {
			status = text;
		},
		setWidget(_key: string, w: unknown) {
			widget = w;
		},
		select: async () => undefined,
		custom: async () => undefined,
		input(title: string, _placeholder: string, opts?: { signal?: AbortSignal }) {
			record("dialogOpened", { text: title });
			return new Promise((resolve) => {
				opts?.signal?.addEventListener("abort", () => {
					record("dialogClosed");
					resolve(undefined);
				});
			});
		},
	},
};

async function fire(event: string, data: unknown) {
	for (const fn of handlers.get(event) ?? []) await fn(data, ctx);
}

let copies = 0;
async function load() {
	const mod = await import(pathToFileURL(path.join(here, "index.ts")).href + "?copy=" + copies++);
	mod.default(pi);
}

function look() {
	const lines: string[] = widget ? widget({ requestRender() {} }, theme).render(1000) : [];
	const runs: Record<string, string> = {};
	for (const line of lines) {
		const m = /^\S+ (\S+) \S+ · ([a-z_]+) · /.exec(line);
		if (m) runs[m[1]] = m[2];
	}
	record("look", { runs, status: status ?? "", widget: lines });
}

for (const s of scenario.steps) {
	step++;
	switch (s.do) {
		case "load":
			await load();
			break;
		case "start":
			await fire("session_start", { type: "session_start", reason: "startup" });
			break;
		case "drop":
			// pi throws a load of its extensions away with no shutdown, as
			// after the first pass of its project trust check.
			handlers = new Map();
			commands = new Map();
			servers.clear();
			break;
		case "reload":
			// pi ends the session, loads its extensions again into a new
			// runner and starts the session there.
			await fire("session_shutdown", { type: "session_shutdown", reason: "reload" });
			handlers = new Map();
			commands = new Map();
			servers.clear();
			await load();
			await fire("session_start", { type: "session_start", reason: "reload" });
			break;
		case "write": {
			fs.mkdirSync(path.dirname(s.path), { recursive: true });
			fs.writeFileSync(s.path, s.text);
			if (s.age) {
				const at = (Date.now() - s.age) / 1000;
				fs.utimesSync(s.path, at, at);
			}
			break;
		}
		case "tool":
			await fire("tool_result", { type: "tool_result", toolName: s.tool, content: [{ type: "text", text: JSON.stringify(s.status) }] });
			break;
		case "command":
			// A dialog waits for the user: the command goes on in the
			// background while the steps go on.
			commands.get("looprail").handler(s.args, ctx);
			await new Promise((resolve) => setImmediate(resolve));
			break;
		case "watch":
			watchers.get(s.path)?.();
			break;
		case "tick":
			advance(s.ms);
			break;
		case "look":
			look();
			break;
		default:
			throw new Error("unknown step " + JSON.stringify(s));
	}
	await new Promise((resolve) => setImmediate(resolve));
}
let active = 0;
for (const t of timers.values()) if (t.every) active++;
console.log(JSON.stringify({ events, intervals, active }));
`

// piStubs are the parts of pi's packages index.ts uses at run time: the
// rest of its imports are types, which node strips.
var piStubs = map[string]string{
	"@earendil-works/pi-tui/index.js": `export class Text {
	constructor(text) { this.text = text; }
	render() { return [this.text]; }
	invalidate() {}
}
export const truncateToWidth = (s, width) => (s.length > width ? s.slice(0, width) : s);
export const visibleWidth = (s) => s.length;
export const matchesKey = (data, key) => data === key;
`,
	"@earendil-works/pi-coding-agent/index.js": "export {};\n",
}

type driveEvent struct {
	Step   int               `json:"step"`
	Type   string            `json:"type"`
	Text   string            `json:"text"`
	Runs   map[string]string `json:"runs"`
	Status string            `json:"status"`
	Widget []string          `json:"widget"`
}

type driveResult struct {
	Events []driveEvent `json:"events"`
	// Intervals is how many tickers were started, and Active how many still
	// run at the end.
	Intervals int `json:"intervals"`
	Active    int `json:"active"`
}

// count is how many events of the type there are whose text holds every
// one of parts.
func (r driveResult) count(typ string, parts ...string) int {
	n := 0
	for _, e := range r.Events {
		if e.Type != typ {
			continue
		}
		all := true
		for _, p := range parts {
			all = all && strings.Contains(e.Text, p)
		}
		if all {
			n++
		}
	}
	return n
}

// last is the last look step's view.
func (r driveResult) last(t *testing.T) driveEvent {
	t.Helper()
	for _, e := range slices.Backward(r.Events) {
		if e.Type == "look" {
			return e
		}
	}
	t.Fatal("the scenario has no look step")
	return driveEvent{}
}

// scenario builds the steps of one run of the driver, in a project folder
// whose runs folder is runs.
type scenario struct {
	cwd, runs string
	steps     []map[string]any
}

func newScenario(t *testing.T) *scenario {
	cwd := t.TempDir()
	return &scenario{cwd: cwd, runs: filepath.Join(cwd, "runs")}
}

func (s *scenario) add(step map[string]any) *scenario {
	s.steps = append(s.steps, step)
	return s
}

func (s *scenario) do(what string) *scenario { return s.add(map[string]any{"do": what}) }

func (s *scenario) dir(run string) string { return filepath.Join(s.runs, run) }

func (s *scenario) write(path, text string, age time.Duration) *scenario {
	return s.add(map[string]any{"do": "write", "path": path, "text": text, "age": age.Milliseconds()})
}

// state writes the run's state.json, ended with exit when exit is not nil,
// age old.
func (s *scenario) state(run string, exit *int, age time.Duration, steps ...map[string]any) *scenario {
	st := map[string]any{"loop": "demo", "file": filepath.Join(s.cwd, "demo.toml"), "started": time.Now().UTC().Format(time.RFC3339), "steps": steps}
	if exit != nil {
		st["exit"] = *exit
	}
	b, _ := json.Marshal(st)
	return s.write(filepath.Join(s.dir(run), "state.json"), string(b), age)
}

// runLog writes the first file of the run's own log, age old.
func (s *scenario) runLog(run string, age time.Duration, lines ...string) *scenario {
	return s.write(filepath.Join(s.dir(run), "logs", "0001", "looprail", "000001.jsonl"), strings.Join(lines, "\n")+"\n", age)
}

// lock writes the run's run.lock with the PID of the looprail running it.
func (s *scenario) lock(run string, pid int) *scenario {
	return s.write(filepath.Join(s.dir(run), "run.lock"), strconv.Itoa(pid), 0)
}

func (s *scenario) tool(name, run, state string) *scenario {
	return s.add(map[string]any{"do": "tool", "tool": "mcp__looprail__" + name, "status": map[string]any{"run_id": run, "dir": s.dir(run), "state": state, "loop": "demo"}})
}

func (s *scenario) tick() *scenario { return s.add(map[string]any{"do": "tick", "ms": 1000}) }

func (s *scenario) watch(run string) *scenario {
	return s.add(map[string]any{"do": "watch", "path": s.dir(run)})
}

func (s *scenario) command(args string) *scenario {
	return s.add(map[string]any{"do": "command", "args": args})
}

// drive runs the scenario under node, with index.ts beside the driver and
// the stubs of pi's packages in node_modules.
func drive(t *testing.T, s *scenario) driveResult {
	t.Helper()
	node := nodePath(t)
	dir := t.TempDir()
	source, err := os.ReadFile("index.ts")
	if err != nil {
		t.Fatal(err)
	}
	write := func(rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"type": "module"}`)
	write("index.ts", string(source))
	write("drive.ts", driver)
	for rel, text := range piStubs {
		pkg := rel[:strings.LastIndex(rel, "/")]
		write("node_modules/"+pkg+"/package.json", `{"name": "`+pkg+`", "type": "module", "exports": "./index.js"}`)
		write("node_modules/"+rel, text)
	}
	b, _ := json.Marshal(map[string]any{"cwd": s.cwd, "steps": s.steps})
	write("scenario.json", string(b))
	cmd := exec.Command(node, filepath.Join(dir, "drive.ts"), filepath.Join(dir, "scenario.json"))
	cmd.Env = append(os.Environ(), "LOOPRAIL_RUN_DIR="+s.runs)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v\n%s%s", err, out, stderr.String())
	}
	var r driveResult
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return r
}

// TestExtensionStateLogic runs the extension's state machine, from the
// first look at a run to its end, through what pi shows and tells.
func TestExtensionStateLogic(t *testing.T) {
	question := rec(2, "question", "ask", "null", "Ship it?")
	answer := rec(3, "answer", "ask", "null", "yes")
	failed := map[string]any{"name": "code", "status": "failed"}
	// A PID no process has: one that just exited.
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	dead := gone.Process.Pid
	hour := time.Hour

	tests := []struct {
		name  string
		build func(s *scenario)
		check func(t *testing.T, r driveResult)
	}{
		{
			// What the first look finds is not news: a run that ended before
			// the session is left out, and one that already waits is shown
			// without a word.
			name: "first look",
			build: func(s *scenario) {
				s.state("done", new(0), 0).state("waits", nil, 0).runLog("waits", 0, question)
				s.do("load").do("start").tool("get_looprail_status", "done", "passed").tick().do("look")
			},
			check: func(t *testing.T, r driveResult) {
				if got := r.last(t).Runs; len(got) != 1 || got["waits"] != "needs_input" {
					t.Errorf("runs %v, want only waits, needs_input", got)
				}
				if n := r.count("sendMessage") + r.count("notify"); n != 0 {
					t.Errorf("%d messages or notes on the first look: %+v", n, r.Events)
				}
			},
		},
		{
			name: "end of a run a tool started",
			build: func(s *scenario) {
				s.state("r1", nil, 0).do("load").do("start").tool("start_looprail", "r1", "running").tick()
				s.state("r1", new(0), 0).tick().tick().do("look")
			},
			check: func(t *testing.T, r driveResult) {
				if n := r.count("sendMessage", "r1", "passed"); n != 1 {
					t.Errorf("%d end messages, want 1: %+v", n, r.Events)
				}
				if got := r.last(t).Runs["r1"]; got != "passed" {
					t.Errorf("r1 %q, want passed", got)
				}
			},
		},
		{
			// Another session or a terminal owns a run found in the folder:
			// only the user is told it ended.
			name: "end of a run found in the folder",
			build: func(s *scenario) {
				s.state("r1", nil, 0).do("load").do("start").tick()
				s.state("r1", new(1), 0).tick().do("look")
			},
			check: func(t *testing.T, r driveResult) {
				if n := r.count("sendMessage"); n != 0 {
					t.Errorf("%d messages to the model: %+v", n, r.Events)
				}
				if n := r.count("notify", "r1", "failed"); n != 1 {
					t.Errorf("%d end notes, want 1: %+v", n, r.Events)
				}
			},
		},
		{
			name: "question asked once",
			build: func(s *scenario) {
				s.state("r1", nil, 0).do("load").do("start").tool("start_looprail", "r1", "running").tick()
				s.runLog("r1", 0, question).tick().tick()
				s.state("r1", nil, 0).tick().do("look")
			},
			check: func(t *testing.T, r driveResult) {
				if n := r.count("sendMessage", "waits for an answer", "Ship it?"); n != 1 {
					t.Errorf("%d questions to the model, want 1: %+v", n, r.Events)
				}
				if got := r.last(t).Runs["r1"]; got != "needs_input" {
					t.Errorf("r1 %q, want needs_input", got)
				}
			},
		},
		{
			// A resume closes the open answer dialog, and the question it
			// asked is not asked again while the log still holds it.
			name: "resume",
			build: func(s *scenario) {
				s.state("r1", nil, 0).do("load").do("start").tool("start_looprail", "r1", "running").tick()
				s.runLog("r1", 0, question).tick().command("answer")
				s.tool("resume_looprail", "r1", "running").tick().tick().do("look")
			},
			check: func(t *testing.T, r driveResult) {
				if n := r.count("sendMessage", "Ship it?"); n != 1 {
					t.Errorf("%d questions to the model, want 1: %+v", n, r.Events)
				}
				if r.count("dialogOpened", "Ship it?") != 1 || r.count("dialogClosed") != 1 {
					t.Errorf("the dialog did not open and close: %+v", r.Events)
				}
				if n := r.count("sendUserMessage"); n != 0 {
					t.Errorf("the closed dialog answered: %+v", r.Events)
				}
				if got := r.last(t).Runs["r1"]; got != "needs_input" {
					t.Errorf("r1 %q, want needs_input", got)
				}
			},
		},
		{
			// A cancel the tool reported stays a cancel when the run's
			// record then ends with an exit code.
			name: "cancel",
			build: func(s *scenario) {
				s.state("r1", nil, 0).do("load").do("start").tool("start_looprail", "r1", "running").tick()
				s.tool("cancel_looprail", "r1", "cancelled").state("r1", new(1), 0, failed).watch("r1").tick().do("look")
			},
			check: func(t *testing.T, r driveResult) {
				view := r.last(t)
				if got := view.Runs["r1"]; got != "cancelled" {
					t.Errorf("r1 %q, want cancelled", got)
				}
				if !strings.Contains(strings.Join(view.Widget, "\n"), "code") {
					t.Errorf("the record was not read after the cancel: %v", view.Widget)
				}
				if n := r.count("sendMessage") + r.count("notify"); n != 0 {
					t.Errorf("a cancel the model made was reported back: %+v", r.Events)
				}
			},
		},
		{
			// A run waiting on a question writes nothing until it is
			// answered, so its age does not hide it while its looprail lives.
			name: "a question an hour old",
			build: func(s *scenario) {
				s.state("waits", nil, hour).runLog("waits", hour, question).lock("waits", os.Getpid())
				s.state("answered", nil, hour).runLog("answered", hour, question, answer).lock("answered", os.Getpid())
				s.state("killed", nil, hour).runLog("killed", hour, question).lock("killed", dead)
				s.state("quiet", nil, hour).runLog("quiet", hour, rec(1, "step", "a", "null", "running")).lock("quiet", os.Getpid())
				s.do("load").do("start").tick().do("look")
			},
			check: func(t *testing.T, r driveResult) {
				if got := r.last(t).Runs; len(got) != 1 || got["waits"] != "needs_input" {
					t.Errorf("runs %v, want only waits, needs_input", got)
				}
			},
		},
		{
			// With a project and a global install, pi loads the extension
			// twice: one copy runs. After a reload the new copy runs.
			name: "two copies",
			build: func(s *scenario) {
				s.state("r1", nil, 0).do("load").do("load").do("start").tool("start_looprail", "r1", "running").tick()
				s.state("r1", new(0), 0).tick().do("look").add(map[string]any{"do": "reload"}).tick().do("look")
			},
			check: func(t *testing.T, r driveResult) {
				if n := r.count("registerMcpServer"); n != 2 {
					t.Errorf("%d server registrations, want one before and one after the reload", n)
				}
				if n := r.count("registerCommand"); n != 2 {
					t.Errorf("%d /looprail registrations, want one before and one after the reload", n)
				}
				if r.Intervals != 2 || r.Active != 1 {
					t.Errorf("%d tickers started and %d running, want 2 and 1", r.Intervals, r.Active)
				}
				if n := r.count("sendMessage", "r1", "passed"); n != 1 {
					t.Errorf("%d end messages, want 1: %+v", n, r.Events)
				}
			},
		},
		{
			// pi's project trust check loads the global extensions once and
			// throws that load away, with no shutdown, before the load that
			// runs: a copy of that load still runs.
			name: "a load thrown away",
			build: func(s *scenario) {
				s.state("r1", nil, 0).do("load").do("drop").do("load").do("load").do("start").tool("start_looprail", "r1", "running").tick()
				s.state("r1", new(0), 0).tick().do("look")
			},
			check: func(t *testing.T, r driveResult) {
				if n := r.count("registerMcpServer"); n != 2 {
					t.Errorf("%d server registrations, want one in each load", n)
				}
				if n := r.count("registerCommand"); n != 2 {
					t.Errorf("%d /looprail registrations, want one in each load", n)
				}
				if r.Intervals != 1 || r.Active != 1 {
					t.Errorf("%d tickers started and %d running, want 1 and 1", r.Intervals, r.Active)
				}
				if n := r.count("sendMessage", "r1", "passed"); n != 1 {
					t.Errorf("%d end messages, want 1: %+v", n, r.Events)
				}
				if got := r.last(t).Runs["r1"]; got != "passed" {
					t.Errorf("r1 %q, want passed", got)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newScenario(t)
			tt.build(s)
			tt.check(t, drive(t, s))
		})
	}
}
