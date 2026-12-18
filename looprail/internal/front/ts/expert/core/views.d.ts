// The views the live page holds as the server sends them: the Go structs of
// internal/front/web and the design event of internal/protocol/events, which
// live.ts (core/) reads and the other live scripts take from it. A time is
// the text of an RFC 3339 time.

interface LooprailTokens {
  in: number;
  out: number;
  context?: number;
  unknown?: boolean;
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
  // status is its latest status update, and statuses the earlier ones,
  // oldest first.
  status?: LooprailOperatorStatus;
  statuses?: LooprailOperatorStatus[];
}

// LooprailOperatorStatus is a status update the operator posted: eta says
// when the work ends, no earlier than from and no later than to, both
// times, and what that rests on; with none the estimate is unknown. Its
// source is operator for the operator's own range and computed for
// looprail's, and its check, on the operator's, is a sentence that gives
// looprail's range, shown when the middles of the two ranges are more
// than about 3 times apart.
interface LooprailOperatorStatus {
  headline: string;
  detail?: string;
  worries?: string[];
  eta?: { from: string; to: string; basis?: string; source?: string; check?: string };
  confidence?: string;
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
  // idle says the running run waits only on wait steps, so it shows as
  // waiting (LRP-0041).
  idle?: boolean;
  exit?: number | null;
  end?: string;
  verdict?: string;
  resume?: string;
  // kept says which steps of a stopped run keep a signal sent now.
  kept?: string;
  changes?: LooprailChanges;
  outputs?: Record<string, unknown>;
  // inputs are the inputs of each run, by the prefix its steps show under.
  inputs?: Record<string, Record<string, unknown>>;
  pause?: string;
  controls?: boolean;
  control_note?: string;
  operator?: LooprailOperatorView;
  // migrate is the offer to update the files the run ended at, once it
  // ended with no design.
  migrate?: LooprailMigrateEndView;
}

// LooprailMigrateEndView is the offer to update the files a run ended at,
// with no design: the looprail, whether a step was left by hand, each
// file's places, and what the run chose: update, cancel, or none.
interface LooprailMigrateEndView {
  file: string;
  by_hand: boolean;
  files: { path: string; places?: LooprailMigratePlace[] }[];
  chose?: string;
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
  // title is the title the operator gave the run of a looprail step's item,
  // which names it in place of its label.
  title?: string;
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
  wait?: LooprailWaitView;
}

// LooprailWaitView is what a wait step, or its item, waits on while it
// waits: the step's description, the condition, as file or signal, and since when.
// No person answers it. waited, left and facts are the server's words for
// it, as every front end says them: how long it waited, the time left of
// its timeout, and the rest, such as attempt 2 of 3 or last status 503.
// signal is the step a release or a failure names, set only while it
// takes one (LRP-0044).
interface LooprailWaitView {
  description: string;
  until?: string;
  since?: string;
  attempt?: number;
  attempts?: number;
  waited?: string;
  left?: string;
  facts?: string[];
  signal?: string;
}

// LooprailDesignWait is a wait step's condition and settings, as the
// design event writes them: a template as its text, never its value.
interface LooprailDesignWait {
  until: string;
  timeout?: string;
  retries?: number;
  retry_delay?: string;
  path?: string;
  delete_file?: string[];
  command?: string[];
  api?: {
    url: string;
    method: string;
    poll: string;
    wait_status?: number[];
    fail_status?: number[];
    max_unanswered: number;
  };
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
  // shown is name with each looprail step's item in it named by its
  // run's title, as run-waves[wave 3]/code; absent when none has one.
  shown?: string;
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
  wait?: LooprailWaitView;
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
  tracked?: boolean;
  dirty?: boolean;
  backup?: string;
  writable?: boolean;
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
  warnings?: LooprailMigrateWarning[];
  actions: { id: string; key: string; label: string }[];
}

// LooprailMigrateWarning is a file the run loads that will not load once
// the files are updated: kind is newer, failed or does_not_load, line the
// line every front end shows for it and listed the lines under it.
interface LooprailMigrateWarning {
  path: string;
  step?: string;
  kind: string;
  version?: string;
  messages: string[];
  line: string;
  listed?: string[];
}

// LooprailOperatorResponse is the run's operator's response once it
// investigated a failure.
interface LooprailOperatorResponse {
  verdict: string;
  what_happened: string;
  likely_cause?: string;
  confidence?: string;
  recommended?: { choice: string; text?: string; evidence?: string };
  fix?: {
    number: number;
    kind: string;
    description: string;
    commands?: string[];
    script?: boolean;
    verify?: string[];
    brief?: string;
    reverts?: string;
    checked?: string[];
  };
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
  // items, min_items, max_items and unique_items are an array's, which
  // live-grid.js draws as a grid.
  items?: LooprailFormItems;
  min_items?: number;
  max_items?: number;
  unique_items?: boolean;
}

// LooprailFormItems is what an array field's items are: a primitive type,
// with the values of a string enum and its bounds, or an object, whose
// properties are the grid's columns, and whose other keys, when it allows
// them, are what extra says: a type of '' for any value.
interface LooprailFormItems extends LooprailFormValue {
  columns?: (LooprailFormValue & { name: string; title?: string; description?: string; required?: boolean })[];
  extra?: LooprailFormValue;
}

// LooprailFormValue is the type of a list's item, or of a property of an
// object item, with its enum and its bounds, which the grid checks as it is
// typed.
interface LooprailFormValue {
  type: string;
  enum?: string[];
  minimum?: number;
  maximum?: number;
  exclusive_minimum?: number;
  exclusive_maximum?: number;
  min_length?: number;
  max_length?: number;
  pattern?: string;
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
  // command is the command an operator_command question asks a person to
  // run.
  command?: { run: string; cwd: string; why?: string };
  // source is agent for a question a step's agent asks; question_kind
  // marks a typed question, an agent's or a human step's with input, and
  // the rest of these describe it.
  source?: string;
  prompt?: string;
  question_kind?: string;
  // options are a choice question's, each under its group's heading, and
  // picked at the start when selected.
  options?: { id: string; label?: string; description?: string; group?: string; selected?: boolean }[];
  form?: LooprailFormField[];
  default?: unknown;
  attachments?: LooprailAttachment[];
  proposal?: { value?: unknown; text?: string; evidence?: string };
  uploads?: string[];
  // authorize is the sign-in form's (LRP-0046): the MCP servers to sign
  // in to, where each stands, and the link of the one open.
  authorize?: LooprailAuthorize;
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
  wait?: LooprailDesignWait;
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
  outcome?: string;
  said?: string;
}

interface LooprailReply {
  status: number;
  body: LooprailReplyBody;
}

// LooprailAuthorize is the sign-in form: the authorize event as it came.
interface LooprailAuthorize {
  id: string;
  file?: string;
  step?: string;
  redirect: string;
  servers: LooprailAuthorizeServer[];
  // harnesses are the agent harnesses to sign in to, on a form of
  // harnesses, whose servers is empty; intake takes its pastes and inputs.
  harnesses?: LooprailAuthorizeHarness[];
  intake?: string;
}

// LooprailAuthorizeHarness is one agent harness of the sign-in form. state
// is pending, waiting, choose, open, failed, signed-in or skipped; method
// is the id of the method it signs in with, link the address to open once
// it gave one, redirect the address that link's browser comes back to,
// terminal the last lines a terminal method printed, and error why it
// failed, or what it waits for.
interface LooprailAuthorizeHarness {
  name: string;
  command: string[];
  agents?: string[];
  state: string;
  methods?: LooprailAuthorizeMethod[];
  method?: string;
  link?: string;
  redirect?: string;
  terminal?: string[];
  hint?: string;
  skippable?: boolean;
  error?: string;
}

// LooprailAuthorizeMethod is one way a harness signs in: type agent, where
// the harness signs in itself, or terminal, where looprail runs its login
// command, args after the first word of the harness's command.
interface LooprailAuthorizeMethod {
  id: string;
  name: string;
  description?: string;
  type: string;
  args?: string[];
}

// LooprailAuthorizeServer is one server of the sign-in form. state is
// pending, waiting, open, failed or signed-in; link is set while it is
// open, and error says why it failed, or what it waits for.
interface LooprailAuthorizeServer {
  name: string;
  url: string;
  issuer?: string;
  scopes?: string[];
  state: string;
  link?: string;
  error?: string;
}
