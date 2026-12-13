// The --std events the simple page's server draws the page from, as
// protocol/events defines them, and the replies the page posts. They are
// declared once, here, for the page's script; TestEventTypesMatchTheProtocol
// holds each field to the JSON of protocol/events.

declare namespace Std {
  interface DesignTake {
    step: string;
    output: string;
  }

  interface DesignStep {
    step: string;
    kind: string;
    description?: string;
    needs?: string[];
    on_fail?: string;
    for_each?: string;
    takes?: DesignTake[];
  }

  interface Design {
    event: 'design';
    looprail: string;
    description?: string;
    path: string;
    steps: DesignStep[];
    limits?: Record<string, number>;
  }

  type StepStatus = 'pending' | 'running' | 'passed' | 'failed' | 'skipped';

  interface Step {
    event: 'step';
    step: string;
    loop_path?: string;
    item?: number;
    label?: string;
    status: StepStatus;
    loops: number;
    accepted?: boolean;
    outcome?: string;
    started_at?: string;
    finished_at?: string;
    outputs?: Record<string, unknown>;
  }

  interface Option {
    id: string;
    label?: string;
    description?: string;
    group?: string;
    selected?: boolean;
  }

  interface Failure {
    error: string;
    output?: string;
    summary?: string;
  }

  type QuestionKind = 'text' | 'confirm' | 'choice' | 'multi_choice' | 'form';

  interface Question {
    event: 'question';
    id: string;
    step: string;
    item?: number;
    ask: string;
    choices?: string[];
    failure?: Failure;
    about?: string;
    source?: string;
    kind?: QuestionKind;
    options?: Option[];
    default?: unknown;
  }

  interface Limit {
    max?: number;
    in_use: number;
    waiting?: number;
  }

  interface Limits {
    event: 'limits';
    limits: Record<string, Limit>;
  }

  type RunState = 'starting' | 'running' | 'done';

  interface Run {
    event: 'run';
    state: RunState;
    pause?: string;
    controls?: boolean;
  }

  type End = 'passed' | 'failed' | 'cancelled' | 'interrupted';

  interface Done {
    event: 'done';
    exit: number;
    end?: End;
    outputs?: Record<string, unknown>;
  }

  // Control is what a control reply asks of the run.
  type Control = 'pause' | 'resume' | 'kill';
}
