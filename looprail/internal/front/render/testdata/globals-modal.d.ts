// The globals of live-modal.ts, the shell of the live page's modals, whose
// API its header gives. It is looprail.modal, and window.looprailModal is
// its alias for the scripts still in JavaScript, until the last task of
// #930 removes it. The tests read every globals*.d.ts with --checkJs, as
// globals.d.ts says.

interface LooprailModalPart {
  ov: HTMLElement;
  scrim: HTMLElement;
  sheet: HTMLElement;
  head: HTMLElement;
  body: HTMLElement;
  foot: HTMLElement;
  name: string;
  open(from?: Element | null): boolean;
  close(quiet?: boolean, why?: string): void;
  isOpen(): boolean;
  focusIn(): void;
  busy(on: boolean): void;
  key(e: KeyboardEvent): void;
}

interface LooprailModal {
  make(opts: {
    el: string;
    size?: string;
    tint?: string;
    label?: string;
    describe?: string;
    cls?: { ov?: string; scrim?: string; sheet?: string; head?: string; body?: string; foot?: string };
    close?: string;
    answers?: string;
    first?: () => Element | null;
    fallback?: () => Element | null;
    onKey?: (e: KeyboardEvent) => boolean;
    onOpen?: () => void;
    onClose?: (why: string) => void;
  }): LooprailModalPart | null;
  open(): LooprailModalPart | null;
  openName(): string;
  other(): boolean;
  busy(): boolean;
  onFree(fn: () => void): () => void;
  queue: { add(key: string, fn: () => void): void; remove(key: string): void; has(key: string): boolean };
  hold(fn: () => void): void;
  toast(words: string): void;
}

interface Window {
  looprailModal: LooprailModal;
}
