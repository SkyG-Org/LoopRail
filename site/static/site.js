// The Theme button opens a dialog of three choices, as on the run pages
// (render's ts/common/theme.ts): the mode (the device's, light or dark), the
// style (one of eleven palettes) and the colour vision the kinds and states
// are moved apart for. A change shows at once, as the three attributes of
// <html> site.css reads, and is saved at once in localStorage, under the
// keys the run pages use on a page no server serves, which the layout's head
// script applies on the next load before the page paints.
(function () {
    "use strict";
    var opener = document.getElementById("theme-open"),
        root = document.documentElement,
        device = window.matchMedia("(prefers-color-scheme: dark)"),
        choices = ["mode", "style", "vision"],
        defaults = { mode: "auto", style: "autumn", vision: "none" },
        // The values each choice takes, in the dialog's order.
        values = {
            mode: ["auto", "light", "dark"],
            style: ["autumn", "hearth", "oat", "ink-and-cream", "clay", "moss", "plum", "harbour", "tidewater", "kingfisher", "letterpress"],
            vision: ["none", "protanopia", "deuteranopia", "tritanopia"],
        },
        // The dataset key of <html> each choice sets; its default sets none.
        attrs = { mode: "theme", style: "palette", vision: "vision" },
        stores = { mode: "looprail-theme", style: "looprail-theme-style", vision: "looprail-color-vision" };
    if (!opener) return;

    // normal is look with each value it does not know as its default.
    function normal(look) {
        var out = {};
        choices.forEach(function (c) {
            out[c] = values[c].indexOf(look[c]) >= 0 ? look[c] : defaults[c];
        });
        return out;
    }
    // read is the look <html> shows.
    function read() {
        return normal({ mode: root.dataset.theme, style: root.dataset.palette, vision: root.dataset.vision });
    }
    // apply shows look on <html>, each default as no attribute.
    function apply(look) {
        choices.forEach(function (c) {
            if (look[c] === defaults[c]) delete root.dataset[attrs[c]];
            else root.dataset[attrs[c]] = look[c];
        });
    }
    // hint is the line under Mode: what the device shows now under auto,
    // else that the mode stays.
    function hint(mode) {
        if (mode === "auto") return "This device is in " + (device.matches ? "dark" : "light") + " mode now.";
        return "Stays " + mode + ", whatever the device does.";
    }

    var dlg = document.createElement("dialog");
    dlg.className = "thm";
    dlg.id = "theme-dialog";
    dlg.setAttribute("aria-labelledby", "thm-title");
    // Its options are the values above, in the same order.
    dlg.innerHTML =
        '<div class="thm-head"><h2 id="thm-title">Theme</h2><button class="thm-x" type="button" data-thm-close aria-label="Close">×</button></div>\n' +
        '<div class="thm-body">\n' +
        '<div class="thm-row"><label for="thm-mode">Mode</label>\n' +
        '<select id="thm-mode" data-thm="mode" aria-describedby="thm-mode-hint"><option value="auto">Auto — follow this device</option><option value="light">Light</option><option value="dark">Dark</option></select>\n' +
        '<p class="thm-hint" id="thm-mode-hint" data-thm-device></p></div>\n' +
        '<div class="thm-row"><label for="thm-style">Style</label>\n' +
        '<select id="thm-style" data-thm="style"><option value="autumn">Autumn — the default</option><option value="hearth">Hearth — autumn, warmer</option><option value="oat">Oat — autumn, softer</option><option value="ink-and-cream">Ink &amp; Cream — higher contrast</option><option value="clay">Clay — terracotta</option><option value="moss">Moss — olive</option><option value="plum">Plum — dusty plum</option><option value="harbour">Harbour — slate blue</option><option value="tidewater">Tidewater — sea green</option><option value="kingfisher">Kingfisher — warm page, cool controls</option><option value="letterpress">Letterpress — neutral paper</option></select>\n' +
        '<div class="thm-sw" aria-hidden="true"><i style="background:var(--bg)"></i><i style="background:var(--panel)"></i><i style="background:var(--card)"></i><i style="background:var(--accent)"></i><i style="background:var(--fg)"></i><span class="gap"></span><i class="k" style="background:var(--f-shell)"></i><i class="k" style="background:var(--f-shell-gate)"></i><i class="k" style="background:var(--f-agent)"></i><i class="k" style="background:var(--f-agent-gate)"></i><i class="k" style="background:var(--f-decision-model)"></i><i class="k" style="background:var(--f-human)"></i><i class="k" style="background:var(--f-api)"></i><i class="k" style="background:var(--f-mcp)"></i><i class="k" style="background:var(--f-looprail)"></i><i class="k" style="background:var(--f-wait)"></i><i class="k" style="background:var(--f-inputs)"></i></div></div>\n' +
        '<div class="thm-row"><label for="thm-vision">Colour vision</label>\n' +
        '<select id="thm-vision" data-thm="vision" aria-describedby="thm-vision-hint"><option value="none">Standard colours</option><option value="protanopia">Protanopia — red-weak</option><option value="deuteranopia">Deuteranopia — green-weak</option><option value="tritanopia">Tritanopia — blue-weak</option></select>\n' +
        '<p class="thm-hint" id="thm-vision-hint">Moves the step-kind and state colours further apart. The page, text and buttons keep the style.</p></div>\n' +
        "</div>\n" +
        '<div class="thm-foot"><p class="thm-status" role="status" data-thm-status></p><button type="button" data-thm-reset>Reset</button><button type="button" data-thm-close>Done</button></div>';
    document.body.appendChild(dlg);
    var sel = {},
        status = dlg.querySelector("[data-thm-status]"),
        deviceLine = dlg.querySelector("[data-thm-device]"),
        look = read();
    choices.forEach(function (c) {
        sel[c] = dlg.querySelector('[data-thm="' + c + '"]');
    });

    function paint() {
        apply(look);
        choices.forEach(function (c) {
            sel[c].value = look[c];
        });
        deviceLine.textContent = hint(look.mode);
    }
    function say(state, text) {
        status.dataset.state = state;
        status.textContent = text;
    }
    // save keeps look in localStorage, each default as no key.
    function save() {
        try {
            choices.forEach(function (c) {
                if (look[c] === defaults[c]) localStorage.removeItem(stores[c]);
                else localStorage.setItem(stores[c], look[c]);
            });
            say("saved", "Saved in this browser");
        } catch (e) {
            say("error", "Not saved: this browser keeps no storage for the page. This tab keeps your choice.");
        }
    }
    // place puts the dialog under the button, right-aligned to it. Its right
    // is from the page's width, which leaves out a scrollbar, as the fixed
    // dialog's does.
    function place() {
        var r = opener.getBoundingClientRect();
        dlg.style.setProperty("--thm-top", Math.round(r.bottom + 8) + "px");
        dlg.style.setProperty("--thm-right", Math.max(12, Math.round(root.clientWidth - r.right)) + "px");
    }
    function open() {
        look = read();
        paint();
        place();
        if (!status.textContent) say("saved", "Saved in this browser");
        dlg.showModal();
        opener.setAttribute("aria-expanded", "true");
        sel.mode.focus();
    }

    // shut closes the dialog and gives the focus back to the button. Escape
    // closes it on its own: its cancel event, which comes at once, does the
    // rest, and the close event, which can come much later, too.
    function closed() {
        if (opener.getAttribute("aria-expanded") === "false") return;
        opener.setAttribute("aria-expanded", "false");
        opener.focus();
    }
    function shut() {
        dlg.close();
        closed();
    }

    opener.setAttribute("aria-controls", dlg.id);
    opener.setAttribute("aria-expanded", "false");
    opener.addEventListener("click", open);
    dlg.addEventListener("cancel", closed);
    dlg.addEventListener("close", closed);
    dlg.addEventListener("click", function (e) {
        var t = e.target instanceof Element ? e.target : null;
        if (t === dlg) {
            // A click on the dialog itself, outside its content, is on the
            // backdrop.
            var r = dlg.getBoundingClientRect();
            if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) shut();
        } else if (t && t.closest("[data-thm-close]")) shut();
        else if (t && t.closest("[data-thm-reset]")) {
            look = normal({});
            paint();
            save();
        }
    });
    choices.forEach(function (c) {
        sel[c].addEventListener("change", function () {
            look[c] = sel[c].value;
            look = normal(look);
            paint();
            save();
        });
    });
    device.addEventListener("change", function () {
        deviceLine.textContent = hint(look.mode);
    });
    window.addEventListener("resize", function () {
        if (dlg.open) place();
    });
})();

// The release label under the wordmark shows the version the page was built
// with, then the latest release's, which it asks GitHub for once a visit and
// keeps in sessionStorage under looprail-release, so the other pages of the
// visit reuse it. When GitHub does not answer, or refuses, the built version
// stays, and nothing is logged.
(function () {
    "use strict";
    var label = document.getElementById("release"),
        key = "looprail-release",
        latest = "https://api.github.com/repos/SkyG-Org/LoopRail/releases/latest";
    if (!label || !window.fetch) return;
    function show(release) {
        if (!release || !release.version) return;
        label.textContent = release.version;
        label.href = release.url;
    }
    function keep(release) {
        try {
            sessionStorage.setItem(key, JSON.stringify(release));
        } catch (e) {
            /* the next page asks again */
        }
    }
    // read gives a release from GitHub's answer, or null.
    function read(answer) {
        var tag = answer && answer.tag_name,
            url;
        if (typeof tag !== "string" || typeof answer.html_url !== "string")
            return null;
        try {
            url = new URL(answer.html_url);
        } catch (e) {
            return null;
        }
        if (url.protocol !== "https:" || url.hostname !== "github.com")
            return null;
        tag = tag.replace(/^looprail-/, "");
        return tag ? { version: tag, url: url.href } : null;
    }
    try {
        var kept = sessionStorage.getItem(key);
        if (kept !== null) {
            show(JSON.parse(kept));
            return;
        }
    } catch (e) {
        /* no storage, or a value spoilt: ask GitHub */
    }
    fetch(latest, { credentials: "omit" })
        .then(function (response) {
            return response.ok ? response.json() : null;
        })
        .then(read)
        .then(
            function (release) {
                // A failed answer is kept too, so the visit asks only once.
                keep(release || {});
                show(release);
            },
            function () {
                keep({});
            },
        );
})();
