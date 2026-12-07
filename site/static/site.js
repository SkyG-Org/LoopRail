// The theme button flips between light and dark, starting from what the
// device uses, and saves the choice under looprail-theme, which the layout's
// head script applies on the next load before the page paints.
(function () {
    "use strict";
    var button = document.getElementById("theme-toggle"),
        root = document.documentElement,
        device = window.matchMedia("(prefers-color-scheme: dark)");
    if (!button) return;
    function dark() {
        return root.dataset.theme
            ? root.dataset.theme === "dark"
            : device.matches;
    }
    function label() {
        button.setAttribute(
            "aria-label",
            dark() ? "Switch to the light theme" : "Switch to the dark theme",
        );
    }
    button.addEventListener("click", function () {
        root.dataset.theme = dark() ? "light" : "dark";
        try {
            localStorage.setItem("looprail-theme", root.dataset.theme);
        } catch (e) {
            /* the choice lasts until the page reloads */
        }
        label();
    });
    device.addEventListener("change", label);
    label();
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
