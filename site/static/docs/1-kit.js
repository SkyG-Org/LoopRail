// LooprailKit draws the step kinds, so the Line view, lists and chips all
// draw a kind the same way. It also starts the page's scripts: each waits
// with ready(fn) for the page's looprail to be drawn, which on a page
// looprail render wrote is as the document loads, and on the live page once
// live.js drew the run's design and called start().
window.LooprailKit = (function () {
    "use strict";
    var waiting = [],
        started = false;
    function ready(fn) {
        if (started) fn();
        else waiting.push(fn);
    }
    function start() {
        if (started) return;
        started = true;
        waiting.splice(0).forEach(function (fn) {
            try {
                fn();
            } catch (e) {
                setTimeout(function () {
                    throw e;
                });
            }
        });
    }
    document.addEventListener("DOMContentLoaded", function () {
        if (!window.looprailLive) start();
    });
    function esc(s) {
        return String(s == null ? "" : s).replace(
            /[&<>"]/g,
            function (c) {
                return {
                    "&": "&amp;",
                    "<": "&lt;",
                    ">": "&gt;",
                    '"': "&quot;",
                }[c];
            },
        );
    }

    // mini(kind, px) -> a small square picture of the kind, for lists, stops
    // and chips, in HTML or SVG.
    function mini(kind, px) {
        var g,
            f = "var(--f-" + kind + ")";
        if (kind === "agent")
            g =
                '<rect x="3" y="3" width="26" height="26" rx="4" fill="' +
                f +
                '"/><path d="M5 3H27Q29 3 29 5V10L3 7V5Q3 3 5 3z" fill="var(--f-cap)"/><circle cx="20" cy="20" r="5" fill="var(--f-eye)"/><circle cx="19.2" cy="20.8" r="2.1" fill="var(--f-pupil)"/>';
        else if (kind === "shell-gate")
            g =
                '<path d="M6 3H26Q29 3 29 6V16C29 23 21 26 16 29C11 26 3 23 3 16V6Q3 3 6 3z" fill="' +
                f +
                '" stroke="color-mix(in srgb, ' +
                f +
                ' 55%, var(--ink))" stroke-width="1.5" stroke-linejoin="round"/><path d="M11 14.5l3.5 3.5 6.5-7" fill="none" stroke="var(--ink)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>';
        else if (kind === "inputs")
            g =
                '<rect x="8" y="2" width="16" height="26" rx="3" fill="' +
                f +
                '"/><rect x="11" y="6" width="10" height="7" rx="1.5" fill="var(--ink)" opacity=".16"/><rect x="11" y="17" width="10" height="8" rx="1.5" fill="var(--ink)" opacity=".16"/><circle cx="21" cy="15" r="1.7" fill="var(--f-knob)" stroke="var(--ink)" stroke-width=".8"/><rect x="5" y="28" width="22" height="2.5" rx="1.25" fill="var(--wheel)"/>';
        else if (kind === "looprail")
            g =
                '<rect x="3" y="6" width="26" height="20" rx="9" fill="color-mix(in srgb, ' +
                f +
                ' 16%, var(--panel))" stroke="' +
                f +
                '" stroke-width="2" stroke-dasharray="2.5 4.5" stroke-linecap="round"/><use class="ic" href="#icon-looprail" x="9" y="9" width="14" height="14"/>';
        else
            g =
                '<rect x="2" y="7" width="28" height="18" rx="9" fill="' +
                f +
                '"/><use class="ic" href="#icon-' +
                esc(kind) +
                '" x="9" y="9" width="14" height="14"/>';
        return (
            '<svg class="mini k-' +
            esc(kind) +
            '" width="' +
            (px || 28) +
            '" height="' +
            (px || 28) +
            '" viewBox="0 0 32 32" aria-hidden="true">' +
            g +
            "</svg>"
        );
    }

    // icon(kind) -> the kind's line icon as inline HTML, in its colour.
    function icon(kind) {
        return (
            '<svg class="ic" viewBox="0 0 16 16" aria-hidden="true" focusable="false"><use href="#icon-' +
            esc(kind) +
            '"/></svg>'
        );
    }

    // defs(prefix) -> arrowheads for one <svg>: url(#PREFIX-arrow),
    // url(#PREFIX-arrow-fail) and url(#PREFIX-arrow-hot).
    function defs(prefix) {
        function m(id, cls) {
            return (
                '<marker id="' +
                prefix +
                id +
                '" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" markerUnits="userSpaceOnUse" orient="auto"><path class="arrow' +
                cls +
                '" d="M0 0L8 4L0 8z"/></marker>'
            );
        }
        return (
            "<defs>" +
            m("-arrow", "") +
            m("-arrow-fail", " fail") +
            m("-arrow-hot", " hot") +
            "</defs>"
        );
    }

    // short(path) -> a path as the page shows it short: its last two parts
    // after …/ when it has more. path is a string, kept as it is with two
    // parts or fewer, or its parts.
    function short(path) {
        var parts =
            typeof path === "string"
                ? path.split(/[\\/]/).filter(Boolean)
                : path;
        if (parts.length > 2)
            return "…/" + parts.slice(-2).join("/");
        return typeof path === "string" ? path : parts.join("/");
    }

    // count(n) -> a count of tokens as the page shows it: as it is under
    // 1000, then in k, M and B.
    function count(n) {
        if (n < 1000) return String(n);
        if (n < 1e6) return (n / 1000).toFixed(1) + "k";
        if (n < 1e9) return (n / 1e6).toFixed(2) + "M";
        return (n / 1e9).toFixed(2) + "B";
    }

    // copy(text) -> a promise of whether text reached the clipboard: through
    // the clipboard API, else, on a page it refuses, through a selected field.
    // The field goes beside what has the focus, so a dialog that keeps the
    // focus in it keeps the field's too.
    function copy(text) {
        var field = function () {
            var ta = document.createElement("textarea"),
                had = document.activeElement,
                ok = false;
            ta.value = text;
            ta.setAttribute("readonly", "");
            ta.style.position = "fixed";
            ta.style.opacity = "0";
            (
                (had instanceof HTMLElement &&
                    had !== document.body &&
                    had.parentElement) ||
                document.body
            ).append(ta);
            ta.select();
            try {
                ok = document.execCommand("copy");
            } catch (e) {
                ok = false;
            }
            ta.remove();
            if (had instanceof HTMLElement) had.focus();
            return ok;
        };
        try {
            return navigator.clipboard
                .writeText(text)
                .then(function () {
                    return true;
                }, field);
        } catch (e) {
            return Promise.resolve(field());
        }
    }

    // ---- JSON Schema ----
    // What the forms and the state view draw, they draw from the schema an
    // input or a state entry carries (LRP-0031): its type names, its enum and,
    // for an array of objects, the properties of its items. What the schema
    // says beyond that is the server's to check.

    // types(schema) -> the names of the schema's type, in the order written.
    function types(s) {
        var t = s && s.type;
        return typeof t === "string"
            ? [t]
            : Array.isArray(t)
              ? t.filter(function (x) {
                    return typeof x === "string";
                })
              : [];
    }

    // only(schema, name) -> whether name is the schema's one type.
    function only(s, name) {
        var t = types(s);
        return t.length === 1 && t[0] === name;
    }

    // numeric(schema) -> whether every type of the schema is a number's.
    function numeric(s) {
        var t = types(s);
        return (
            t.length > 0 &&
            t.every(function (x) {
                return x === "integer" || x === "number";
            })
        );
    }

    // word(v) -> a value as a person types it: a string as it is, any other
    // value as JSON.
    function word(v) {
        return typeof v === "string" ? v : JSON.stringify(v);
    }

    // choices(schema) -> the texts of the schema's enum, or null.
    function choices(s) {
        return s && Array.isArray(s.enum) && s.enum.length
            ? s.enum.map(word)
            : null;
    }

    // typeWord(schema) -> the type as a pill says it.
    function typeWord(s) {
        if (s && Array.isArray(s.enum) && s.enum.length)
            return "enum";
        return types(s).join(" or ") || "any";
    }

    // control(schema) -> how a form takes a value of the schema: a select of
    // values for an enum and a boolean, a text area for a string, a text area of
    // JSON for an array or an object, and a line for anything else, with the
    // keyboard a number takes.
    function control(s) {
        var values = choices(s),
            t = types(s);
        if (values) return { kind: "select", values: values };
        if (only(s, "boolean"))
            return { kind: "select", values: ["true", "false"] };
        if (only(s, "string")) return { kind: "string" };
        if (
            t.length &&
            t.every(function (x) {
                return x === "array" || x === "object";
            })
        )
            return { kind: "json" };
        return {
            kind: "text",
            mode: numeric(s)
                ? t.indexOf("number") >= 0
                    ? "decimal"
                    : "numeric"
                : "",
        };
    }

    // read(schema, text) -> the value text stands for, as the run reads text:
    // a string is the text, an enum value its own text, and anything else its
    // JSON when it is JSON, and the text when not, which the run refuses.
    function read(s, text) {
        if (only(s, "string")) return text;
        var t = text.trim();
        if (s && Array.isArray(s.enum)) {
            var hit = s.enum.filter(function (v) {
                return word(v) === t;
            });
            if (hit.length) return hit[0];
        }
        try {
            var v = JSON.parse(t);
            if (v !== null) return v;
        } catch (e) {
            /* not JSON: the text itself */
        }
        return t;
    }

    // empty(schema) -> the value of the schema's one type that holds nothing.
    function empty(s) {
        if (only(s, "boolean")) return false;
        if (numeric(s)) return 0;
        if (only(s, "array")) return [];
        if (only(s, "object")) return {};
        return "";
    }

    // columns(schema) -> the name, type words and description of each property of the
    // items of an array of objects, or [].
    function columns(s) {
        var items = s && s.items,
            props =
                items &&
                typeof items === "object" &&
                items.properties;
        if (!props || typeof props !== "object") return [];
        return Object.keys(props).map(function (name) {
            var p = props[name] || {};
            return {
                name: name,
                words: typeWord(p),
                description:
                    typeof p.description === "string"
                        ? p.description
                        : "",
            };
        });
    }
    return {
        mini: mini,
        icon: icon,
        defs: defs,
        esc: esc,
        short: short,
        count: count,
        copy: copy,
        ready: ready,
        start: start,
        schema: {
            types: types,
            only: only,
            numeric: numeric,
            word: word,
            choices: choices,
            typeWord: typeWord,
            control: control,
            read: read,
            empty: empty,
            columns: columns,
        },
    };
})();
