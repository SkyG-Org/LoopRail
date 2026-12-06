// The shapes of live-modal.ts, the shell of the live page's modals, whose
// API its header gives: the options make takes, and the modal it returns.

interface LooprailModalOptions {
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
}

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
