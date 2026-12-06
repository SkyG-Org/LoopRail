// The globals of live.ts (ts/expert/core/), the core of the live page, whose
// API its header gives: window.looprailLive is the alias of its namespace,
// looprail.live, which must stay assignable to LooprailLive. With them are
// the views it holds as the server sends them: the Go structs of
// internal/front/web and the design event of internal/front/events. A time
// is the text of an RFC 3339 time. The tests read every globals*.d.ts with
// --checkJs, as globals.d.ts says.

interface LooprailTokens {
  in: number;
  out: number;
  context?: number;
}

interface LooprailChanges {
  added: number;
  removed: number;
  files_edited?: number;
  files_read: number;
}

interface LooprailFiles {
  read?: string[];
  read_dropped?: number;
  edited?: string[];
  edited_dropped?: number;
  commands?: string[];
  commands_dropped?: number;
}

// LooprailOperatorView is the run's operator, as the run view holds it.
interface LooprailOperatorView {
  state?: string;
  error?: string;
  note?: string;
  ask?: boolean;
  reflecting?: boolean;
  stop?: boolean;
}

// LooprailRunView is the run view, run(). Before the first run event it is
// { state: 'starting' }.
interface LooprailRunView {
  loop?: string;
  title?: string;
  retitle?: boolean;
  dir?: string;
  checkpoint?: string;
  root?: string;
  state: string;
  exit?: number | null;
  end?: string;
  verdict?: string;
  resume?: string;
  changes?: LooprailChanges;
  outputs?: Record<string, unknown>;
  // inputs are the inputs of each run, by the prefix its steps show under.
  // A run's are any, not unknown: live-records.js copies them into an object
  // it then adds each to, which unknown values would not let it.
  inputs?: Record<string, any>;
  pause?: string;
  controls?: boolean;
  control_note?: string;
  operator?: LooprailOperatorView;
}

// LooprailLiveLine is a line of a step's output, of the item it names.
interface LooprailLiveLine {
  item?: number | null;
  kind: string;
  text: string;
}

// LooprailAttemptView is an earlier run of a step or of an item. kind and
// status are optional, though the server always sends them: live-model.js
// lists a step view beside its attempts as one run each, which a step view
// with no kind could not be.
interface LooprailAttemptView {
  kind?: string;
  loop?: number;
  retry?: number;
  feedback?: string;
  items?: LooprailItemView[];
  status?: string;
  started?: string;
  finished?: string;
  output?: string;
  error?: string;
  outputs?: Record<string, unknown>;
  recent?: LooprailLiveLine[];
  outcome?: string;
  labels?: string[];
  lines?: Record<number, LooprailLiveLine[]>;
  begun?: Record<number, string>;
  start_state?: string;
}

// LooprailRoundView is a round of a looprail step's loop.
interface LooprailRoundView {
  n: number;
  name: string;
  status: string;
  started?: string;
  finished?: string;
  items?: number;
}

// LooprailItemView is a for_each item of a step.
interface LooprailItemView {
  attempts?: LooprailAttemptView[];
  dropped?: number;
  index: number;
  label?: string;
  status: string;
  error?: string;
  outcome?: string;
  started?: string;
  finished?: string;
  model?: string;
  output?: string;
  tokens?: LooprailTokens;
  outputs?: Record<string, unknown>;
  ended?: string;
  start_state?: string;
}

// LooprailStepView is a step view, step(name), named as checks[1]/probe or
// by its loop path. name, path, status and loops are optional, though the
// server always sends them: the scripts read a step they may not hold as
// step(name) || {}, and live-outputs.js lists a step view beside its
// attempts, which would not type-check if they were required. With strict
// mode off, a read sees no difference.
interface LooprailStepView {
  attempts?: LooprailAttemptView[];
  dropped?: number;
  cut?: number[];
  name?: string;
  path?: string;
  loop_path?: string;
  earlier?: boolean;
  kind?: string;
  status?: string;
  loops?: number;
  rounds?: LooprailRoundView[];
  accepted?: boolean;
  error?: string;
  outcome?: string;
  started?: string;
  finished?: string;
  model?: string;
  input?: string;
  output?: string;
  tokens?: LooprailTokens;
  changes?: LooprailChanges;
  files?: LooprailFiles;
  waiting?: string;
  outputs?: Record<string, unknown>;
  retry?: number;
  feedback?: string;
  items?: LooprailItemView[];
  recent?: LooprailLiveLine[];
  labels?: string[];
  lines?: Record<number, LooprailLiveLine[]>;
  begun?: Record<number, string>;
  tools?: number;
  output_log?: string;
  note?: string;
  start_state?: string;
}

// LooprailLimitView is a limit in use, by its key in limits(). in_use is
// optional, though the server always sends it: live-setup.js reads a limit
// it may not hold as limits()[key] || {}.
interface LooprailLimitView {
  max?: number;
  in_use?: number;
  waiting?: number;
}

// LooprailField is an input as a form draws it. Its schema is JSON Schema,
// which LooprailSchema reads.
interface LooprailField {
  name: string;
  schema?: Record<string, unknown>;
  describe: string;
  description?: string;
  required: boolean;
  default?: string;
  given?: string;
}

interface LooprailFieldError {
  field: string;
  msg: string;
}

interface LooprailConfirmInput extends LooprailField {
  value: string;
  source: string;
}

interface LooprailConfirmAgent {
  name: string;
  models: string[];
  pinned?: number | null;
}

interface LooprailConfirmLimit {
  key: string;
  max?: number;
  source: string;
}

// LooprailConfirmView is the confirmation a request of the kind confirm
// shows.
interface LooprailConfirmView {
  file?: string;
  inputs: LooprailConfirmInput[];
  agents?: LooprailConfirmAgent[];
  limits?: LooprailConfirmLimit[];
  kinds?: LooprailConfirmLimit[];
}

interface LooprailMigratePlace {
  fix: string;
  text: string;
  field?: string;
  line?: number;
}

interface LooprailMigrateFile {
  path: string;
  version: string;
  step?: string;
  automatic: number;
  by_hand: number;
  diff?: string;
  tracked: boolean;
  dirty: boolean;
  backup?: string;
  writable: boolean;
  places?: LooprailMigratePlace[];
  counts: string;
}

// LooprailMigrateView is the offer to update the files a request of the
// kind migrate shows.
interface LooprailMigrateView {
  file: string;
  from_version: string;
  to_version: string;
  by_hand: boolean;
  files: LooprailMigrateFile[];
  actions: { id: string; key: string; label: string }[];
}

// LooprailOperatorResponse is the run's operator's response once it
// investigated a failure.
interface LooprailOperatorResponse {
  verdict: string;
  what_happened: string;
  likely_cause?: string;
  confidence?: string;
  recommended?: { choice: string; text?: string; evidence?: string };
  fix?: { number: number; kind: string; description: string; commands?: string[]; brief?: string };
  access_missing?: { what: string; why?: string }[];
  would_help?: string[];
  looked_at?: string[];
  ruled_out?: string[];
}

// LooprailFailure is the failure a failover's question carries. error is
// optional, though the server always sends it: live-failure.js reads a
// request's as r.failure || {}.
interface LooprailFailure {
  error?: string;
  output?: string;
  log?: string;
  summary?: string;
  reply?: string;
  session_error?: string;
  operator?: LooprailOperatorResponse;
}

interface LooprailFormField {
  name: string;
  type: string;
  title?: string;
  description?: string;
  enum?: string[];
  required?: boolean;
  default?: unknown;
}

interface LooprailAttachment {
  name: string;
  label?: string;
  size?: number;
  type?: string;
  image?: boolean;
}

// LooprailRequestView is an open request, requests(): something the run
// waits for a person to answer.
interface LooprailRequestView {
  id: string;
  kind: string;
  step?: string;
  path?: string;
  item?: number | null;
  ask?: string;
  fields?: LooprailField[];
  confirm?: LooprailConfirmView;
  migrate?: LooprailMigrateView;
  errors?: LooprailFieldError[];
  dir?: string;
  saved?: string;
  finished?: string[];
  why?: string;
  choices?: string[];
  failure?: LooprailFailure;
  about?: string;
  source?: string;
  prompt?: string;
  question_kind?: string;
  options?: { id: string; label?: string; description?: string }[];
  form?: LooprailFormField[];
  default?: unknown;
  attachments?: LooprailAttachment[];
  proposal?: { value?: unknown; text?: string; evidence?: string };
  uploads?: string[];
  // elsewhere marks a request answered where the run was started, which no
  // server sends now; live-requests.js, live-failure.js and live-line.js
  // still show such a request read-only.
  elsewhere?: boolean;
}

// LooprailRecord is a log record as the server sends it, with its id.
interface LooprailRecord {
  v: number;
  seq: number;
  at: string;
  session: number;
  source: string;
  kind: string;
  step: string;
  loop_path?: string;
  loop: number;
  item: number | null;
  block: string;
  text: string;
  data: unknown;
  id: string;
}

// LooprailTurn is a turn of the run's operator.
interface LooprailTurn {
  id?: string;
  n?: number;
  kind: string;
  step?: string;
  item?: number | null;
  steps?: string[];
  ask?: string;
  queued: string;
  started?: string;
  ended?: string;
  outcome?: string;
  verdict?: string;
  result?: string;
  error?: string;
  reply?: string;
}

interface LooprailOpLine {
  n: number;
  kind: string;
  text: string;
}

// LooprailOpTurn is a running turn of the operator with its lines so far.
interface LooprailOpTurn extends LooprailTurn {
  lines?: LooprailOpLine[];
}

// LooprailWork is what the operator does now, work().
interface LooprailWork {
  current?: LooprailOpTurn | null;
  running?: LooprailOpTurn[];
  queue?: LooprailTurn[];
}

// LooprailStateView is the state view of one run that keeps a state.
interface LooprailStateView {
  key: string;
  prefix: string;
  values: Record<string, unknown>;
  changes: number;
  entries: Record<
    string,
    {
      changes: number;
      writers: string[];
      last: { step: string; loop: number; item?: number | null; op: string; at: string };
    }
  >;
  units: { step: string; loop: number; item?: number | null; changes: Record<string, number> }[];
}

// LooprailDesignState is an entry of a looprail's [state], in the design
// event.
interface LooprailDesignState {
  name: string;
  description?: string;
  default?: unknown;
  schema?: Record<string, unknown>;
}

interface LooprailDesignEventStep {
  step: string;
  kind: string;
  description?: string;
  needs?: string[];
  on_fail?: string;
  for_each?: string;
  brief?: string;
  agents?: string[];
  state?: string[];
  state_file?: boolean;
  takes?: { step: string; output: string }[];
  runs?: {
    looprail: string;
    description?: string;
    path: string;
    state?: LooprailDesignState[];
    state_outputs?: Record<string, string>;
  };
}

interface LooprailDesignAgent {
  name: string;
  lifetime: string;
  llm: { provider?: string; model?: string; command?: string[] }[];
  files: string[];
}

// LooprailDesignEvent is the run's design event, design(), as the runner
// sent it.
interface LooprailDesignEvent {
  event: string;
  looprail: string;
  description?: string;
  path: string;
  state?: LooprailDesignState[];
  steps: LooprailDesignEventStep[];
  agents?: LooprailDesignAgent[];
  limits?: Record<string, number>;
}

// LooprailReplyBody is what a post or a read answers with. Each answers
// with some of these: error whenever it failed, gone once looprail stopped
// serving the page, aborted once a signal stopped it, and the rest as the
// header of live.ts says for each call.
interface LooprailReplyBody {
  ok?: boolean;
  error?: string;
  errors?: LooprailFieldError[];
  gone?: boolean;
  aborted?: boolean;
  turn?: LooprailTurn;
  answer?: string;
  reflection?: string;
  note?: string;
  issues?: string[];
  transcript?: string;
  path?: string;
  files?: string[];
  output?: string;
  brief?: string | null;
  lines?: { N: number; Kind: string; Text: string }[];
  state?: Record<string, unknown>;
  records?: LooprailRecord[];
  before?: string;
  after?: string;
  count?: number;
  capped?: boolean;
}

interface LooprailReply {
  status: number;
  body: LooprailReplyBody;
}

interface LooprailLive {
  design(): LooprailDesignEvent | null;
  kinds(): Record<string, number>;
  onDesign(fn: (design: LooprailDesignEvent) => void | Promise<unknown>): void;
  run(): LooprailRunView;
  step(name: string): LooprailStepView | null;
  all(): LooprailStepView[];
  executions(path: string): LooprailStepView[];
  // refs gives the values the run has for references at path, as
  // looprailMarkdown's refs takes them, or null when no run of it is drawn.
  refs(path: string): ((ref: string) => string | undefined) | null;
  status(path: string): string | null;
  requests(): LooprailRequestView[];
  limits(): Record<string, LooprailLimitView>;
  over(): boolean;
  end(): string;
  gone(): boolean;
  following(): boolean;
  onPaint(fn: (paths: Set<string>, all: boolean) => void): void;
  onBefore(fn: () => void): void;
  answer(id: string, body: object): Promise<LooprailReply>;
  upload(id: string, file: File): Promise<LooprailReply>;
  control(action: string): Promise<LooprailReply>;
  ask(question: string, signal?: AbortSignal): Promise<LooprailReply>;
  reflect(signal?: AbortSignal): Promise<LooprailReply>;
  note(step: string): Promise<LooprailReply>;
  answerAt(path: string, item?: number | null): boolean;
  says(status: string): string;
  again(v: LooprailStepView | LooprailItemView | null | undefined): boolean;
  elapsed(from: string | null | undefined, to?: string | null): string;
  records(): LooprailRecord[];
  onRecord(fn: (record: LooprailRecord) => void): void;
  work(): LooprailWork | null;
  turns(): LooprailTurn[];
  keepTurn(t: LooprailTurn): void;
  onOperator(fn: () => void): void;
  stop(id: string): Promise<LooprailReply>;
  title(text: string): Promise<LooprailReply>;
  transcript(n: number): Promise<LooprailReply>;
  output(step: string, item?: number | null): Promise<LooprailReply>;
  brief(path: string): Promise<LooprailReply>;
  content(of: string, params: Record<string, unknown>): Promise<LooprailReply>;
  states(): LooprailStateView[];
  state(key: string): LooprailStateView | null;
  onState(fn: (view: LooprailStateView, fresh: boolean) => void): void;
  since(): number;
}

interface Window {
  looprailLive: LooprailLive;
  looprailIcons: Record<string, string>;
  looprailFrames: Record<string, string[]>;
}
