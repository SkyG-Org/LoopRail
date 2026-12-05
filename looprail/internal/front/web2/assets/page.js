"use strict";
// The simple page's script. The server renders the page, and each change
// of the run as the HTML of the parts it changed: this swaps those parts
// in, counts the clocks on, posts what a person answers and does through
// the reply route, and keeps the theme. It never builds the page from the
// run's events.
const shown = {};
const held = {};
let needs = -1;
function part(name) {
    return document.querySelector('[data-part="' + name + '"]');
}
// questionOf is the id of the request an ask part's HTML answers.
function questionOf(html) {
    const m = /data-id="([^"]*)"/.exec(html);
    return m ? m[1] : '';
}
// busy says a person is answering in el: it holds the focus or what they
// typed, so a change that leaves the same request open waits.
function busy(el) {
    if (el.contains(document.activeElement) && document.activeElement !== document.body)
        return true;
    return el.querySelector('form[data-dirty]') !== null;
}
function swap(name, html) {
    const el = part(name);
    if (!el || shown[name] === html)
        return;
    const now = el.querySelector('form[data-reply-form]');
    if (name === 'ask' && now && busy(el) && questionOf(html) === (now.dataset.id ?? '')) {
        held[name] = html;
        return;
    }
    delete held[name];
    shown[name] = html;
    el.innerHTML = html;
    // The server leaves a running clock's time out of a part: write it now.
    tick();
}
function apply(u) {
    Object.keys(u.parts).forEach((name) => swap(name, u.parts[name]));
    document.title = u.title;
    const icon = document.querySelector('link[data-favicon]');
    if (icon && icon.href !== u.icon)
        icon.href = u.icon;
    if (u.end)
        document.body.dataset.end = u.end;
    else
        delete document.body.dataset.end;
    if (needs >= 0 && u.needs > needs)
        announce('Needs you' + (u.asking ? ': ' + u.asking : ''));
    needs = u.needs;
}
function announce(text) {
    const live = document.querySelector('[data-live]');
    if (live)
        live.textContent = text;
}
// releaseHeld swaps in a change held back while a person answered.
function releaseHeld() {
    const html = held.ask;
    const el = part('ask');
    if (html !== undefined && el && !busy(el))
        swap('ask', html);
}
function pad(n) {
    return (n < 10 ? '0' : '') + n;
}
function clock(seconds) {
    const s = Math.max(0, Math.floor(seconds));
    if (s >= 3600)
        return Math.floor(s / 3600) + ':' + pad(Math.floor(s / 60) % 60) + ':' + pad(s % 60);
    return Math.floor(s / 60) + ':' + pad(s % 60);
}
// tick counts each running clock on: its base, at the time it counts from,
// plus the time since.
function tick() {
    document.querySelectorAll('time.tk[data-since]').forEach((t) => {
        const since = Date.parse(t.dataset.since ?? '');
        const base = Number(t.dataset.base ?? '0');
        if (Number.isNaN(since))
            return;
        const text = clock(base + (Date.now() - since) / 1000);
        if (t.textContent !== text)
            t.textContent = text;
    });
}
function follow() {
    const conn = document.querySelector('[data-conn]');
    const src = new EventSource('view' + location.search);
    src.onopen = () => {
        if (conn)
            conn.hidden = true;
    };
    src.onmessage = (e) => apply(JSON.parse(e.data));
    src.onerror = () => {
        if (conn)
            conn.hidden = false;
    };
}
async function post(body) {
    try {
        const res = await fetch('reply', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
        return (await res.json());
    }
    catch (e) {
        return { error: 'The page could not reach looprail: ' + String(e) };
    }
}
function text(v) {
    return typeof v === 'string' ? v : '';
}
// fields are a form's typed fields, by name, but the answer's own.
function fields(data) {
    const out = {};
    data.forEach((v, k) => {
        if (k !== 'text' && k !== 'option' && typeof v === 'string')
            out[k] = v;
    });
    return out;
}
// answerOf is the reply that answers the request of form with the button
// pick.
function answerOf(form, pick) {
    const data = new FormData(form);
    switch (form.dataset.shape) {
        case 'agent':
            if (pick === 'decline')
                return { action: 'decline' };
            switch (form.dataset.kind) {
                case 'choice':
                    return { values: pick };
                case 'confirm':
                    return { values: pick === 'yes' };
                case 'multi_choice':
                    return { values: data.getAll('option').filter((v) => typeof v === 'string') };
                case 'form':
                    return { values: fields(data) };
            }
            return { values: text(data.get('text')) };
        case 'inputs':
            return pick === 'cancel' ? { cancel: true } : { values: fields(data) };
        case 'confirm':
            return pick === 'start' ? { confirm: { start: true, inputs: fields(data) } } : { confirm: { start: false } };
        case 'migrate':
            return { migrate: { update: pick === 'update' } };
        case 'continue':
            return { continue: pick === 'yes' };
    }
    return pick === 'send' ? { text: text(data.get('text')) } : { action: pick };
}
function showErrors(form, r) {
    form.querySelectorAll('[data-err]').forEach((e) => {
        e.textContent = '';
    });
    const general = form.querySelector('[data-err=""]');
    (r.errors ?? []).forEach((fe) => {
        const at = form.querySelector('[data-err="' + CSS.escape(fe.field) + '"]') ?? general;
        if (at)
            at.textContent = (at === general ? fe.field + ': ' : '') + fe.msg;
    });
    if (r.error && general)
        general.textContent = r.error;
}
async function answer(form, pick) {
    const buttons = form.querySelectorAll('button');
    buttons.forEach((b) => {
        b.disabled = true;
    });
    const r = await post({ reply: 'answer', id: form.dataset.id ?? '', ...answerOf(form, pick) });
    buttons.forEach((b) => {
        b.disabled = false;
    });
    showErrors(form, r);
    if (r.ok) {
        delete form.dataset.dirty;
        announce('Answer sent');
        if (document.activeElement instanceof HTMLElement && form.contains(document.activeElement))
            document.activeElement.blur();
        releaseHeld();
    }
}
async function control(action) {
    const r = await post({ reply: 'control', action });
    if (r.error)
        announce(r.error);
}
const themeKey = 'looprail-theme';
function dark() {
    const root = document.documentElement;
    if (root.dataset.theme)
        return root.dataset.theme === 'dark';
    return window.matchMedia('(prefers-color-scheme: dark)').matches;
}
function labelTheme(button) {
    button.setAttribute('aria-label', dark() ? 'Switch to the light theme' : 'Switch to the dark theme');
}
function toggleTheme(button) {
    document.documentElement.dataset.theme = dark() ? 'light' : 'dark';
    try {
        localStorage.setItem(themeKey, document.documentElement.dataset.theme);
    }
    catch {
        // no storage: the choice lasts until the page reloads
    }
    labelTheme(button);
}
function start() {
    document.addEventListener('submit', (e) => {
        const form = e.target;
        if (!(form instanceof HTMLFormElement) || !form.matches('[data-reply-form]'))
            return;
        e.preventDefault();
        const pick = e.submitter instanceof HTMLButtonElement ? e.submitter.value : '';
        void answer(form, pick);
    });
    document.addEventListener('input', (e) => {
        const form = e.target instanceof Element ? e.target.closest('form[data-reply-form]') : null;
        if (form)
            form.dataset.dirty = '';
    });
    document.addEventListener('focusout', () => setTimeout(releaseHeld));
    document.addEventListener('click', (e) => {
        const t = e.target instanceof Element ? e.target : null;
        const ctl = t?.closest('[data-control]');
        if (ctl)
            void control(ctl.dataset.control);
        if (t?.closest('[data-stop]'))
            document.querySelector('[data-stop-dialog]')?.showModal();
        const theme = t?.closest('[data-theme-toggle]');
        if (theme)
            toggleTheme(theme);
    });
    const dialog = document.querySelector('[data-stop-dialog]');
    dialog?.addEventListener('close', () => {
        if (dialog.returnValue === 'kill')
            void control('kill');
    });
    const theme = document.querySelector('[data-theme-toggle]');
    if (theme)
        labelTheme(theme);
    setInterval(tick, 1000);
    tick();
    follow();
}
start();
