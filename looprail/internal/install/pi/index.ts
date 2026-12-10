// looprail for pi: registers the looprail MCP server, shows the runs it
// starts live above the editor, draws its tool calls as step tables, tells
// the model when a run ends or asks a question, and adds /looprail.
//
// pi cannot call an MCP tool from a command, so /looprail and the answer
// dialog ask the model to make the call: the run stays owned by the MCP
// server pi started.

import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import type {
	ExtensionAPI,
	ExtensionCommandContext,
	ExtensionContext,
	Theme,
	ToolRenderers,
} from "@earendil-works/pi-coding-agent";
import { matchesKey, Text, truncateToWidth, visibleWidth, type Component, type TUI } from "@earendil-works/pi-tui";

const SERVER = "looprail";
const TOOL = /^(?:mcp__looprail__|looprail_)(.+)$/;
const KEY = "looprail";
// SERVER_POLL_HINT starts the hint looprail mcp adds to a start (startHint in
// internal/front/mcpserver).
const SERVER_POLL_HINT = "The run goes on after this answer.";
const PI_HINT =
	"The looprail pi extension shows the user every looprail run live, and sends you a message when a run ends or asks a question. After start_looprail or resume_looprail, do not long-poll get_looprail_status: end your turn and wait for that message, and call get_looprail_status only for details.";
const DEBOUNCE_MS = 150;
const TICK_MS = 1000;
const COLLAPSE_MS = 60_000;
const FORGET_MS = 15 * 60_000;
// A run found in the folder, not through a tool call, counts as active only
// while its record changed this recently, or while it waits for an answer:
// an interrupted run never ends.
const STALE_MS = 15 * 60_000;
const LOG_TAIL = 30;
const MAX_WIDGET_LINES = 16;
const MAX_RUN_STEPS = 8;
const LOOPRAILS_TTL_MS = 10_000;

type Tokens = { in: number; out: number; context?: number };

type Step = {
	name: string;
	kind?: string;
	status: string;
	loops?: number;
	error?: string;
	outcome?: string;
	started?: string;
	finished?: string;
	model?: string;
	input?: string;
	output?: string;
	tokens?: Tokens;
};

type Request = { id: string; kind: string; step?: string; item?: number; ask?: string };

// The JSON part of a status result: supervisor.Status.
type Status = {
	run_id: string;
	loop?: string;
	file?: string;
	dir: string;
	state: string;
	started?: string;
	finished?: string;
	exit?: number;
	steps?: Step[];
	pending?: Request[];
	errors?: string[];
	last_output?: string[];
};

type Question = { key: string; step: string; item?: number; ask: string };

type Run = {
	id: string;
	dir: string;
	looprail: string;
	state: string;
	started?: number;
	finished?: number;
	steps: Step[];
	pending: Request[];
	question?: Question;
	errors: string[];
	// fromTool says the run was seen in a tool result, so the model knows of it.
	fromTool: boolean;
	endedAt?: number;
	endSeen: boolean;
	// primed says the first look at the run is done. What that look finds,
	// an end or a question, is not news: the tool result, or the record the
	// run left before this session, already says it.
	primed: boolean;
	asked: Set<string>;
	dialog?: AbortController;
	watcher?: fs.FSWatcher;
	timer?: ReturnType<typeof setTimeout>;
	// readAt is the mtime of the state.json refresh last read, and logAt
	// that of the newest file of the run's own log.
	readAt?: number;
	logAt?: number;
};

const ENDED = new Set(["passed", "failed", "cancelled", "interrupted"]);
const ACTIVE = new Set(["running", "needs_input", "awaiting_inputs", "waiting"]);

export default function looprailExtension(pi: ExtensionAPI) {
	// With both a project and a global install pi loads two copies of this
	// extension, and keeps both. The first to register the server runs, and
	// the other steps aside, so nothing is registered, drawn or told the
	// model twice. pi lists the servers extensions registered in this load
	// of its extensions only: every load, as the trust check's first pass,
	// a reload or a new session, has its own, so each runs one copy.
	if (pi.getMcpServers().some((s) => s.name === SERVER)) return;
	try {
		pi.registerMcpServer(SERVER, { command: "looprail", args: ["mcp"], exposure: "direct" });
	} catch {
		// pi refuses a config it finds invalid: the rest still works.
	}

	const runs = new Map<string, Run>();
	let ctx: ExtensionContext | undefined;
	let tui: TUI | undefined;
	let ticker: ReturnType<typeof setInterval> | undefined;
	let hinted = false;
	let open = false;
	let status: string | undefined;

	// A project-scope server keeps its runs under the project, and a global
	// one (looprail install --global) under the home folder, for every project.
	// LOOPRAIL_RUN_DIR replaces both with one folder, .tmp/agents/looprail/runs when unset.
	const sharedRuns = () => (ctx ? path.resolve(ctx.cwd, process.env.LOOPRAIL_RUN_DIR || ".tmp/agents/looprail/runs") : "");
	const runsDirs = (): string[] => {
		if (!ctx) return [];
		if (sharedRuns()) return [sharedRuns()];
		return [...new Set([path.join(ctx.cwd, ".looprail", "runs"), path.join(os.homedir(), ".looprail", "runs")])];
	};
	const runsDir = () => (ctx ? sharedRuns() || path.join(ctx.cwd, ".looprail", "runs") : "");
	const inProject = (file: unknown) => {
		if (typeof file !== "string" || !ctx) return false;
		const rel = path.relative(ctx.cwd, file);
		return rel !== "" && !rel.startsWith("..") && !path.isAbsolute(rel);
	};
	const runDir = (id: string) => runsDirs().map((d) => path.join(d, id)).find((d) => fs.existsSync(d)) ?? path.join(runsDir(), id);
	// seen is each run folder's state.json mtime when discover last read it.
	const seen = new Map<string, number>();

	function track(id: string, dir: string, fromTool: boolean): Run {
		let r = runs.get(id);
		if (!r) {
			r = { id, dir, looprail: id, state: "running", steps: [], pending: [], errors: [], fromTool, endSeen: false, primed: false, asked: new Set() };
			runs.set(id, r);
			watch(r);
		}
		if (fromTool) r.fromTool = true;
		return r;
	}

	function watch(r: Run) {
		try {
			r.watcher = fs.watch(r.dir, () => {
				if (r.timer) clearTimeout(r.timer);
				r.timer = setTimeout(() => refresh(r), DEBOUNCE_MS);
			});
			r.watcher.on("error", () => unwatch(r));
		} catch {
			// The folder may not exist yet; the ticker reads it.
		}
		refresh(r);
	}

	function unwatch(r: Run) {
		r.watcher?.close();
		r.watcher = undefined;
		if (r.timer) clearTimeout(r.timer);
		r.timer = undefined;
	}

	// refresh reads the run's state.json and the questions in its own logs.
	function refresh(r: Run) {
		const file = path.join(r.dir, "state.json");
		r.readAt = mtime(file);
		r.logAt = logTime(r.dir);
		const st = readJSON(file);
		if (!st) return;
		r.looprail = st.loop || r.looprail;
		r.steps = Array.isArray(st.steps) ? st.steps : r.steps;
		r.started = st.started ? Date.parse(st.started) : r.started;
		r.finished = st.finished ? Date.parse(st.finished) : undefined;
		const before = r.state;
		if (typeof st.exit === "number") {
			if (r.state !== "cancelled") r.state = st.exit === 0 ? "passed" : "failed";
		} else if (!ENDED.has(r.state)) {
			r.question = openQuestion(r.dir);
			if (r.question) r.state = "needs_input";
			else if (r.state === "needs_input" && r.pending.length === 0) r.state = "running";
		}
		changed(r, before, false);
	}

	function fromStatus(s: Status) {
		// A status listing names every run the server knows, old ended ones
		// too: only the live ones, and those already shown, belong above the
		// editor.
		if (ENDED.has(s.state) && !runs.has(s.run_id)) return;
		const r = track(s.run_id, s.dir, true);
		const before = r.state;
		r.looprail = s.loop || s.file || r.looprail;
		r.state = s.state;
		r.steps = s.steps ?? r.steps;
		r.pending = s.pending ?? [];
		r.errors = s.errors ?? [];
		r.started = s.started ? Date.parse(s.started) : r.started;
		r.finished = s.finished ? Date.parse(s.finished) : r.finished;
		for (const p of r.pending) if (p.kind === "question") r.asked.add(questionKey(p.step ?? "", p.item, p.ask ?? ""));
		r.readAt = r.logAt = undefined;
		changed(r, before, true);
	}

	function changed(r: Run, before: string, fromTool: boolean) {
		if (!r.primed) {
			r.primed = true;
			if (ENDED.has(r.state)) {
				r.endedAt = Date.now();
				r.endSeen = true;
			}
			if (r.question) r.asked.add(r.question.key);
			redraw();
			return;
		}
		if (ENDED.has(r.state) && !ENDED.has(before)) {
			r.endedAt = Date.now();
			if (!fromTool && !r.endSeen) ended(r);
			r.endSeen = true;
		}
		if (!ENDED.has(r.state)) {
			r.endSeen = false;
			r.endedAt = undefined;
		}
		if (r.state !== "needs_input") closeDialog(r);
		if (r.state === "needs_input" && r.question && !r.asked.has(r.question.key)) {
			r.asked.add(r.question.key);
			ask(r, r.question);
		}
		redraw();
	}

	function ended(r: Run) {
		const failed = r.steps.find((s) => s.status === "failed");
		let text = `looprail run ${r.id} (${r.looprail}) ${r.state} after ${elapsed(r.started, r.finished)}: ${stepCount(r)} steps passed.`;
		if (failed) text += ` Step ${failed.name} failed${failed.error ? `: ${firstLine(failed.error)}` : ""}.`;
		if (!r.fromTool) {
			// Another session or a terminal owns the run: tell the user only.
			if (ctx?.hasUI) ctx.ui.notify(text, r.state === "passed" ? "info" : "warning");
			return;
		}
		text += " Call get_looprail_status for the details, and report the outcome to the user.";
		pi.sendMessage({ customType: KEY, content: text, display: true, details: { run: r.id, state: r.state } }, { triggerTurn: true, deliverAs: "followUp" });
	}

	// ask tells the user and the model that a run waits. It opens no dialog
	// by itself: one that popped up while the user typed would take their
	// keys as the answer. /looprail answer opens it.
	function ask(r: Run, q: Question) {
		const where = questionWhere(q);
		if (!r.fromTool) {
			if (ctx?.hasUI) ctx.ui.notify(`looprail run ${r.id} asks (${where}): ${q.ask}. Another session or a terminal runs it, so answer it there.`, "info");
			return;
		}
		if (ctx?.hasUI) ctx.ui.notify(`looprail run ${r.id} asks (${where}): ${q.ask}. Answer it here or with /looprail answer.`, "info");
		pi.sendMessage(
			{ customType: KEY, content: `looprail run ${r.id} waits for an answer in step ${where}: ${q.ask}\nAsk the user, then answer with provide_looprail_input.`, display: true, details: { run: r.id } },
			{ triggerTurn: true, deliverAs: "followUp" },
		);
	}

	async function answerCommand(c: ExtensionCommandContext, arg: string) {
		const waiting = [...runs.values()].filter((r) => r.fromTool && r.state === "needs_input" && r.question);
		const r = arg ? runs.get(arg) : waiting.length === 1 ? waiting[0] : undefined;
		if (!r && !arg && waiting.length > 1 && c.hasUI) {
			const labels = waiting.map((w) => `${w.id} · ${questionWhere(w.question!)}: ${w.question!.ask}`);
			const picked = await c.ui.select("Answer which run?", labels);
			if (picked !== undefined) return answerCommand(c, waiting[labels.indexOf(picked)].id);
			return;
		}
		if (!r?.question || r.state !== "needs_input" || !r.fromTool) {
			c.ui.notify(arg ? `looprail run ${arg} has no open question.` : "No looprail run waits for an answer.", "info");
			return;
		}
		const q = r.question;
		const where = questionWhere(q);
		let answer: string | undefined;
		if (c.hasUI) {
			const dialog = new AbortController();
			r.dialog = dialog;
			answer = await c.ui.input(`${r.id} · ${where}: ${q.ask}`, "your answer", { signal: dialog.signal });
			if (r.dialog === dialog) r.dialog = undefined;
			if (dialog.signal.aborted) return;
		}
		if (answer === undefined || answer.trim() === "") return;
		tell(c, `Answer the looprail run ${r.id}'s question in step ${where} with provide_looprail_input, run_id ${JSON.stringify(r.id)} and text ${JSON.stringify(answer)}. Do not ask me again.`);
	}

	// closeDialog closes an answer dialog whose question is no longer open.
	function closeDialog(r: Run) {
		r.dialog?.abort();
		r.dialog = undefined;
	}

	function tell(c: ExtensionContext, text: string) {
		pi.sendUserMessage(text, c.isIdle() ? undefined : { deliverAs: "followUp" });
	}

	// discover follows the unfinished runs of this project. It reads a run's
	// state.json only when it changed since the last look.
	function discover() {
		const now = Date.now();
		for (const root of runsDirs()) {
			let names: string[];
			try {
				names = fs.readdirSync(root);
			} catch {
				continue;
			}
			for (const name of names) {
				if (runs.has(name)) continue;
				const dir = path.join(root, name);
				const stateFile = path.join(dir, "state.json");
				const changedAt = mtime(stateFile);
				if (seen.get(dir) === changedAt) continue;
				seen.set(dir, changedAt);
				// A run that waits for an answer writes nothing until it gets one,
				// so it counts as active however old its question, while the
				// looprail running it lives.
				if (now - Math.max(changedAt, logTime(dir)) > STALE_MS && !(alive(dir) && openQuestion(dir))) continue;
				const st = readJSON(stateFile);
				// The home folder holds a global server's runs of every project.
				if (!st || typeof st.exit === "number" || (root !== runsDir() && !inProject(st.file))) continue;
				track(name, dir, false);
			}
		}
	}

	function tick() {
		discover();
		const now = Date.now();
		for (const r of runs.values()) {
			if (r.endedAt && now - r.endedAt > FORGET_MS) {
				unwatch(r);
				runs.delete(r.id);
				continue;
			}
			if (ENDED.has(r.state)) continue;
			if (!r.watcher) watch(r);
			// A missed watch event, or a tool result older than the record, is
			// put right here: state.json is the truth for the steps. The log,
			// under logs/, is not watched, so a question shows here.
			else if (mtime(path.join(r.dir, "state.json")) !== r.readAt || logTime(r.dir) !== r.logAt) refresh(r);
		}
		redraw();
	}

	function redraw() {
		const c = ctx;
		if (!c?.hasUI) return;
		const counts = new Map<string, number>();
		for (const r of runs.values()) if (ACTIVE.has(r.state)) counts.set(r.state, (counts.get(r.state) ?? 0) + 1);
		const text = counts.size ? "lr: " + [...counts].map(([s, n]) => `${n} ${s.replace("_", " ")}`).join(" · ") : undefined;
		if (text !== status) {
			status = text;
			c.ui.setStatus(KEY, text);
		}
		if (c.mode !== "tui") return;
		if (runs.size === 0) {
			if (open) c.ui.setWidget(KEY, undefined);
			open = false;
			return;
		}
		if (!open) {
			open = true;
			c.ui.setWidget(KEY, (t, theme) => {
				tui = t;
				return {
					render: (width: number) => widgetLines(theme).map((l) => truncateToWidth(l, width)),
					invalidate: () => {},
				};
			});
		}
		tui?.requestRender();
	}

	function widgetLines(theme: Theme): string[] {
		const now = Date.now();
		const lines: string[] = [];
		for (const r of runs.values()) {
			if (r.endedAt && now - r.endedAt > COLLAPSE_MS) {
				lines.push(`${stateIcon(theme, r.state)} ${theme.bold(r.id)} ${theme.fg("muted", `${r.looprail} · ${r.state} · ${elapsed(r.started, r.finished)} · ${stepCount(r)} steps · ${tokenText(total(r.steps))}`)}`);
				continue;
			}
			lines.push(runHeader(theme, r));
			lines.push(...widgetSteps(theme, r.steps));
			if (r.state === "needs_input" && r.question) lines.push(theme.fg("warning", `  ? ${r.question.step}: ${r.question.ask}`));
		}
		if (lines.length <= MAX_WIDGET_LINES) return lines;
		return [...lines.slice(0, MAX_WIDGET_LINES - 1), theme.fg("muted", `  … ${lines.length - MAX_WIDGET_LINES + 1} more lines: /looprail details shows a run in full`)];
	}

	// widgetSteps keeps a long run short: the settled steps before the first
	// open one fold into one line.
	function widgetSteps(theme: Theme, steps: Step[]): string[] {
		if (steps.length <= MAX_RUN_STEPS) return stepLines(theme, steps, false);
		let first = steps.findIndex((s) => s.status !== "passed" && s.status !== "skipped");
		if (first < 0) first = steps.length;
		const fold = Math.min(first, steps.length - MAX_RUN_STEPS + 1);
		const head = fold > 0 ? [theme.fg("muted", `  ${stateIcon(theme, "passed")} ${plural(fold, "step")} done`)] : [];
		const shown = steps.slice(fold, fold + MAX_RUN_STEPS - head.length - 1);
		const rest = steps.length - fold - shown.length;
		return [...head, ...stepLines(theme, shown, false), theme.fg("muted", `  … ${plural(rest, "more step")}`)];
	}

	pi.on("session_start", (_event, c) => {
		ctx = c;
		discover();
		if (ticker) clearInterval(ticker);
		ticker = setInterval(tick, TICK_MS);
		redraw();
	});

	pi.on("session_shutdown", (_event, c) => {
		if (ticker) clearInterval(ticker);
		ticker = undefined;
		for (const r of runs.values()) {
			unwatch(r);
			closeDialog(r);
		}
		runs.clear();
		if (c.hasUI) {
			c.ui.setStatus(KEY, undefined);
			if (c.mode === "tui") c.ui.setWidget(KEY, undefined);
		}
		open = false;
		status = undefined;
		tui = undefined;
		ctx = undefined;
		looprails = undefined;
		seen.clear();
	});

	pi.on("tool_result", (event) => {
		if (!TOOL.test(event.toolName)) return;
		for (const s of statuses(event.content)) fromStatus(s);
		// The server tells every client to poll after a start; in pi this
		// extension reports back, so that advice is replaced.
		if (!event.content.some((p) => p.type === "text" && p.text.startsWith(SERVER_POLL_HINT))) return;
		return {
			content: event.content.map((p) => (p.type === "text" && p.text.startsWith(SERVER_POLL_HINT) ? { type: "text" as const, text: PI_HINT } : p)),
		};
	});

	pi.on("before_agent_start", () => {
		if (hinted) return;
		hinted = true;
		return {
			message: {
				customType: KEY,
				display: false,
				content:
					PI_HINT,
			},
		};
	});

	pi.registerToolRenderer((toolName, next) => {
		const m = TOOL.exec(toolName);
		if (!m || !RENDERED.has(m[1])) return next();
		return renderers(m[1]);
	});

	pi.registerCommand("looprail", {
		description: "looprails: list runs, or start, answer, resume, cancel or show one",
		getArgumentCompletions: async (prefix) => {
			const [sub, ...rest] = prefix.split(/\s+/);
			if (rest.length === 0) {
				return SUBCOMMANDS.filter((s) => s.startsWith(sub)).map((s) => ({ value: s + " ", label: s }));
			}
			const arg = rest.join(" ");
			const names = sub === "start" ? (await listLooprails()).map((w) => w.name || w.file) : runNames();
			return names.filter((n) => n.startsWith(arg)).map((n) => ({ value: `${sub} ${n}`, label: n }));
		},
		handler: async (args, c) => {
			const [sub, ...rest] = args.trim().split(/\s+/).filter(Boolean);
			const arg = rest.join(" ");
			switch (sub) {
				case undefined:
				case "list":
					return listCommand(c);
				case "answer":
					return answerCommand(c, arg);
				case "start":
					return startCommand(c, arg);
				case "resume":
				case "cancel":
				case "details": {
					const id = arg || (await pickRun(c));
					if (!id) return;
					if (sub === "details") return details(c, id);
					return act(c, sub, id);
				}
				default:
					c.ui.notify(`Usage: /looprail [list | start <looprail> | answer [run] | resume <run> | cancel <run> | details <run>]`, "warning");
			}
		},
	});

	function runNames(): string[] {
		const names = new Set<string>();
		for (const d of runsDirs()) {
			try {
				for (const n of fs.readdirSync(d)) names.add(n);
			} catch {
				// No runs in that scope.
			}
		}
		return [...names].sort();
	}

	// listProjectRuns lists the project's runs from both scopes: a global
	// server's runs of other projects are left out.
	async function listProjectRuns(c: ExtensionContext): Promise<RunInfo[]> {
		const project = await listRuns(c, c.cwd);
		const home = os.homedir();
		const global = sharedRuns() || path.resolve(home) === path.resolve(c.cwd) ? [] : (await listRuns(c, home)).filter((info) => inProject(info.file));
		const list = [...project, ...global].sort((a, b) => (b.started ?? "").localeCompare(a.started ?? ""));
		for (const info of list) {
			const r = runs.get(info.run);
			if (r) info.state = r.state;
		}
		return list;
	}

	async function listRuns(c: ExtensionContext, dir: string): Promise<RunInfo[]> {
		const res = await pi.exec("looprail", ["runs", "--json", "--dir", dir], { cwd: c.cwd, timeout: 20_000 });
		if (res.code !== 0) throw new Error(res.stderr.trim() || `looprail runs exited ${res.code}`);
		return (JSON.parse(res.stdout) ?? []) as RunInfo[];
	}

	// listLooprails is cached a little: completion calls it on every key.
	let looprails: { at: number; list: Promise<Looprail[]> } | undefined;
	function listLooprails(): Promise<Looprail[]> {
		if (!ctx) return Promise.resolve([]);
		if (!looprails || Date.now() - looprails.at > LOOPRAILS_TTL_MS) looprails = { at: Date.now(), list: readLooprails(ctx.cwd) };
		return looprails.list;
	}

	async function readLooprails(cwd: string): Promise<Looprail[]> {
		const res = await pi.exec("looprail", ["list", "--json", "--dir", cwd], { cwd, timeout: 20_000 });
		if (res.code !== 0) return [];
		try {
			return (JSON.parse(res.stdout).loops ?? []) as Looprail[];
		} catch {
			return [];
		}
	}

	async function pickRun(c: ExtensionCommandContext): Promise<string | undefined> {
		if (!c.hasUI) {
			c.ui.notify("Name the run: /looprail <resume|cancel|details> <run>", "warning");
			return undefined;
		}
		let list: RunInfo[];
		try {
			list = await listProjectRuns(c);
		} catch (err) {
			c.ui.notify(`looprail runs failed: ${String(err)}`, "error");
			return undefined;
		}
		if (list.length === 0) {
			c.ui.notify("No looprail runs in this project.", "info");
			return undefined;
		}
		const labels = list.map(runLabel);
		const picked = await c.ui.select("looprail runs", labels);
		return picked === undefined ? undefined : list[labels.indexOf(picked)]?.run;
	}

	async function listCommand(c: ExtensionCommandContext) {
		let list: RunInfo[];
		try {
			list = await listProjectRuns(c);
		} catch (err) {
			c.ui.notify(`looprail runs failed: ${String(err)}`, "error");
			return;
		}
		if (list.length === 0) {
			c.ui.notify("No looprail runs in this project. Start one with /looprail start.", "info");
			return;
		}
		if (!c.hasUI) {
			c.ui.notify(list.map(runLabel).join("\n"), "info");
			return;
		}
		const labels = list.map(runLabel);
		const picked = await c.ui.select("looprail runs", labels);
		if (picked === undefined) return;
		const info = list[labels.indexOf(picked)];
		const known = runs.get(info.run);
		const waits = known?.fromTool === true && known.state === "needs_input";
		const action = await c.ui.select(`${info.run}: ${info.loop}`, waits ? ["Answer", "Details", "Cancel"] : ["Details", "Resume", "Cancel"]);
		if (action === "Answer") return answerCommand(c, info.run);
		if (action === "Details") return details(c, info.run, info.dir);
		if (action === "Resume") return act(c, "resume", info.run);
		if (action === "Cancel") return act(c, "cancel", info.run);
	}

	function act(c: ExtensionCommandContext, what: "resume" | "cancel", id: string) {
		const tool = what === "resume" ? "resume_looprail" : "cancel_looprail";
		tell(c, `${what === "resume" ? "Resume" : "Cancel"} the looprail run ${id}: call ${tool} with run_id ${JSON.stringify(id)}, then tell me in one line what it says.`);
	}

	async function startCommand(c: ExtensionCommandContext, arg: string) {
		const all = await listLooprails();
		let wf = all.find((w) => w.name === arg || w.file === arg);
		if (!wf && arg && !c.hasUI) {
			tell(c, `Start the looprail ${arg} with start_looprail.`);
			return;
		}
		if (!wf) {
			if (!c.hasUI) {
				c.ui.notify("Name the looprail: /looprail start <looprail>", "warning");
				return;
			}
			const valid = all.filter((w) => !w.errors?.length);
			if (valid.length === 0) {
				c.ui.notify("No valid looprails found. looprail list shows why.", "warning");
				return;
			}
			const labels = valid.map((w) => `${w.name || path.basename(w.file)} (${w.scope})${w.description ? ` · ${w.description}` : ""}`);
			const picked = await c.ui.select("Start which looprail?", labels);
			if (picked === undefined) return;
			wf = valid[labels.indexOf(picked)];
		}
		const inputs: Record<string, unknown> = {};
		if (c.hasUI) {
			for (const field of wf.inputs ?? []) {
				const value = await askField(c, field);
				if (value === CANCELLED) return;
				if (value !== undefined) inputs[field.name] = value;
			}
		}
		const given = Object.keys(inputs).length ? ` and the inputs ${JSON.stringify(inputs)}` : "";
		tell(c, `Start the looprail ${wf.file} with start_looprail${given}, then tell me in one line that it started.`);
	}

	async function details(c: ExtensionCommandContext, id: string, dir?: string) {
		const r = runs.get(id) ?? track(id, dir ?? runDir(id), false);
		refresh(r);
		if (c.mode !== "tui") {
			c.ui.notify([runHeader(c.ui.theme, r), ...stepLines(c.ui.theme, r.steps, true)].join("\n"), "info");
			return;
		}
		await c.ui.custom<void>(
			(t, theme, _keys, done) => {
				const timer = setInterval(() => t.requestRender(), TICK_MS);
				const view: Component & { dispose(): void } = {
					render(width: number) {
						const lines = [runHeader(theme, r), ...stepLines(theme, r.steps, true)];
						const running = r.steps.find((s) => s.status === "running") ?? r.steps.at(-1);
						if (running) {
							lines.push("", theme.fg("accent", `Log of ${running.name}:`));
							lines.push(...logTail(r.dir, running.name).map((l) => theme.fg("dim", l)));
						}
						lines.push("", theme.fg("muted", "Esc or q closes."));
						const border = theme.fg("border", "─".repeat(width));
						// An overlay draws over the transcript: pad every line to the full
						// width so nothing shows through.
						return [border, ...lines.map((l) => pad(truncateToWidth(" " + l, width), width)), border];
					},
					handleInput(data: string) {
						if (matchesKey(data, "escape") || data === "q") done();
					},
					invalidate() {},
					dispose() {
						clearInterval(timer);
					},
				};
				return view;
			},
			{ overlay: true },
		);
	}
}

type RunInfo = { run: string; dir: string; loop: string; file?: string; state: string; steps: string; resumable: boolean; started?: string };

type Schema = { type?: string | string[]; enum?: unknown[] };

type Field = { name: string; description?: string; default?: unknown; schema?: Schema };

type Looprail = { name?: string; description?: string; scope: string; file: string; inputs?: Field[]; errors?: unknown[] };

const SUBCOMMANDS = ["list", "start", "answer", "resume", "cancel", "details"];

const RENDERED = new Set(["start_looprail", "resume_looprail", "get_looprail_status", "cancel_looprail", "provide_looprail_input"]);

const CANCELLED = Symbol("cancelled");

// kindOf is the first type of a schema that is not null, or "" when it has none.
function kindOf(s: Schema | undefined): string {
	const types = Array.isArray(s?.type) ? s.type : s?.type ? [s.type] : [];
	return types.find((t) => t !== "null") ?? "";
}

async function askField(c: ExtensionCommandContext, f: Field): Promise<unknown> {
	const title = `${f.name}${f.description ? `: ${f.description}` : ""}`;
	const kind = kindOf(f.schema);
	if (f.schema?.enum?.length) {
		const labels = f.schema.enum.map((v) => (typeof v === "string" ? v : JSON.stringify(v)));
		const v = await c.ui.select(title, labels);
		return v === undefined ? CANCELLED : f.schema.enum[labels.indexOf(v)];
	}
	if (kind === "boolean") {
		const v = await c.ui.select(title, ["true", "false"]);
		return v === undefined ? CANCELLED : v === "true";
	}
	const shown = kind === "array" || kind === "object" ? `JSON ${kind}` : kind || "text";
	const placeholder = f.default === undefined ? shown : `${shown}, empty for ${JSON.stringify(f.default)}`;
	const v = await c.ui.input(title, placeholder);
	if (v === undefined) return CANCELLED;
	if (v === "") return undefined;
	if (kind === "integer" || kind === "number") {
		const n = Number(v);
		return Number.isNaN(n) ? v : n;
	}
	if (kind === "array" || kind === "object") {
		try {
			return JSON.parse(v);
		} catch {
			return v;
		}
	}
	return v;
}

function renderers(tool: string): ToolRenderers {
	return {
		renderCall: (args, theme) => new Text(callLine(theme, tool, (args ?? {}) as Record<string, unknown>), 0, 0),
		renderResult: (result, { expanded, isPartial }, theme) => {
			if (isPartial) return new Text(theme.fg("warning", "…"), 0, 0);
			const text = result.content.map((p) => (p.type === "text" ? p.text : "")).join("\n");
			const all = statuses(result.content);
			if (all.length === 0) return new Text(theme.fg(result.isError ? "error" : "muted", expanded ? text : firstLine(text)), 0, 0);
			const lines: string[] = [];
			for (const s of all) {
				if (tool === "cancel_looprail" || tool === "provide_looprail_input") {
					lines.push(`${stateIcon(theme, s.state)} ${theme.bold(s.run_id)} ${theme.fg("muted", s.state)}${s.pending?.length ? theme.fg("warning", ` · waits on ${s.pending.map((p) => p.id).join(", ")}`) : ""}`);
					continue;
				}
				lines.push(statusHeader(theme, s));
				lines.push(...stepLines(theme, s.steps ?? [], expanded));
				for (const p of s.pending ?? []) lines.push(theme.fg("warning", `  ? ${p.id}${p.step ? ` (${p.step})` : ""}: ${p.ask ?? p.kind}`));
				if (expanded) {
					for (const e of s.errors ?? []) lines.push(theme.fg("error", `  error: ${e}`));
					if (s.last_output?.length) lines.push(theme.fg("muted", "  last output:"), ...s.last_output.map((l) => theme.fg("dim", `    ${l}`)));
				}
			}
			return new Text(lines.join("\n"), 0, 0);
		},
	};
}

function callLine(theme: Theme, tool: string, a: Record<string, unknown>): string {
	const title = theme.fg("toolTitle", theme.bold("looprail "));
	const run = typeof a.run_id === "string" ? theme.fg("accent", a.run_id) : "";
	switch (tool) {
		case "start_looprail": {
			const inputs = a.inputs && typeof a.inputs === "object" ? theme.fg("dim", ` ${JSON.stringify(a.inputs)}`) : "";
			return `${title}start ${theme.fg("accent", String(a.file ?? ""))}${a.mode === "continue" ? " (continue)" : ""}${inputs}`;
		}
		case "resume_looprail":
			return `${title}resume ${run}`;
		case "cancel_looprail":
			return `${title}cancel ${run}`;
		case "get_looprail_status":
			return `${title}status ${run || "all runs"}${a.wait_seconds ? theme.fg("dim", ` (waits up to ${a.wait_seconds}s)`) : ""}`;
		case "provide_looprail_input": {
			const what = typeof a.text === "string" ? JSON.stringify(a.text) : a.inputs ? JSON.stringify(a.inputs) : a.continue !== undefined ? `continue ${a.continue}` : "";
			return `${title}answer ${run}${a.id ? ` ${a.id}` : ""}: ${theme.fg("dim", what)}`;
		}
	}
	return `${title}${tool}`;
}

// statuses finds the JSON parts of a result: one Status, or {"runs": [...]}.
function statuses(content: ReadonlyArray<{ type: string; text?: string }>): Status[] {
	const out: Status[] = [];
	for (const p of content) {
		if (p.type !== "text" || !p.text || p.text[0] !== "{") continue;
		let v: unknown;
		try {
			v = JSON.parse(p.text);
		} catch {
			continue;
		}
		if (isStatus(v)) out.push(v);
		else if (v && typeof v === "object" && Array.isArray((v as { runs?: unknown }).runs)) out.push(...(v as { runs: unknown[] }).runs.filter(isStatus));
	}
	return out;
}

function isStatus(v: unknown): v is Status {
	return !!v && typeof v === "object" && typeof (v as Status).run_id === "string" && typeof (v as Status).dir === "string" && typeof (v as Status).state === "string";
}

function runHeader(theme: Theme, r: Run): string {
	return `${stateIcon(theme, r.state)} ${theme.bold(r.id)} ${theme.fg("muted", `${r.looprail} · ${r.state} · ${elapsed(r.started, r.finished)} · ${tokenText(total(r.steps))}`)}`;
}

function statusHeader(theme: Theme, s: Status): string {
	const started = s.started ? Date.parse(s.started) : undefined;
	const finished = s.finished ? Date.parse(s.finished) : undefined;
	return `${stateIcon(theme, s.state)} ${theme.bold(s.run_id)} ${theme.fg("muted", `${s.loop || s.file || ""} · ${s.state} · ${elapsed(started, finished)} · ${tokenText(total(s.steps ?? []))}`)}`;
}

function stepLines(theme: Theme, steps: Step[], full: boolean): string[] {
	const width = Math.max(4, ...steps.map((s) => s.name.length));
	const lines: string[] = [];
	for (const s of steps) {
		const started = s.started ? Date.parse(s.started) : undefined;
		const finished = s.finished ? Date.parse(s.finished) : undefined;
		const cells = [
			`  ${stateIcon(theme, s.status)} ${s.name.padEnd(width)}`,
			theme.fg("muted", (s.model || "-").padEnd(14)),
			theme.fg("muted", (started ? elapsed(started, finished) : "-").padStart(7)),
			theme.fg("muted", (s.tokens?.context ? `ctx ${short(s.tokens.context)}` : s.tokens ? short(s.tokens.in + s.tokens.out) : "-").padStart(9)),
		];
		const note = s.error ? theme.fg("error", firstLine(s.error)) : theme.fg("dim", firstLine(s.output || ""));
		lines.push(`${cells.join(" ")} ${note}`);
		if (full) {
			if (s.input) lines.push(theme.fg("dim", `      input: ${s.input}`));
			if (s.output) lines.push(theme.fg("dim", `      output: ${s.output}`));
			if (s.error) lines.push(theme.fg("error", `      error: ${s.error}`));
		}
	}
	return lines;
}

function stateIcon(theme: Theme, state: string): string {
	switch (state) {
		case "passed":
			return theme.fg("success", "✓");
		case "skipped":
			return theme.fg("muted", "–");
		case "failed":
			return theme.fg("error", "✗");
		case "cancelled":
		case "interrupted":
			return theme.fg("warning", "■");
		case "running":
		case "waiting":
			return theme.fg("accent", "●");
		case "needs_input":
		case "awaiting_inputs":
			return theme.fg("warning", "?");
		default:
			return theme.fg("dim", "○");
	}
}

function runLabel(info: RunInfo): string {
	return `${info.run} · ${info.loop} · ${info.state} · ${info.steps}${info.resumable ? " · resumable" : ""}`;
}

function stepCount(r: Run): string {
	return `${r.steps.filter((s) => s.status === "passed" || s.status === "skipped").length}/${r.steps.length}`;
}

function total(steps: Step[]): Tokens | undefined {
	let t: Tokens | undefined;
	for (const s of steps) {
		if (!s.tokens) continue;
		t ??= { in: 0, out: 0, context: 0 };
		t.in += s.tokens.in;
		t.out += s.tokens.out;
		t.context = (t.context ?? 0) + (s.tokens.context ?? 0);
	}
	return t;
}

function tokenText(t: Tokens | undefined): string {
	if (!t) return "no tokens yet";
	return `${short(t.in)} in · ${short(t.out)} out${t.context ? ` · ctx ${short(t.context)}` : ""}`;
}

function short(n: number): string {
	if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
	if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
	return String(n);
}

function elapsed(from?: number, to?: number): string {
	if (!from || Number.isNaN(from)) return "-";
	const s = Math.max(0, Math.round(((to && !Number.isNaN(to) ? to : Date.now()) - from) / 1000));
	if (s < 60) return `${s}s`;
	if (s < 3600) return `${Math.floor(s / 60)}m${String(s % 60).padStart(2, "0")}s`;
	return `${Math.floor(s / 3600)}h${String(Math.floor((s % 3600) / 60)).padStart(2, "0")}m`;
}

function firstLine(s: string): string {
	return s.split("\n", 1)[0];
}

function questionKey(step: string, item: number | undefined, ask: string): string {
	return `${step}\u0000${item ?? ""}\u0000${ask}`;
}

// LOG_READ is how much of a log file is read at a time, from its end: a
// file can be large, and what is wanted is near its end. LOG_MAX bounds how
// much of one file is read, so a huge file cannot stall the ticker.
const LOG_READ = 256 * 1024;
const LOG_MAX = 64 * 1024 * 1024;

// A LogRecord is the part of a line of the run's logs that the extension
// reads. Every line of every file under logs/ holds the other keys too.
type LogRecord = { seq?: number; kind?: string; step?: string; item?: number | null; text?: string; data?: { id?: string } | null };

// numbered lists the entries of a folder whose names are numbers, as
// sessions (0001) and log files (000001.jsonl) are, oldest first.
function numbered(dir: string, suffix: string): string[] {
	try {
		return fs
			.readdirSync(dir)
			.filter((n) => n.endsWith(suffix) && /^\d+$/.test(n.slice(0, n.length - suffix.length)))
			.sort((a, b) => parseInt(a, 10) - parseInt(b, 10));
	} catch {
		return [];
	}
}

// runLogFiles is the files of the run's own logs, logs/<session>/looprail/,
// in session and file order: the last is the newest.
function runLogFiles(dir: string): string[] {
	const out: string[] = [];
	for (const session of numbered(path.join(dir, "logs"), "")) {
		const folder = path.join(dir, "logs", session, "looprail");
		for (const f of numbered(folder, ".jsonl")) out.push(path.join(folder, f));
	}
	return out;
}

// logTime is when the run's own logs last changed, 0 when there are none.
function logTime(dir: string): number {
	return mtime(runLogFiles(dir).at(-1) ?? "");
}

// chunks is a log file's whole lines, read from its end LOG_READ bytes at a
// time, newest first. It cuts the file at newline bytes, so a character is
// never split, and a line that starts in an earlier chunk goes with it.
function* chunks(file: string): Generator<string> {
	let fd: number;
	try {
		fd = fs.openSync(file, "r");
	} catch {
		return;
	}
	try {
		const size = fs.fstatSync(fd).size;
		let end = size;
		let head = Buffer.alloc(0);
		while (end > 0 && size - end < LOG_MAX) {
			const start = Math.max(0, end - LOG_READ);
			const buf = Buffer.alloc(end - start);
			fs.readSync(fd, buf, 0, buf.length, start);
			end = start;
			const text = Buffer.concat([buf, head]);
			if (start === 0) {
				yield text.toString("utf8");
				return;
			}
			// What comes before the first newline is the end of a line that
			// starts earlier.
			const nl = text.indexOf(10);
			head = nl < 0 ? text : text.subarray(0, nl);
			if (nl >= 0) yield text.subarray(nl + 1).toString("utf8");
		}
	} catch {
		return;
	} finally {
		fs.closeSync(fd);
	}
}

// parse is the records of some lines. A line that does not parse, as the
// last one is while it is written, is skipped.
function parse(text: string): LogRecord[] {
	const out: LogRecord[] = [];
	for (const line of text.split("\n")) {
		if (!line.trim()) continue;
		try {
			const rec = JSON.parse(line);
			if (rec && typeof rec === "object") out.push(rec);
		} catch {
			continue;
		}
	}
	return out;
}

// readRecords is the records at the end of a log file: the last LOG_READ
// bytes of it, or its last line when that is longer.
function readRecords(file: string): LogRecord[] {
	for (const text of chunks(file)) return parse(text);
	return [];
}

// backward is a log file's records, newest first, read only as far as the
// caller goes.
function* backward(file: string): Generator<LogRecord> {
	for (const text of chunks(file)) {
		const recs = parse(text);
		for (let i = recs.length - 1; i >= 0; i--) yield recs[i];
	}
}

// openQuestion is the newest question of the run's newest session that no
// answer followed. An answer names its question by the id in its data, or
// by its step and item when it has none, and a later question in the same
// place replaces an earlier one. A question of an earlier session can no
// longer be answered. The session's logs are read from their end, only as
// far as that question: without one, all of them, which the run's own logs,
// holding no step's output, keep small.
function openQuestion(dir: string): Question | undefined {
	const files = runLogFiles(dir).reverse();
	const session = path.dirname(path.dirname(files[0] ?? ""));
	const settled = new Set<string>();
	for (const file of files) {
		if (path.dirname(path.dirname(file)) !== session) break;
		for (const rec of backward(file)) {
			if (rec.kind !== "question" && rec.kind !== "answer") continue;
			const step = rec.step ?? "";
			const item = typeof rec.item === "number" ? rec.item : undefined;
			const where = rec.data?.id ? `id\u0000${rec.data.id}` : `${step}\u0000${item ?? ""}`;
			if (rec.kind === "question" && !settled.has(where)) {
				const ask = rec.text ?? "";
				return { key: questionKey(step, item, ask), step, item, ask };
			}
			settled.add(where);
		}
	}
	return undefined;
}

// logTail is the end of the step's records in the newest session: its
// stderr, result and output records, as their text. The folders of the
// step's runs are told apart by the record's step, not by their names.
function logTail(dir: string, step: string): string[] {
	const logs = path.join(dir, "logs");
	const session = numbered(logs, "").at(-1);
	if (!session) return ["(no log records yet)"];
	const root = path.join(logs, session);
	const found: LogRecord[] = [];
	let folders: string[];
	try {
		folders = fs.readdirSync(root);
	} catch {
		return ["(the logs could not be read)"];
	}
	for (const name of folders) {
		if (name === "looprail") continue;
		const last = numbered(path.join(root, name), ".jsonl").at(-1);
		if (!last) continue;
		for (const rec of readRecords(path.join(root, name, last))) {
			if (rec.step === step && (rec.kind === "stderr" || rec.kind === "result" || rec.kind === "output")) found.push(rec);
		}
	}
	if (found.length === 0) return ["(no stderr, result or output records yet)"];
	found.sort((a, b) => (a.seq ?? 0) - (b.seq ?? 0));
	return found.slice(-LOG_TAIL).map((r) => r.text ?? "");
}

function readJSON(file: string): any {
	try {
		return JSON.parse(fs.readFileSync(file, "utf8"));
	} catch {
		return undefined;
	}
}

function mtime(file: string): number {
	try {
		return fs.statSync(file).mtimeMs;
	} catch {
		return 0;
	}
}

// alive says the looprail process running the run still lives: run.lock
// holds its PID, and keeps it after the process dies.
function alive(dir: string): boolean {
	const pid = parseInt(readText(path.join(dir, "run.lock")), 10);
	if (!(pid > 0)) return false;
	try {
		process.kill(pid, 0);
		return true;
	} catch (err) {
		return (err as NodeJS.ErrnoException).code === "EPERM";
	}
}

function readText(file: string): string {
	try {
		return fs.readFileSync(file, "utf8");
	} catch {
		return "";
	}
}

function questionWhere(q: Question): string {
	return q.item === undefined ? q.step : `${q.step}, item ${q.item}`;
}

function pad(line: string, width: number): string {
	return line + " ".repeat(Math.max(0, width - visibleWidth(line)));
}

function plural(n: number, noun: string): string {
	return `${n} ${noun}${n === 1 ? "" : "s"}`;
}
