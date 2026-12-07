// The cheat sheet: a click copies a command or a snippet, the chips show one
// part, the box finds a word, and the print button prints the sheet. The
// script runs after the page, at the end of the body.
(function () {
    "use strict";
    var reduced = matchMedia("(prefers-reduced-motion: reduce)").matches,
        secs = $$(".cs"),
        q = $("#sq"),
        toast = $("#toast"),
        live = null,
        group = "",
        tt = 0;
    if (!q) return;
    function $(s, r) {
        return (r || document).querySelector(s);
    }
    function $$(s, r) {
        return [].slice.call((r || document).querySelectorAll(s));
    }

    // say(text) reads text out to a screen reader.
    function say(text) {
        if (!live) {
            live = document.createElement("div");
            live.className = "vh";
            live.setAttribute("aria-live", "polite");
            document.body.append(live);
        }
        live.textContent = "";
        setTimeout(function () {
            live.textContent = text;
        }, 30);
    }

    // copy(text) -> a promise of whether text reached the clipboard: through
    // the clipboard API, else, on a page it refuses, through a selected field.
    function copy(text) {
        var field = function () {
            var ta = document.createElement("textarea"),
                had = document.activeElement,
                ok = false;
            ta.value = text;
            ta.setAttribute("readonly", "");
            ta.style.position = "fixed";
            ta.style.opacity = "0";
            document.body.append(ta);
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
            return navigator.clipboard.writeText(text).then(function () {
                return true;
            }, field);
        } catch (e) {
            return Promise.resolve(field());
        }
    }

    // A snippet's button copies it and confirms on itself, keeping its width.
    // A snippet wider than its box keeps its first line clear of the button; on
    // a phone the button is small and takes a row only when the first line
    // reaches it.
    var pen = document.createElement("canvas").getContext("2d");
    $$(".snip").forEach(function (w) {
        var p = $("pre", w),
            b = $(".copy", w),
            was = b.textContent,
            t = 0;
        b.addEventListener("click", function () {
            copy(p.textContent.replace(/\s+$/, "") + "\n").then(function (ok) {
                b.textContent = ok ? "Copied" : "Not copied";
                b.classList.toggle("copied", !!ok);
                b.classList.toggle("uncopied", !ok);
                say(ok ? "Copied the snippet" : "Could not copy");
                clearTimeout(t);
                t = setTimeout(function () {
                    b.textContent = was;
                    b.classList.remove("copied", "uncopied");
                }, 1500);
            });
        });
        new ResizeObserver(function () {
            var over = p.scrollWidth > p.clientWidth + 1;
            if (over !== w.classList.contains("over"))
                w.classList.toggle("over", over);
            var cs = getComputedStyle(p);
            pen.font = cs.fontSize + " " + cs.fontFamily;
            var clash =
                parseFloat(cs.paddingLeft) +
                    pen.measureText(p.textContent.split("\n")[0]).width +
                    8 >
                p.clientWidth - b.offsetWidth - 5;
            if (clash !== w.classList.contains("clash"))
                w.classList.toggle("clash", clash);
        }).observe(p);
    });

    // A long name in a table may break after _ . or /, which a phone's styles
    // allow, so a column need not be as wide as the name.
    $$("td code").forEach(function (c) {
        if (c.children.length || !/[_.\/]\w/.test(c.textContent)) return;
        var parts = c.textContent.split(/(?<=[_.\/])(?=\w)/);
        c.textContent = "";
        parts.forEach(function (part, i) {
            if (i) c.append(document.createElement("wbr"));
            c.append(part);
        });
    });

    $("#grid").addEventListener("click", function (e) {
        var b = e.target.closest(".cmd");
        if (!b) return;
        var text = b.textContent.trim().replace(/\s+/g, " ");
        copy(text).then(function (ok) {
            $$(".cmd.copied").forEach(function (x) {
                x.classList.remove("copied");
            });
            if (ok) {
                void b.offsetWidth;
                b.classList.add("copied");
            }
            toast.textContent = ok ? "Copied: " + text : "Could not copy";
            toast.classList.add("on");
            say(ok ? "Copied " + text : "Could not copy");
            clearTimeout(tt);
            tt = setTimeout(function () {
                toast.classList.remove("on");
                b.classList.remove("copied");
            }, 1500);
        });
    });

    // A row is a command with its line, a table's row, a snippet or a note.
    function rows(sec) {
        var out = [];
        $$("dt", sec).forEach(function (dt) {
            out.push([dt, dt.nextElementSibling]);
        });
        $$("tr, .snip, p, .states", sec).forEach(function (el) {
            if (!el.querySelector("th")) out.push([el]);
        });
        return out;
    }
    function has(text, words) {
        return (
            !!words.length &&
            words.every(function (w) {
                return text.indexOf(w) >= 0;
            })
        );
    }
    function find() {
        var words = q.value.toLowerCase().trim().split(/\s+/).filter(Boolean),
            hits = 0,
            first = null;
        secs.forEach(function (sec) {
            var any = false,
                title = has($("h2", sec).textContent.toLowerCase(), words);
            rows(sec).forEach(function (r) {
                var text = r
                        .map(function (el) {
                            return el.textContent;
                        })
                        .join(" ")
                        .toLowerCase(),
                    hit = has(text, words);
                r.forEach(function (el) {
                    el.classList.toggle("hit", hit);
                });
                if (hit) {
                    any = true;
                    if (!sec.hidden) {
                        hits++;
                        first = first || r[0];
                    }
                }
            });
            sec.classList.toggle("miss", !!words.length && !any && !title);
        });
        $("#found").textContent = !words.length
            ? ""
            : hits
              ? hits +
                (hits === 1 ? " match" : " matches") +
                ". Enter goes to the first."
              : "Nothing matches.";
        return first;
    }
    function show() {
        secs.forEach(function (s) {
            s.hidden = !!group && s.dataset.g !== group;
        });
        find();
    }
    q.addEventListener("input", find);
    q.addEventListener("keydown", function (e) {
        if (e.key !== "Enter") return;
        var first = find();
        if (!first) return;
        first.scrollIntoView({
            block: "center",
            behavior: reduced ? "auto" : "smooth",
        });
        var b = first.querySelector(".cmd");
        if (b) b.focus({ preventScroll: true });
    });
    var chips = $$(".find .chips .btn[data-g]");
    chips.forEach(function (b) {
        b.addEventListener("click", function () {
            group = b.dataset.g;
            chips.forEach(function (x) {
                x.setAttribute("aria-pressed", String(x === b));
            });
            show();
        });
    });
    $("#print").addEventListener("click", function () {
        print();
    });
    document.addEventListener("keydown", function (e) {
        if (e.key === "/" && !e.target.closest("input, textarea")) {
            q.focus();
            e.preventDefault();
        }
        if (e.key === "Escape" && e.target === q) {
            q.value = "";
            find();
        }
    });
})();
