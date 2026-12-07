// What the cookbook's scripts share: copy buttons, state icons, the Line's steps, a
// step-through player, a terminal that types, and the robot on its rail.
window.Demo = (function () {
    "use strict";
    var K = window.LooprailKit,
        reduced = matchMedia(
            "(prefers-reduced-motion: reduce)",
        ).matches;
    function $(s, r) {
        return (r || document).querySelector(s);
    }
    function $$(s, r) {
        return [].slice.call((r || document).querySelectorAll(s));
    }
    var live = null;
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

    // sti(state) -> render's icon of a run state.
    function sti(state) {
        return (
            '<svg class="sti" viewBox="2 2 28 28" aria-hidden="true" focusable="false"><use href="#st-' +
            state +
            '"/></svg>'
        );
    }

    // copyButton(button, text) copies text() and confirms on the button, which keeps its width.
    function copyButton(b, text, label) {
        var was = b.textContent,
            t = 0;
        b.addEventListener("click", function () {
            K.copy(text()).then(function (ok) {
                b.textContent = ok ? "Copied" : "Not copied";
                b.classList.toggle("copied", !!ok);
                b.classList.toggle("uncopied", !ok);
                say(
                    ok
                        ? "Copied " + (label || "the snippet")
                        : "Could not copy",
                );
                clearTimeout(t);
                t = setTimeout(function () {
                    b.textContent = was;
                    b.classList.remove("copied", "uncopied");
                }, 1500);
            });
        });
    }
    // Every pre gets a copy button, but a terminal.
    function snippets(root) {
        $$("pre:not(.term):not(.nocopy)", root).forEach(
            function (p) {
                if (p.parentNode.classList.contains("snip")) return;
                var w = document.createElement("div"),
                    b = document.createElement("button");
                w.className = "snip";
                p.before(w);
                w.append(p);
                b.type = "button";
                b.className = "btn copy";
                b.textContent = "Copy";
                b.setAttribute("aria-label", "Copy this snippet");
                w.append(b);
                copyButton(b, function () {
                    return p.textContent.replace(/\s+$/, "") + "\n";
                });
                // A snippet wider than its box keeps its first line clear of the button.
                // On a phone the button is small, no taller than the first line, and takes that row only when the first line reaches it.
                // The check runs on the next frame: a class toggled in the
                // observer itself can resize p again and log a loop error.
                var fit = 0;
                new ResizeObserver(function () {
                    cancelAnimationFrame(fit);
                    fit = requestAnimationFrame(check);
                }).observe(p);
                function check() {
                    var over = p.scrollWidth > p.clientWidth + 1;
                    if (over !== w.classList.contains("over"))
                        w.classList.toggle("over", over);
                    var cs = getComputedStyle(p);
                    pen.font = cs.fontSize + " " + cs.fontFamily;
                    var clash =
                        parseFloat(cs.paddingLeft) +
                            pen.measureText(
                                p.textContent.split("\n")[0],
                            ).width +
                            8 >
                        p.clientWidth - b.offsetWidth - 5;
                    if (clash !== w.classList.contains("clash"))
                        w.classList.toggle("clash", clash);
                }
            },
        );
    }
    var pen = document.createElement("canvas").getContext("2d");
    // A table marked stack carries each column's name on its cells, so a phone can show a row as a small card. The roles keep it a table to a screen reader.
    function labels(root) {
        $$("table.stack", root).forEach(function (t) {
            var heads = $$("tr:first-child > th", t).map(
                function (h) {
                    return h.textContent;
                },
            );
            t.classList.add("lab");
            t.setAttribute("role", "table");
            $$("tr", t).forEach(function (r, n) {
                r.setAttribute("role", "row");
                if (!n) r.classList.add("hd");
                $$("th", r).forEach(function (c) {
                    c.setAttribute("role", "columnheader");
                });
                $$("td", r).forEach(function (c, i) {
                    c.setAttribute("role", "cell");
                    c.dataset.th = heads[i] || "";
                });
            });
            $$("tbody", t).forEach(function (g) {
                g.setAttribute("role", "rowgroup");
            });
        });
        // A long name in a table may break after _ . or /, which a phone's styles allow, so a column need not be as wide as the name.
        $$("td code", root).forEach(function (c) {
            if (
                !c.children.length &&
                /[_.\/]\w/.test(c.textContent)
            )
                c.innerHTML = K.esc(c.textContent).replace(
                    /([_.\/])(?=\w)/g,
                    "$1<wbr>",
                );
        });
    }

    // step(kind, name) -> a step as the Line's rows draw it; setStep gives it a state.
    var WORDS = {
        pending: "not started",
        running: "running",
        passed: "passed",
        failed: "failed",
        waiting: "waiting on you",
        interrupted: "stopped, checkpoint kept",
        skipped: "skipped",
        cancelled: "cancelled",
    };
    var COLOUR = {
        waiting: "asking",
        interrupted: "asking",
        cancelled: "skipped",
    };
    function step(kind, name) {
        return (
            '<li class="step st-pending" data-step="' +
            name +
            '">' +
            K.mini(kind, 30) +
            '<span class="nm">' +
            name +
            '</span><span class="sw"></span></li>'
        );
    }
    function setStep(el, state, word) {
        if (
            el.dataset.state === state &&
            el.dataset.word === (word || "")
        )
            return;
        el.dataset.state = state;
        el.dataset.word = word || "";
        el.className =
            "step st-" +
            (COLOUR[state] || state) +
            (state === "running" || state === "waiting"
                ? " is-active"
                : "");
        $(".sw", el).innerHTML =
            (state === "pending" || state === "skipped"
                ? ""
                : sti(state)) + (word || WORDS[state]);
        void el.offsetWidth;
        el.classList.add("is-new");
    }

    // fit(el, htmls) keeps el as tall as the tallest of the texts it will show, at the page's width now and after a resize, so nothing below it moves.
    function fit(el, htmls) {
        function measure() {
            var c = el.cloneNode(false);
            c.removeAttribute("id");
            c.removeAttribute("aria-live");
            c.style.cssText =
                "position:absolute;visibility:hidden;min-height:0;box-sizing:border-box;width:" +
                el.getBoundingClientRect().width +
                "px";
            el.parentNode.append(c);
            var max = 0;
            htmls().forEach(function (h) {
                c.innerHTML = h;
                max = Math.max(max, c.offsetHeight);
            });
            el.parentNode.removeChild(c);
            el.style.minHeight = max + "px";
        }
        var w = 0,
            pend = 0;
        new ResizeObserver(function () {
            var n = el.getBoundingClientRect().width;
            if (Math.abs(n - w) < 1) return;
            w = n;
            cancelAnimationFrame(pend);
            pend = requestAnimationFrame(measure);
        }).observe(el);
        measure();
        w = el.getBoundingClientRect().width;
    }

    // keep(svg, x) scrolls a figure that is wider than its box, as on a phone, so x of its viewBox is in view.
    function keep(svg, x) {
        var box = svg.parentNode;
        if (box.scrollWidth <= box.clientWidth + 1) return;
        var vb = svg.viewBox.baseVal,
            px =
                ((x - vb.x) / vb.width) *
                svg.getBoundingClientRect().width;
        box.scrollTo({
            left: px - box.clientWidth / 2,
            behavior: reduced ? "auto" : "smooth",
        });
    }

    // player(el, steps, show) steps through a flow. show(i, forward) draws step
    // i whole, so Back and Restart need no undo. Each step has cap, what
    // happened, and next, what comes.
    function player(el, steps, show) {
        var i = 0,
            timer = 0,
            bar = $(".pl-bar", el),
            cap = $(".pl-cap", el);
        bar.innerHTML =
            '<button class="btn" type="button" data-act="back">Back</button><button class="btn primary" type="button" data-act="next">Next</button>' +
            '<button class="btn" type="button" data-act="play" aria-pressed="false">Play</button><button class="btn" type="button" data-act="reset">Restart</button>' +
            '<span class="pl-dots" aria-hidden="true">' +
            steps
                .map(function () {
                    return "<i></i>";
                })
                .join("") +
            '</span><span class="pl-count"></span>';
        var back = $('[data-act="back"]', bar),
            next = $('[data-act="next"]', bar),
            play = $('[data-act="play"]', bar),
            count = $(".pl-count", bar),
            dots = $$(".pl-dots i", bar);
        function draw(forward) {
            back.disabled = i === 0;
            next.disabled = i === steps.length - 1;
            count.textContent =
                "Step " + (i + 1) + " of " + steps.length;
            dots.forEach(function (d, n) {
                d.className = n < i ? "on" : n === i ? "now" : "";
            });
            cap.innerHTML = text(steps[i]);
            show(i, forward);
        }
        function text(s) {
            return (
                "<span>" +
                s.cap +
                '</span><span class="nx">' +
                (s.next || "") +
                "</span>"
            );
        }
        fit(cap, function () {
            return steps.map(text);
        });
        function stop() {
            clearInterval(timer);
            timer = 0;
            play.textContent = "Play";
            play.setAttribute("aria-pressed", "false");
        }
        function go(n, forward) {
            i = Math.max(0, Math.min(steps.length - 1, n));
            draw(forward);
            if (i === steps.length - 1) stop();
        }
        bar.addEventListener("click", function (e) {
            var b = e.target.closest("button");
            if (!b) return;
            var act = b.dataset.act;
            if (act === "play") {
                if (timer) return stop();
                if (i === steps.length - 1) go(0, false);
                play.textContent = "Pause";
                play.setAttribute("aria-pressed", "true");
                timer = setInterval(
                    function () {
                        go(i + 1, true);
                    },
                    el.dataset.pace ? +el.dataset.pace : 2600,
                );
                return;
            }
            stop();
            if (act === "back") go(i - 1, false);
            else if (act === "next") go(i + 1, true);
            else go(0, false);
        });
        el.addEventListener("keydown", function (e) {
            if (e.target.closest("input, textarea, select")) return;
            if (e.key === "ArrowRight") {
                stop();
                go(i + 1, true);
                e.preventDefault();
            } else if (e.key === "ArrowLeft") {
                stop();
                go(i - 1, false);
                e.preventDefault();
            }
        });
        draw(false);
        return {
            go: function (n) {
                stop();
                go(n, false);
            },
            at: function () {
                return i;
            },
        };
    }

    // terminal(pre) -> show(done, cmd, out, type): the lines of the earlier
    // steps at once, then cmd typed and out printed. With reduced motion, or
    // type false, all of it at once.
    function terminal(pre) {
        var t = 0;
        function line(cmd, out) {
            return (
                '<span class="pr">$ </span><span class="cm">' +
                K.esc(cmd) +
                "</span>\n" +
                (out
                    ? '<span class="out">' + out + "</span>\n"
                    : "")
            );
        }
        return function (done, cmd, out, type) {
            clearTimeout(t);
            var head = done
                    .map(function (d) {
                        return line(d[0], d[1]);
                    })
                    .join(""),
                n = 0;
            if (reduced || !type) {
                pre.innerHTML = head + line(cmd, out);
                pre.scrollTop = pre.scrollHeight;
                return;
            }
            (function tick() {
                pre.innerHTML =
                    head +
                    '<span class="pr">$ </span><span class="cm">' +
                    K.esc(cmd.slice(0, n)) +
                    '</span><span class="cur"></span>';
                pre.scrollTop = pre.scrollHeight;
                if (n < cmd.length) {
                    n += 2;
                    t = setTimeout(tick, 22);
                } else
                    t = setTimeout(function () {
                        pre.innerHTML = head + line(cmd, out);
                        pre.scrollTop = pre.scrollHeight;
                    }, 260);
            })();
        };
    }

    // rail(page, sections) draws one rail down the page's gutter with a stop at
    // each section's heading, and the robot rides to the section being read. A
    // stop runs while the reader is in its section and has passed once left.
    // With reduced motion the robot goes in hops.
    function rail(page, pick) {
        // The HTML parser puts an <svg> in the SVG namespace, so the script
        // need not name it.
        var holder = document.createElement("div");
        holder.innerHTML = "<svg></svg>";
        var svg = holder.firstChild,
            ys = [],
            secs = [],
            cur = -1,
            y = 0,
            to = 0,
            from = 0,
            t0 = 0,
            dur = 0,
            raf = 0,
            left = {},
            bot,
            gone,
            hot,
            stops = [],
            X = 0,
            builtH = 0,
            builtW = 0;
        svg.setAttribute("class", "rail");
        svg.setAttribute("aria-hidden", "true");
        page.prepend(svg);
        function build() {
            var gut =
                    parseFloat(
                        getComputedStyle(
                            document.documentElement,
                        ).getPropertyValue("--gut"),
                    ) *
                    parseFloat(
                        getComputedStyle(document.documentElement)
                            .fontSize,
                    ),
                small = gut < 60,
                pr = page.getBoundingClientRect();
            var tiny = gut < 40,
                off = tiny ? 0 : small ? 21 : 30,
                sc = small ? 0.72 : 1;
            secs = pick().filter(function (s) {
                return s.offsetParent !== null;
            });
            if (!secs.length) {
                svg.innerHTML = "";
                return;
            }
            var first = (
                secs[0].querySelector(".in") || secs[0]
            ).getBoundingClientRect();
            X =
                first.left -
                pr.left +
                gut -
                (tiny ? 19 : small ? 13 : 20);
            ys = secs.map(function (s) {
                var h = s.querySelector("h2") || s;
                return (
                    h.getBoundingClientRect().top -
                    pr.top +
                    (h.querySelector("small") ? 34 : 16)
                );
            });
            builtH = page.offsetHeight;
            builtW = page.offsetWidth;
            svg.setAttribute("width", X + 30);
            svg.setAttribute("height", builtH);
            var top = Math.max(8, ys[0] - 46),
                end = builtH - 14,
                out = [];
            out.push(
                '<path class="e" d="M' +
                    X +
                    " " +
                    top +
                    "V" +
                    end +
                    '"/><path class="e gone" id="rl-gone" d=""/><path class="e hot off" id="rl-hot" d=""/>',
            );
            ys.forEach(function (sy, n) {
                out.push(
                    '<g class="stop st-pending" transform="translate(' +
                        X +
                        " " +
                        sy +
                        ')"><circle class="ring" r="13"/><circle class="dot" r="6"/><use class="i-run" href="#st-running" x="-10" y="-10" width="20" height="20"/><use class="i-ok" href="#st-passed" x="-10" y="-10" width="20" height="20"/></g>',
                );
            });
            out.push(
                '<g class="bot" id="rl-bot"><line class="axle" x1="0" y1="0" x2="' +
                    -off +
                    '" y2="0"/><circle class="wheel" r="4.5"/><g transform="translate(' +
                    -off +
                    " 0) scale(" +
                    sc +
                    ')"><rect x="-13" y="-13" width="26" height="26" rx="4" fill="var(--f-agent)"/><path d="M-11 -13H11Q13 -13 13 -11V-6L-13 -9V-11Q-13 -13 -11 -13z" fill="var(--f-cap)"/><circle cx="4" cy="4" r="5" fill="var(--f-eye)"/><circle cx="3.2" cy="4.8" r="2.1" fill="var(--f-pupil)"/></g></g>',
            );
            svg.innerHTML = out.join("");
            bot = $("#rl-bot", svg);
            gone = $("#rl-gone", svg);
            hot = $("#rl-hot", svg);
            stops = $$(".stop", svg);
            svg.dataset.top = top;
            if (cur >= secs.length) cur = secs.length - 1;
            if (cur < 0) {
                y = top;
                paint();
            } else {
                to = spot(cur);
                if (!raf) {
                    y = to;
                }
                paint();
            }
            mark();
        }
        // The robot waits just above a stop, so the stop's icon stays in view.
        function spot(n) {
            return ys[n] - 27;
        }
        function paint() {
            var top = +svg.dataset.top;
            bot.setAttribute(
                "transform",
                "translate(" + X + " " + y.toFixed(1) + ")",
            );
            gone.setAttribute(
                "d",
                "M" +
                    X +
                    " " +
                    top +
                    "V" +
                    Math.max(top, y).toFixed(1),
            );
            var riding = Math.abs(to - y) > 0.5;
            hot.classList.toggle("off", !riding);
            if (riding)
                hot.setAttribute(
                    "d",
                    "M" +
                        X +
                        " " +
                        y.toFixed(1) +
                        "V" +
                        to.toFixed(1),
                );
            svg.dataset.y = y.toFixed(1);
            svg.dataset.riding = riding ? "1" : "";
        }
        function mark() {
            stops.forEach(function (s, n) {
                s.setAttribute(
                    "class",
                    "stop st-" +
                        (n === cur
                            ? "running"
                            : left[n]
                              ? "passed"
                              : "pending"),
                );
            });
        }
        function frame(now) {
            var k = Math.min(1, (now - t0) / dur);
            k =
                k < 0.5
                    ? 2 * k * k
                    : 1 - Math.pow(-2 * k + 2, 2) / 2;
            y = from + (to - from) * k;
            paint();
            raf = k < 1 ? requestAnimationFrame(frame) : 0;
        }
        function go(n) {
            if (n === cur || !secs.length) return;
            if (cur >= 0) left[cur] = true;
            cur = n;
            to = spot(n);
            mark();
            svg.dataset.at = n;
            if (reduced) {
                cancelAnimationFrame(raf);
                raf = 0;
                y = to;
                paint();
                return;
            }
            from = y;
            t0 = performance.now();
            dur = Math.max(
                280,
                Math.min(900, Math.abs(to - from) * 1.1),
            );
            if (!raf) raf = requestAnimationFrame(frame);
        }
        // The reader is in the last section whose top has passed a line 42% down the window, and at the page's foot in the last.
        function where() {
            if (!secs.length) return;
            var line = innerHeight * 0.42,
                n = 0;
            secs.forEach(function (s, i) {
                if (s.getBoundingClientRect().top <= line) n = i;
            });
            if (
                innerHeight + scrollY >=
                document.documentElement.scrollHeight - 4
            )
                n = secs.length - 1;
            go(n);
        }
        var pend = 0;
        function later() {
            if (!pend)
                pend = requestAnimationFrame(function () {
                    pend = 0;
                    where();
                });
        }
        addEventListener("scroll", later, { passive: true });
        // The rebuild runs on the next frame, as the snippets' check does.
        var grow = 0;
        new ResizeObserver(function () {
            cancelAnimationFrame(grow);
            grow = requestAnimationFrame(function () {
                if (
                    page.offsetHeight !== builtH ||
                    page.offsetWidth !== builtW
                ) {
                    build();
                    where();
                }
            });
        }).observe(page);
        build();
        where();
        return {
            rebuild: function () {
                cur = -1;
                left = {};
                build();
                where();
            },
        };
    }

    document.addEventListener("DOMContentLoaded", function () {
        snippets(document);
        labels(document);
    });
    return {
        $: $,
        $$: $$,
        fit: fit,
        keep: keep,
        reduced: reduced,
        say: say,
        sti: sti,
        copyButton: copyButton,
        snippets: snippets,
        step: step,
        setStep: setStep,
        player: player,
        terminal: terminal,
        rail: rail,
    };
})();
