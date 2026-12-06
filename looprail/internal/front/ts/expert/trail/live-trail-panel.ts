// live-trail-panel is the frame of the trail beside the Line view: a
// sidebar on the right on a desktop, whose left edge drags its width, and a
// sheet at the bottom on a phone, whose handle drags it to peek, half or
// full. Both collapse. It shows nothing by itself: it stays hidden until
// something mounts in it, as looprail.panel.
//
//   mount()           Shows the frame; answers { head, body }, where to put
//                     a title and controls, and what scrolls.
//   collapse(), open(), collapsed()
//   width()           The sidebar's width in pixels.
//   sheet(), sheet(s) The phone sheet's state: peek, half or full.
//   peek(what)        What the peek bar says: text or a node.
//
// It dispatches looprail-panel on document, with { width, collapsed,
// sheet }, when one of them changes. The width and whether it is collapsed
// last in localStorage.
namespace looprail.panel {
  // Sheet is the phone sheet's state.
  export type Sheet = 'peek' | 'half' | 'full';

  // Mount is where a title and controls go, and what scrolls.
  export interface Mount {
    head: HTMLElement;
    body: HTMLElement;
  }

  // Detail is the detail of looprail-panel.
  export interface Detail {
    width: number;
    collapsed: boolean;
    sheet: Sheet;
  }

  // Frame is the frame's elements, once built.
  interface Frame {
    host: HTMLElement;
    el: HTMLElement;
    grip: HTMLElement;
    badge: HTMLElement;
    handle: HTMLElement;
    peekText: HTMLElement;
    head: HTMLElement;
    body: HTMLElement;
  }

  const MIN = 300;
  const DEFAULT = 460;
  const SNAP = 240;
  const SHUT = 44;
  const PEEK = 52;
  const STEP = 20;
  const FAST = 80;
  const WIDTH_KEY = 'looprail-trail-width';
  const SHUT_KEY = 'looprail-trail-collapsed';
  const phone = window.matchMedia('(max-width: 899px)');
  let ui: Frame | null = null;
  let size = DEFAULT;
  let shut = false;
  let state: Sheet = 'peek';
  let shown = false;
  let told = '';

  function stored(key: string): string | null {
    try {
      return localStorage.getItem(key);
    } catch {
      return null;
    }
  }
  function store(key: string, value: string): void {
    try {
      localStorage.setItem(key, value);
    } catch {
      /* the choice lasts until the page reloads */
    }
  }
  function maxWidth(): number {
    return Math.max(MIN, Math.round(window.innerWidth * 0.7));
  }
  function clamp(w: number): number {
    return Math.max(MIN, Math.min(maxWidth(), Math.round(w)));
  }

  function tell(): void {
    const now = size + ' ' + shut + ' ' + state;
    if (now === told) return;
    told = now;
    const detail: Detail = { width: size, collapsed: shut, sheet: state };
    document.dispatchEvent(new CustomEvent('looprail-panel', { detail }));
  }

  function paint(): void {
    if (!ui) return;
    ui.el.style.setProperty('--lp-w', size + 'px');
    ui.host.classList.toggle('lp-shut', shut);
    ui.host.dataset.lpSheet = state;
    ui.grip.setAttribute('aria-valuemax', String(maxWidth()));
    ui.grip.setAttribute('aria-valuenow', String(shut ? MIN : size));
    ui.grip.setAttribute('aria-valuetext', shut ? 'collapsed' : size + ' pixels');
    ui.handle.setAttribute('aria-label', 'The trail, ' + state + ': drag or tap to resize');
    if (shown) tell();
  }

  function setWidth(w: number, save?: boolean): void {
    size = clamp(w);
    if (save) store(WIDTH_KEY, String(size));
    paint();
  }
  function setShut(off: boolean, save?: boolean): void {
    shut = !!off;
    if (save) store(SHUT_KEY, shut ? '1' : '');
    paint();
  }
  function setSheet(s: unknown): void {
    if (s !== 'peek' && s !== 'half' && s !== 'full') return;
    state = s;
    paint();
  }
  function cycle(): void {
    setSheet(state === 'peek' ? 'half' : state === 'half' ? 'full' : 'peek');
  }

  function say(f: Frame, text: string, snap?: boolean): void {
    f.badge.hidden = !text;
    f.badge.textContent = text || '';
    f.badge.classList.toggle('is-snap', !!snap);
  }

  function closest(e: Event, selector: string): Element | null {
    return e.target instanceof Element ? e.target.closest(selector) : null;
  }

  function on<E extends Event>(target: EventTarget, events: string, fn: (e: E) => void): void {
    events.split(' ').forEach((ev) => target.addEventListener(ev, fn as EventListener));
  }

  // wire follows the grip, the handle and the fold buttons of the frame f.
  function wire(f: Frame): void {
    // The grip: a drag below SNAP shuts the sidebar, and a drag out of the
    // shut edge opens it again.
    let drag: { x: number; w: number } | null = null;
    function gripDown(e: PointerEvent): void {
      if (e.button) return;
      e.preventDefault();
      try {
        f.grip.setPointerCapture(e.pointerId);
      } catch {
        /* a synthetic pointer has nothing to capture */
      }
      drag = { x: e.clientX, w: shut ? SHUT : size };
      f.host.classList.add('lp-dragging');
    }
    function gripMove(e: PointerEvent): void {
      if (!drag) return;
      const raw = drag.w + drag.x - e.clientX;
      if (raw < SNAP) {
        setShut(true);
        say(f, 'release: collapse', true);
        return;
      }
      setShut(false);
      setWidth(raw);
      say(f, size + 'px' + (raw < MIN ? ' · min' : size >= maxWidth() ? ' · max' : ''));
    }
    function gripUp(): void {
      if (!drag) return;
      drag = null;
      f.host.classList.remove('lp-dragging');
      say(f, '');
      setWidth(size, true);
      setShut(shut, true);
    }
    function gripKey(e: KeyboardEvent): void {
      const step = e.shiftKey ? FAST : STEP;
      switch (e.key) {
        case 'ArrowLeft':
          if (shut) setShut(false, true);
          else setWidth(size + step, true);
          break;
        case 'ArrowRight':
          if (shut) break;
          if (size - step < MIN) setShut(true, true);
          else setWidth(size - step, true);
          break;
        case 'Enter':
        case ' ':
          setShut(!shut, true);
          break;
        case 'Home':
          setShut(false, true);
          setWidth(MIN, true);
          break;
        case 'End':
          setShut(false, true);
          setWidth(maxWidth(), true);
          break;
        default:
          return;
      }
      e.preventDefault();
      e.stopPropagation();
    }

    // The sheet's handle: a drag sets its height and snaps on release to
    // the nearest state; a tap cycles the states.
    let pull: { y: number; h: number; moved: boolean } | null = null;
    function handleDown(e: PointerEvent): void {
      if (!phone.matches || e.button || closest(e, '.lp-fold')) return;
      try {
        f.handle.setPointerCapture(e.pointerId);
      } catch {
        /* a synthetic pointer has nothing to capture */
      }
      pull = { y: e.clientY, h: f.el.offsetHeight, moved: false };
      f.host.classList.add('lp-pulling');
    }
    function handleMove(e: PointerEvent): void {
      if (!pull) return;
      const dy = pull.y - e.clientY;
      if (Math.abs(dy) > 6) pull.moved = true;
      if (pull.moved) f.el.style.height = Math.max(PEEK, Math.min(f.host.clientHeight, pull.h + dy)) + 'px';
    }
    function handleUp(): void {
      if (!pull) return;
      const moved = pull.moved;
      const h = f.el.offsetHeight;
      const room = f.host.clientHeight;
      pull = null;
      f.host.classList.remove('lp-pulling');
      f.el.style.height = '';
      if (!moved) {
        cycle();
        return;
      }
      const snaps: Record<Sheet, number> = { peek: PEEK, half: room * 0.55, full: room };
      let best: Sheet = 'peek';
      (Object.keys(snaps) as Sheet[]).forEach((s) => {
        if (Math.abs(snaps[s] - h) < Math.abs(snaps[best] - h)) best = s;
      });
      setSheet(best);
    }

    on(f.grip, 'pointerdown', gripDown);
    on(f.grip, 'pointermove', gripMove);
    on(f.grip, 'pointerup pointercancel lostpointercapture', gripUp);
    on(f.grip, 'dblclick', () => {
      setShut(false, true);
      setWidth(DEFAULT, true);
    });
    on(f.grip, 'keydown', gripKey);
    on(f.handle, 'pointerdown', handleDown);
    on(f.handle, 'pointermove', handleMove);
    on(f.handle, 'pointerup pointercancel lostpointercapture', handleUp);
    on(f.handle, 'keydown', (e: KeyboardEvent) => {
      if (e.target !== f.handle || (e.key !== 'Enter' && e.key !== ' ')) return;
      e.preventDefault();
      cycle();
    });
    on(f.el, 'click', (e) => {
      if (closest(e, '.lp-fold')) setShut(true, true);
      else if (closest(e, '.lp-open')) setShut(false, true);
    });
    on(window, 'resize', () => setWidth(size));
  }

  function build(): Frame | null {
    if (ui) return ui;
    const host = document.querySelector<HTMLElement>('.railhost');
    if (!host) return null;
    // The frame is one static string, which the lint lets an HTML sink take:
    // its lines break only inside a tag, so they add no text, and
    // aria-valuemin is MIN. The chevron and the fold button appear twice.
    host.insertAdjacentHTML(
      'beforeend',
      `<aside class="lp" data-el="trail" aria-label="The trail of the run" hidden
        ><div class="lp-grip" data-el="trail-grip" role="separator" tabindex="0" aria-orientation="vertical" aria-label="Resize the trail" aria-valuemin="300"
          title="Drag to resize · double-click resets · arrows, Enter, Home and End when focused"
          ><span class="lp-wd" hidden></span></div
        ><div class="lp-peek" data-el="trail-sheet" role="button" tabindex="0"
          ><span class="lp-peek-t"></span
          ><span class="lp-peek-a"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6 3l5 5-5 5"/></svg></span
          ><button type="button" class="lp-fold" aria-label="Collapse the trail" title="Collapse the trail"
            ><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6 3l5 5-5 5"/></svg
            ><svg class="lp-min" viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 12.5h9"/></svg></button
        ></div
        ><div class="lp-top"
          ><div class="lp-head"></div
          ><button type="button" class="lp-fold" aria-label="Collapse the trail" title="Collapse the trail"
            ><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6 3l5 5-5 5"/></svg
            ><svg class="lp-min" viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 12.5h9"/></svg></button
        ></div
        ><div class="lp-body"></div
        ><button type="button" class="lp-open" aria-label="Open the trail" title="Open the trail">Trail</button
      ></aside>`,
    );
    // The HTML just added holds every part, so none is missing.
    const el = host.lastElementChild as HTMLElement;
    const part = (sel: string): HTMLElement => el.querySelector(sel) as HTMLElement;
    const f: Frame = {
      host,
      el,
      grip: part('.lp-grip'),
      badge: part('.lp-wd'),
      handle: part('.lp-peek'),
      peekText: part('.lp-peek-t'),
      head: part('.lp-head'),
      body: part('.lp-body'),
    };
    ui = f;
    const w = parseInt(stored(WIDTH_KEY) || '', 10);
    size = clamp(isNaN(w) ? DEFAULT : w);
    shut = stored(SHUT_KEY) === '1';
    wire(f);
    paint();
    return f;
  }

  looprail.kit.ready(() => {
    build();
  });

  export function mount(): Mount | null {
    const f = build();
    if (!f) return null;
    if (!shown) {
      shown = true;
      f.el.hidden = false;
      f.host.classList.add('has-lp');
      paint();
    }
    return { head: f.head, body: f.body };
  }
  export function collapse(): void {
    if (ui) setShut(true, true);
  }
  export function open(): void {
    if (ui) setShut(false, true);
  }
  export function collapsed(): boolean {
    return shut;
  }
  export function width(): number {
    return size;
  }
  export function sheet(s?: Sheet): Sheet {
    if (s !== undefined && ui) setSheet(s);
    return state;
  }
  export function peek(what: Node | string | number | null | undefined): void {
    const f = build();
    if (!f) return;
    if (what && typeof what === 'object' && what.nodeType) f.peekText.replaceChildren(what);
    else f.peekText.textContent = what == null ? '' : String(what);
  }
}

// The scripts still in JavaScript call it as window.looprailPanel.
window.looprailPanel = looprail.panel;
