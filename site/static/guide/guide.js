// The spec page's contents, search and code tools. The contents fold by
// group, stay as the reader left them and mark the reader's place; the search
// finds every section, card and named table row; each code block gets a copy
// button and each heading a link to itself. The shared site.js keeps the
// theme, and the build colours the code.
(function () {
    "use strict";
    var q = document.getElementById("q");
    var results = document.getElementById("results");
    var toc = document.getElementById("toc");
    var main = document.getElementById("content");
    var side = document.getElementById("side");
    if (!q || !results || !toc || !main || !side) return;

    function el(tag, cls, text) {
        var n = document.createElement(tag);
        if (cls) n.className = cls;
        if (text != null) n.textContent = text;
        return n;
    }
    function all(sel, root) {
        return Array.prototype.slice.call((root || document).querySelectorAll(sel));
    }
    function squash(s) {
        return s.replace(/\s+/g, " ").trim();
    }
    // textOf is a node's text with a space between its elements, so table
    // cells and headings do not run together.
    function textOf(node) {
        var walk = document.createTreeWalker(node, NodeFilter.SHOW_TEXT);
        var parts = [];
        while (walk.nextNode()) parts.push(walk.currentNode.nodeValue);
        return squash(parts.join(" "));
    }
    function store(key, value) {
        try {
            localStorage.setItem(key, value);
        } catch (e) {
            /* the choice lasts until the page reloads */
        }
    }

    // On a narrow screen the contents are a drawer the menu button opens.
    var menu = document.getElementById("menu");
    function setMenu(open) {
        document.body.classList.toggle("menu-open", open);
        if (menu) menu.setAttribute("aria-expanded", open ? "true" : "false");
    }
    if (menu) {
        menu.addEventListener("click", function () {
            setMenu(!document.body.classList.contains("menu-open"));
        });
    }
    toc.addEventListener("click", function (e) {
        if (e.target.closest("a")) setMenu(false);
    });

    // Groups of the contents fold, and stay as the reader left them.
    var folds = {};
    try {
        folds = JSON.parse(localStorage.getItem("looprail-guide-toc") || "{}") || {};
    } catch (e) {
        folds = {};
    }
    all("details.group", toc).forEach(function (g) {
        var name = g.getAttribute("data-group");
        if (Object.prototype.hasOwnProperty.call(folds, name)) g.open = !!folds[name];
        g.querySelector("summary").addEventListener("click", function () {
            setTimeout(function () {
                folds[name] = g.open;
                store("looprail-guide-toc", JSON.stringify(folds));
            }, 0);
        });
    });

    // A table or code block that scrolls sideways takes the keyboard's
    // focus, so it can be scrolled without a mouse, and is a region named
    // for what it holds. A code block takes the name of the figure around
    // it, and the figure gives it back when the block stops scrolling, so a
    // screen reader says the name once.
    function scrollables() {
        all(".tablewrap, pre", main).forEach(function (n) {
            var fig = n.classList.contains("tablewrap") ? null : n.closest("figure.code");
            if (fig && !fig.hasAttribute("data-label")) fig.setAttribute("data-label", fig.getAttribute("aria-label") || "");
            if (n.scrollWidth > n.clientWidth + 1) {
                n.setAttribute("tabindex", "0");
                n.setAttribute("role", "region");
                if (n.classList.contains("tablewrap")) {
                    var head = n.querySelector("thead tr");
                    n.setAttribute("aria-label", "Table" + (head ? ": " + squash(head.textContent) : ""));
                } else {
                    n.setAttribute("aria-label", (fig && fig.getAttribute("data-label")) || "Code");
                    if (fig) fig.removeAttribute("aria-label");
                }
            } else if (n.getAttribute("tabindex") === "0") {
                n.removeAttribute("tabindex");
                n.removeAttribute("role");
                n.removeAttribute("aria-label");
                if (fig && fig.getAttribute("data-label")) fig.setAttribute("aria-label", fig.getAttribute("data-label"));
            }
        });
    }
    scrollables();
    window.addEventListener("resize", scrollables);

    all("pre", main).forEach(function (pre) {
        var b = el("button", "copy", "Copy");
        b.type = "button";
        b.addEventListener("click", function () {
            if (!navigator.clipboard) return;
            navigator.clipboard.writeText(pre.querySelector("code").textContent).then(function () {
                b.textContent = "Copied";
                setTimeout(function () {
                    b.textContent = "Copy";
                }, 1200);
            });
        });
        pre.appendChild(b);
    });

    all("section > h2, h3[id], h4[id]", main).forEach(function (h) {
        var id = h.id || h.parentNode.id;
        if (!id) return;
        var a = el("a", "hash", "#");
        a.href = "#" + id;
        a.setAttribute("aria-label", "Link to this heading");
        h.appendChild(a);
    });

    // The reader's place in the contents.
    var links = {};
    all("a[href^='#']", toc).forEach(function (a) {
        links[a.getAttribute("href").slice(1)] = a;
    });
    var marks = Object.keys(links)
        .map(function (id) {
            return document.getElementById(id);
        })
        .filter(Boolean);
    var current = "";
    function spy() {
        var line = 110;
        var found = marks[0];
        for (var i = 0; i < marks.length; i++) {
            if (marks[i].getBoundingClientRect().top <= line) found = marks[i];
            else break;
        }
        if (window.innerHeight + window.scrollY >= document.body.scrollHeight - 2) {
            found = marks[marks.length - 1];
        }
        if (!found || found.id === current) return;
        current = found.id;
        all("a.here", toc).forEach(function (a) {
            a.classList.remove("here");
        });
        all("li.open", toc).forEach(function (li) {
            li.classList.remove("open");
        });
        var a = links[current];
        a.classList.add("here");
        var top = a.closest("li");
        if (top.parentNode.classList.contains("sub")) top = top.parentNode.closest("li");
        top.classList.add("open");
        var group = a.closest("details");
        if (group && !group.open) group.open = true;
        top.querySelector("a").classList.add("here");
        var box = a.getBoundingClientRect();
        var frame = side.getBoundingClientRect();
        if (box.top < frame.top + 8 || box.bottom > frame.bottom - 8) {
            side.scrollTop += box.top - frame.top - frame.height / 2;
        }
    }
    marks.sort(function (a, b) {
        return a.getBoundingClientRect().top - b.getBoundingClientRect().top;
    });
    var queued = false;
    window.addEventListener(
        "scroll",
        function () {
            if (queued) return;
            queued = true;
            requestAnimationFrame(function () {
                queued = false;
                spy();
            });
        },
        { passive: true },
    );
    window.addEventListener("resize", spy);
    spy();

    // Search: every tool, state, event and reply has an entry of its own,
    // then every section and heading, then every table row that names
    // something.
    var entries = [];
    function sectionOf(node) {
        var s = node.closest("section");
        return s ? s.getAttribute("data-title") : "";
    }
    all("[data-kind]", main).forEach(function (n) {
        entries.push({
            kind: n.getAttribute("data-kind"),
            title: n.getAttribute("data-name"),
            where: sectionOf(n),
            text: textOf(n.querySelector(".body") || n),
            node: n,
            rank: 0,
        });
    });
    all("section", main).forEach(function (s) {
        var heads = [s].concat(
            all("h3[id], h4[id]", s).filter(function (h) {
                return !h.closest("[data-kind]");
            }),
        );
        heads.forEach(function (h) {
            var text = "";
            var n = h === s ? s.firstElementChild.nextElementSibling : h.nextElementSibling;
            for (; n && heads.indexOf(n) < 0 && text.length < 6000; n = n.nextElementSibling) {
                if (!n.hasAttribute("data-kind") && !n.querySelector("[data-kind]") && !n.classList.contains("pager")) text += " " + textOf(n);
            }
            entries.push({
                kind: "Section",
                title: h === s ? s.getAttribute("data-title") : squash(h.textContent.replace(/#$/, "")),
                where: h === s ? "" : s.getAttribute("data-title"),
                text: squash(text),
                node: h,
                rank: 1,
            });
        });
    });
    all("tbody tr", main).forEach(function (tr) {
        if (tr.closest("[data-kind]")) return;
        var first = tr.cells[0] && tr.cells[0].querySelector("code");
        if (!first) return;
        entries.push({
            kind: "Row",
            title: squash(tr.cells[0].textContent),
            where: sectionOf(tr),
            text: textOf(tr),
            node: tr,
            rank: 2,
        });
    });
    entries.forEach(function (e) {
        e.lt = e.title.toLowerCase();
        e.lx = e.text.toLowerCase();
    });

    function score(e, words) {
        var total = 0;
        for (var i = 0; i < words.length; i++) {
            var w = words[i];
            var at = e.lt.indexOf(w);
            if (at === 0 && e.lt.length === w.length) total += 100;
            else if (at >= 0 && (at === 0 || /[^a-z0-9]/.test(e.lt[at - 1]))) total += 60;
            else if (at >= 0) total += 40;
            else if (e.lx.indexOf(w) >= 0) total += 10;
            else return 0;
        }
        return total - e.rank * 8;
    }
    function marked(text, words) {
        var frag = document.createDocumentFragment();
        var low = text.toLowerCase();
        var i = 0;
        while (i < text.length) {
            var best = -1;
            var len = 0;
            words.forEach(function (w) {
                var at = low.indexOf(w, i);
                if (at >= 0 && (best < 0 || at < best)) {
                    best = at;
                    len = w.length;
                }
            });
            if (best < 0) break;
            frag.appendChild(document.createTextNode(text.slice(i, best)));
            frag.appendChild(el("mark", null, text.slice(best, best + len)));
            i = best + len;
        }
        frag.appendChild(document.createTextNode(text.slice(i)));
        return frag;
    }
    function snippet(e, words) {
        var at = -1;
        words.forEach(function (w) {
            var i = e.lx.indexOf(w);
            if (i >= 0 && (at < 0 || i < at)) at = i;
        });
        if (at < 0) return e.where;
        var from = Math.max(0, at - 40);
        return (from > 0 ? "…" : "") + e.text.slice(from, from + 140);
    }

    var shown = [];
    var picked = 0;
    function pick(i) {
        picked = i;
        all("a", results).forEach(function (a, n) {
            a.setAttribute("aria-selected", n === i ? "true" : "false");
            if (n !== i) return;
            if (a.offsetTop < results.scrollTop) results.scrollTop = a.offsetTop;
            var over = a.offsetTop + a.offsetHeight - results.clientHeight;
            if (over > results.scrollTop) results.scrollTop = over;
        });
    }
    function close() {
        results.hidden = true;
    }
    function go(e) {
        close();
        q.blur();
        setMenu(false);
        var target = e.node.id ? e.node : e.node.closest("[id]");
        var details = e.node.closest("details:not([open])");
        if (details) details.open = true;
        if (e.node.id) history.replaceState(null, "", "#" + e.node.id);
        e.node.scrollIntoView({ block: e.kind === "Row" ? "center" : "start" });
        var flash = e.kind === "Section" ? target : e.node;
        flash.classList.remove("flash");
        void flash.offsetWidth;
        flash.classList.add("flash");
    }
    function search() {
        var words = q.value.toLowerCase().split(/\s+/).filter(Boolean);
        results.textContent = "";
        shown = [];
        if (!words.length) return close();
        shown = entries
            .map(function (e) {
                return { e: e, s: score(e, words) };
            })
            .filter(function (r) {
                return r.s > 0;
            })
            .sort(function (a, b) {
                return b.s - a.s;
            })
            .slice(0, 40)
            .map(function (r) {
                return r.e;
            });
        if (!shown.length) results.appendChild(el("p", "none", "Nothing matches."));
        shown.forEach(function (e, i) {
            var a = el("a");
            a.href = "#" + (e.node.id || "");
            a.setAttribute("role", "option");
            var wrap = el("span");
            wrap.appendChild(el("span", "badge " + e.kind.toLowerCase().split(" ")[0], e.kind));
            a.appendChild(wrap);
            var t = el("span", "t");
            t.appendChild(marked(e.title, words));
            a.appendChild(t);
            var w = el("span", "w");
            w.appendChild(marked(snippet(e, words), words));
            a.appendChild(w);
            a.addEventListener("click", function (ev) {
                ev.preventDefault();
                go(e);
            });
            a.addEventListener("mousemove", function () {
                if (picked !== i) pick(i);
            });
            results.appendChild(a);
        });
        results.hidden = false;
        results.scrollTop = 0;
        if (shown.length) pick(0);
    }
    q.addEventListener("input", search);
    q.addEventListener("focus", function () {
        if (q.value.trim()) search();
    });
    q.addEventListener("keydown", function (e) {
        if (e.key === "ArrowDown" && shown.length) {
            e.preventDefault();
            pick((picked + 1) % shown.length);
        } else if (e.key === "ArrowUp" && shown.length) {
            e.preventDefault();
            pick((picked + shown.length - 1) % shown.length);
        } else if (e.key === "Enter" && shown[picked]) {
            e.preventDefault();
            go(shown[picked]);
        } else if (e.key === "Escape") {
            close();
            q.blur();
        }
    });
    document.addEventListener("click", function (e) {
        if (!e.target.closest(".search")) close();
    });
    document.addEventListener("keydown", function (e) {
        var typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName);
        if ((e.key === "/" && !typing) || (e.key === "k" && (e.metaKey || e.ctrlKey))) {
            e.preventDefault();
            setMenu(true);
            q.focus();
            q.select();
        }
    });
})();
