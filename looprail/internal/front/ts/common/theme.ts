// The Theme button opens a dialog of three choices: the mode (the device's,
// light or dark), the style (one of eleven palettes) and the colour vision
// the kinds and states are moved apart for. A change shows at once, as the
// three attributes of <html> theme.css reads, and is saved at once, with no
// Apply: on a page the server serves, which prints the attributes itself,
// to ~/.looprail/config.toml through a theme reply; on any other, such as a
// page looprail render wrote, in the browser's localStorage, which
// theme-head.js applies before the next load paints.
namespace looprail.theme {
  export interface Look {
    mode: string;
    style: string;
    vision: string;
  }

  export type Choice = keyof Look;

  export const choices: Choice[] = ['mode', 'style', 'vision'];

  export const defaults: Look = { mode: 'auto', style: 'autumn', vision: 'none' };

  // The values each choice takes, in the dialog's order.
  export const values: Record<Choice, string[]> = {
    mode: ['auto', 'light', 'dark'],
    style: ['autumn', 'hearth', 'oat', 'ink-and-cream', 'clay', 'moss', 'plum', 'harbour', 'tidewater', 'kingfisher', 'letterpress'],
    vision: ['none', 'protanopia', 'deuteranopia', 'tritanopia'],
  };

  // The dataset key of <html> each choice sets; its default sets none.
  const attrs: Record<Choice, 'theme' | 'palette' | 'vision'> = { mode: 'theme', style: 'palette', vision: 'vision' };

  // The localStorage keys of a page the server does not serve. The mode
  // keeps looprail-theme, the key of the sun and moon button before it.
  export const stores: Record<Choice, string> = { mode: 'looprail-theme', style: 'looprail-theme-style', vision: 'looprail-color-vision' };

  // normal is look with each value it does not know as its default.
  export function normal(look: Partial<Record<Choice, unknown>>): Look {
    const out = { ...defaults };
    for (const c of choices) {
      const v = look[c];
      if (typeof v === 'string' && values[c].includes(v)) out[c] = v;
    }
    return out;
  }

  // hint is the line under Mode: what the device shows now under auto,
  // else that the mode stays.
  export function hint(mode: string, deviceDark: boolean): string {
    if (mode === 'auto') return 'This device is in ' + (deviceDark ? 'dark' : 'light') + ' mode now.';
    return 'Stays ' + mode + ', whatever the device does.';
  }

  // refused is the status line of a save that failed, with the reason it
  // was given.
  export function refused(reason: string): string {
    const why = reason.trim().replace(/[.\s]+$/, '') || 'the save failed';
    return 'Not saved: ' + why + '. This tab keeps your choice.';
  }

  // read is the look <html> shows.
  export function read(root: HTMLElement): Look {
    return normal({ mode: root.dataset.theme, style: root.dataset.palette, vision: root.dataset.vision });
  }

  // apply shows look on <html>, each default as no attribute.
  export function apply(root: HTMLElement, look: Look): void {
    for (const c of choices) {
      if (look[c] === defaults[c]) delete root.dataset[attrs[c]];
      else root.dataset[attrs[c]] = look[c];
    }
  }

  // served says the server serves the page and keeps its look in the
  // config file: it marks <html> so, and a copy of the page saved to a
  // file and opened from it is not served.
  export function served(root: HTMLElement): boolean {
    return root.dataset.themeStore === 'config' && /^https?:$/.test(location.protocol);
  }


  // start wires the page's Theme button, when it has one, to a dialog it
  // adds to the body.
  function start(): void {
    const root = document.documentElement;
    const opener = document.getElementById('theme-open');
    if (!opener) return;
    const dlg = document.createElement('dialog');
    dlg.className = 'thm';
    dlg.id = 'theme-dialog';
    dlg.setAttribute('aria-labelledby', 'thm-title');
    // Its options are the values above, in the same order.
    dlg.innerHTML = `<div class="thm-head"><h2 id="thm-title">Theme</h2><button class="thm-x" type="button" data-thm-close aria-label="Close">×</button></div>
<div class="thm-body">
<div class="thm-row"><label for="thm-mode">Mode</label>
<select id="thm-mode" data-thm="mode" aria-describedby="thm-mode-hint"><option value="auto">Auto — follow this device</option><option value="light">Light</option><option value="dark">Dark</option></select>
<p class="thm-hint" id="thm-mode-hint" data-thm-device></p></div>
<div class="thm-row"><label for="thm-style">Style</label>
<select id="thm-style" data-thm="style"><option value="autumn">Autumn — the default</option><option value="hearth">Hearth — autumn, warmer</option><option value="oat">Oat — autumn, softer</option><option value="ink-and-cream">Ink &amp; Cream — higher contrast</option><option value="clay">Clay — terracotta</option><option value="moss">Moss — olive</option><option value="plum">Plum — dusty plum</option><option value="harbour">Harbour — slate blue</option><option value="tidewater">Tidewater — sea green</option><option value="kingfisher">Kingfisher — warm page, cool controls</option><option value="letterpress">Letterpress — neutral paper</option></select>
<div class="thm-sw" aria-hidden="true"><i style="background:var(--bg)"></i><i style="background:var(--panel)"></i><i style="background:var(--card)"></i><i style="background:var(--accent)"></i><i style="background:var(--fg)"></i><span class="gap"></span><i class="k" style="background:var(--f-shell)"></i><i class="k" style="background:var(--f-shell-gate)"></i><i class="k" style="background:var(--f-agent)"></i><i class="k" style="background:var(--f-agent-gate)"></i><i class="k" style="background:var(--f-decision-model)"></i><i class="k" style="background:var(--f-human)"></i><i class="k" style="background:var(--f-api)"></i><i class="k" style="background:var(--f-mcp)"></i><i class="k" style="background:var(--f-looprail)"></i><i class="k" style="background:var(--f-wait)"></i><i class="k" style="background:var(--f-inputs)"></i><i class="k" style="background:var(--f-script)"></i></div></div>
<div class="thm-row"><label for="thm-vision">Colour vision</label>
<select id="thm-vision" data-thm="vision" aria-describedby="thm-vision-hint"><option value="none">Standard colours</option><option value="protanopia">Protanopia — red-weak</option><option value="deuteranopia">Deuteranopia — green-weak</option><option value="tritanopia">Tritanopia — blue-weak</option></select>
<p class="thm-hint" id="thm-vision-hint">Moves the step-kind and state colours further apart. The page, text and buttons keep the style.</p></div>
</div>
<div class="thm-foot"><p class="thm-status" role="status" data-thm-status></p><button type="button" data-thm-reset>Reset</button><button type="button" data-thm-close>Done</button></div>`;;
    document.body.appendChild(dlg);
    const sel = {} as Record<Choice, HTMLSelectElement>;
    for (const c of choices) sel[c] = dlg.querySelector<HTMLSelectElement>('[data-thm="' + c + '"]')!;
    const status = dlg.querySelector<HTMLElement>('[data-thm-status]')!;
    const device = window.matchMedia('(prefers-color-scheme: dark)');
    const server = served(root);
    let look = read(root);
    // Each save waits for the one before it, so the last change is the one
    // that stays.
    let saving: Promise<void> = Promise.resolve();

    const paint = (): void => {
      apply(root, look);
      for (const c of choices) sel[c].value = look[c];
      dlg.querySelector('[data-thm-device]')!.textContent = hint(look.mode, device.matches);
    };
    const say = (state: string, text: string): void => {
      status.dataset.state = state;
      status.textContent = text;
    };
    const savedSay = (): void => {
      if (server) say('saved', 'Saved to ~/.looprail/config.toml');
      else say('saved', 'Saved in this browser');
    };
    const keep = (): void => {
      try {
        for (const c of choices) {
          if (look[c] === defaults[c]) localStorage.removeItem(stores[c]);
          else localStorage.setItem(stores[c], look[c]);
        }
        savedSay();
      } catch {
        say('error', refused('this browser keeps no storage for the page'));
      }
    };
    const post = async (sent: Look): Promise<void> => {
      try {
        const res = await fetch('reply', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ reply: 'theme', set: sent }) });
        const body = (await res.json().catch(() => ({}))) as { error?: string };
        if (res.ok) savedSay();
        else say('error', refused(body.error || 'the server answered ' + res.status));
      } catch {
        say('error', refused('the run’s server did not answer'));
      }
    };
    const save = (): void => {
      if (!server) return keep();
      say('saving', 'Saving…');
      const sent = { ...look };
      saving = saving.then(() => post(sent));
    };
    const place = (): void => {
      const r = opener.getBoundingClientRect();
      dlg.style.setProperty('--thm-top', Math.round(r.bottom + 8) + 'px');
      dlg.style.setProperty('--thm-right', Math.max(12, Math.round(document.documentElement.clientWidth - r.right)) + 'px');
    };
    const open = (): void => {
      look = read(root);
      paint();
      place();
      dlg.showModal();
      opener.setAttribute('aria-expanded', 'true');
      sel.mode.focus();
    };

    // shut closes the dialog and gives the focus back to the button. Escape
    // closes it on its own: its cancel event, which comes at once, does the
    // rest, and the close event, which can come much later, too.
    const closed = (): void => {
      if (opener.getAttribute('aria-expanded') === 'false') return;
      opener.setAttribute('aria-expanded', 'false');
      opener.focus();
    };
    const shut = (): void => {
      dlg.close();
      closed();
    };

    opener.setAttribute('aria-controls', dlg.id);
    opener.setAttribute('aria-expanded', 'false');
    opener.addEventListener('click', open);
    dlg.addEventListener('cancel', closed);
    dlg.addEventListener('close', closed);
    dlg.addEventListener('click', (e: MouseEvent) => {
      const t = e.target instanceof Element ? e.target : null;
      if (t === dlg) {
        // A click on the dialog itself, outside its content, is on the
        // backdrop.
        const r = dlg.getBoundingClientRect();
        const inside = e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom;
        if (!inside) shut();
      } else if (t?.closest('[data-thm-close]')) shut();
      else if (t?.closest('[data-thm-reset]')) {
        look = { ...defaults };
        paint();
        save();
      }
    });
    for (const c of choices) {
      sel[c].addEventListener('change', () => {
        look = normal({ ...look, [c]: sel[c].value });
        paint();
        save();
      });
    }
    device.addEventListener('change', () => {
      dlg.querySelector('[data-thm-device]')!.textContent = hint(look.mode, device.matches);
    });
    window.addEventListener('resize', () => {
      if (dlg.open) place();
    });
  }

  if (typeof document !== 'undefined') {
    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
    else start();
  }
}
