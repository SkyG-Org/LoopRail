// The cookbook's pictures: a run's life, who answers, the lanes of a limit, and where time goes.
LooprailKit.ready(function () {
    "use strict";
    var D = window.Demo,
        K = window.LooprailKit,
        $ = D.$,
        $$ = D.$$;
    var BOT =
        '<rect x="-13" y="-13" width="26" height="26" rx="4" fill="var(--f-agent)"/><path d="M-11 -13H11Q13 -13 13 -11V-6L-13 -9V-11Q-13 -13 -11 -13z" fill="var(--f-cap)"/><circle cx="4" cy="4" r="5" fill="var(--f-eye)"/><circle cx="3.2" cy="4.8" r="2.1" fill="var(--f-pupil)"/>';
    function ease(k) {
        return k < 0.5
            ? 2 * k * k
            : 1 - Math.pow(-2 * k + 2, 2) / 2;
    }

    // ---- A run's life ----
    (function () {
        var fig = $("#life-fig");
        var B = {
            paused: [
                375,
                14,
                230,
                58,
                "Paused",
                "nothing new starts",
                "pending",
                "",
            ],
            running: [
                375,
                128,
                230,
                64,
                "Running",
                "steps start and finish",
                "running",
                "running",
            ],
            waiting: [
                10,
                128,
                210,
                64,
                "Waiting on you",
                "a question is open",
                "asking",
                "waiting",
            ],
            stopped: [
                760,
                128,
                210,
                64,
                "Stopped",
                "checkpoint kept",
                "skipped",
                "interrupted",
            ],
            passed: [
                375,
                262,
                230,
                58,
                "Passed",
                "checkpoint removed",
                "passed",
                "passed",
            ],
        };
        var E = {
            pause: "M460 128V77",
            unpause: "M520 72V123",
            ask: "M375 148H225",
            answer: "M220 174H370",
            stop: "M605 148H755",
            resume: "M760 174H610",
            pass: "M490 192V257",
            astop: "M115 192V236H865V197",
        };
        var out = [K.defs("lf")];
        Object.keys(E).forEach(function (k) {
            out.push(
                '<path class="e" id="lf-' +
                    k +
                    '" d="' +
                    E[k] +
                    '" marker-end="url(#lf-arrow)"/>',
            );
        });
        out.push(
            '<text class="c" x="452" y="106" text-anchor="end">p · Pause button</text><text class="c" x="528" y="106">p again</text>' +
                '<text class="m" x="298" y="140" text-anchor="middle">a failure · a human step</text><text class="c" x="298" y="192" text-anchor="middle">looprail runs answer</text>' +
                '<text class="c" x="682" y="140" text-anchor="middle">Ctrl-C, then kill</text><text class="c" x="682" y="192" text-anchor="middle">looprail runs resume</text>' +
                '<text class="m" x="500" y="222">every step passed</text><text class="m" x="128" y="228">answer "stop"</text><text class="m" x="978" y="256" text-anchor="end">--unattended: stops here, asks nobody</text>',
        );
        Object.keys(B).forEach(function (k) {
            var b = B[k];
            out.push(
                '<g class="sbox" id="sb-' +
                    k +
                    '" style="--st: var(--st-' +
                    b[6] +
                    ')"><rect class="ring" x="' +
                    (b[0] - 4) +
                    '" y="' +
                    (b[1] - 4) +
                    '" width="' +
                    (b[2] + 8) +
                    '" height="' +
                    (b[3] + 8) +
                    '" rx="14"/><rect class="b" x="' +
                    b[0] +
                    '" y="' +
                    b[1] +
                    '" width="' +
                    b[2] +
                    '" height="' +
                    b[3] +
                    '" rx="10"/>' +
                    (b[7]
                        ? '<use href="#st-' +
                          b[7] +
                          '" x="' +
                          (b[0] + 12) +
                          '" y="' +
                          (b[1] + b[3] / 2 - 11) +
                          '" width="22" height="22"/>'
                        : "") +
                    '<text class="t" x="' +
                    (b[0] + b[2] / 2 - 2) +
                    '" y="' +
                    (b[1] + b[3] / 2 - 3) +
                    '" text-anchor="middle">' +
                    b[4] +
                    '</text><text class="m" x="' +
                    (b[0] + b[2] / 2 - 2) +
                    '" y="' +
                    (b[1] + b[3] / 2 + 15) +
                    '" text-anchor="middle">' +
                    b[5] +
                    "</text></g>",
            );
        });
        out.push(
            '<path id="lf-measure" d="" fill="none" stroke="none"/><g id="lf-bot"><g transform="scale(.85)">' +
                BOT +
                '</g><circle class="wheel" cy="13.5" r="3.5" style="fill: var(--wheel)"/></g>',
        );
        fig.innerHTML = out.join("");
        var bot = $("#lf-bot", fig),
            measure = $("#lf-measure", fig),
            raf = 0,
            was = "running",
            settle = 0;
        function anchor(k) {
            var b = B[k];
            return [b[0] + b[2] - 24, b[1] + b[3] / 2];
        }
        function place(x, y) {
            bot.setAttribute(
                "transform",
                "translate(" +
                    x.toFixed(1) +
                    " " +
                    y.toFixed(1) +
                    ")",
            );
            fig.dataset.bot = x.toFixed(0) + "," + y.toFixed(0);
        }
        function mark(edge, cls) {
            Object.keys(E).forEach(function (k) {
                var p = $("#lf-" + k, fig),
                    on = k === edge;
                p.setAttribute(
                    "class",
                    "e" + (on ? " " + cls : ""),
                );
                p.setAttribute(
                    "marker-end",
                    "url(#lf-arrow" + (on ? "-hot" : "") + ")",
                );
            });
        }
        var flow = [
            {
                st: "running",
                cap: "<b>A run is going.</b> Steps start and finish, and each finished step goes into the checkpoint.",
                next: "hold it a moment: <code>p</code> in the terminal UI, or Pause on the page.",
            },
            {
                st: "paused",
                edge: "pause",
                cap: "<b>Paused.</b> Running steps finish, nothing new starts, and agent sessions stay live.",
                next: "<code>p</code> again.",
            },
            {
                st: "running",
                edge: "unpause",
                cap: "<b>Running again.</b> A pause loses nothing.",
                next: "a gate fails and the file sends it nowhere else.",
            },
            {
                st: "waiting",
                edge: "ask",
                cap: "<b>Waiting on you.</b> <code>looprail runs status &lt;run-id&gt;</code> shows the question, with the exact command that answers it.",
                next: "<code>looprail runs answer &lt;run-id&gt; retry 'Run the tests first.'</code>",
            },
            {
                st: "running",
                edge: "answer",
                cap: "<b>Your answer retried the step.</b> <code>skip</code> would have gone on without it, and <code>stop</code> would have stopped the run.",
                next: "stop for today: <code>Ctrl-C</code> or <code>q</code>, then choose to kill.",
            },
            {
                st: "stopped",
                edge: "stop",
                cap: "<b>Stopped, checkpoint kept.</b> An <code>--unattended</code> run lands here by itself instead of asking.",
                next: "tomorrow: <code>looprail runs resume &lt;run-id&gt;</code>.",
            },
            {
                st: "running",
                edge: "resume",
                cap: "<b>Resumed from the checkpoint.</b> Finished steps are skipped. A step that was mid-way runs again. <code>looprail run --continue</code> does the same from a run folder.",
                next: "every step passes.",
            },
            {
                st: "passed",
                edge: "pass",
                cap: "<b>Passed.</b> The checkpoint is removed, so there is nothing left to resume. <code>looprail run --fresh my.toml</code> starts over.",
                next: "",
            },
        ];
        D.player($("#life-player"), flow, function (i, forward) {
            var f = flow[i],
                a = anchor(was),
                b = anchor(f.st);
            cancelAnimationFrame(raf);
            clearTimeout(settle);
            raf = 0;
            Object.keys(B).forEach(function (k) {
                $("#sb-" + k, fig).setAttribute(
                    "class",
                    "sbox" + (k === f.st ? " on" : ""),
                );
            });
            fig.dataset.state = f.st;
            was = f.st;
            D.keep(fig, B[f.st][0] + B[f.st][2] / 2);
            if (!forward || !f.edge || D.reduced) {
                mark(forward ? f.edge : "", "gone");
                place(b[0], b[1]);
                return;
            }
            mark(f.edge, "hot");
            measure.setAttribute(
                "d",
                "M" +
                    a[0] +
                    " " +
                    a[1] +
                    "L" +
                    E[f.edge].slice(1) +
                    "L" +
                    b[0] +
                    " " +
                    b[1],
            );
            var len = measure.getTotalLength(),
                t0 = performance.now(),
                dur = Math.max(700, Math.min(1500, len * 2.4));
            raf = requestAnimationFrame(function frame(now) {
                var k = Math.min(1, (now - t0) / dur),
                    p = measure.getPointAtLength(len * ease(k));
                place(p.x, p.y);
                if (k < 1) raf = requestAnimationFrame(frame);
                else {
                    raf = 0;
                    settle = setTimeout(function () {
                        mark(f.edge, "gone");
                    }, 900);
                }
            });
        });
    })();

    // ---- Who is watching ----
    (function () {
        var W = {
            web: [
                "looprail run --web",
                "my.toml",
                "<b>You answer</b>, on the live page in the browser.",
            ],
            tui: [
                "looprail run --tui",
                "my.toml",
                "<b>You answer</b>, in the terminal UI.",
            ],
            detach: [
                "looprail run --detach",
                "my.toml",
                "<b>Nobody yet.</b> The run waits for whoever attaches: <code>looprail runs status &lt;run-id&gt;</code> shows the question and <code>looprail runs answer</code> answers it.",
            ],
            mcp: [
                "looprail install",
                "",
                "<b>Your agent answers</b> through <code>provide_looprail_input</code>, usually after asking you. It runs <code>looprail mcp</code> for you.",
            ],
            std: [
                "looprail run --std",
                "my.toml",
                "<b>A program answers</b>, in JSON lines on stdin. Events come out on stdout.",
            ],
        };
        var way = "web",
            box = $("#unatt");
        $$(".way .pic").forEach(function (p) {
            p.innerHTML = K.mini(p.dataset.k, 30);
        });
        var NOBODY =
            "<b>Nobody answers.</b> Wherever the run would ask a person, it stops and keeps its checkpoint. Resume it with a person around: <code>looprail runs resume</code>.";
        function ans(html, icon) {
            return D.sti(icon) + "<span>" + html + "</span>";
        }
        function draw() {
            var w = W[way],
                un = box.checked && way !== "mcp";
            box.disabled = way === "mcp";
            // The command in the build's shell colours: the command's name, then its flags.
            $("#who-cmd code").innerHTML = (
                w[0] +
                (un ? " --unattended" : "") +
                (w[1] ? " " + w[1] : "")
            )
                .split(" ")
                .map(function (word, n) {
                    if (!n) return '<span class="tk-h">' + K.esc(word) + "</span>";
                    if (word.indexOf("--") === 0)
                        return '<span class="tk-k">' + K.esc(word) + "</span>";
                    return K.esc(word);
                })
                .join(" ");
            $("#who-ans").innerHTML = un
                ? ans(NOBODY, "interrupted")
                : ans(w[2], "waiting");
        }
        $$(".way").forEach(function (b) {
            b.addEventListener("click", function () {
                way = b.dataset.w;
                $$(".way").forEach(function (x) {
                    x.setAttribute("aria-pressed", String(x === b));
                });
                draw();
            });
        });
        box.addEventListener("change", draw);
        draw();
        D.fit($("#who-ans"), function () {
            return Object.keys(W)
                .map(function (k) {
                    return ans(W[k][2], "waiting");
                })
                .concat(ans(NOBODY, "interrupted"));
        });
    })();

    // ---- The lanes of a limit ----
    (function () {
        var range = $("#par-n"),
            lanes = $("#par-lanes"),
            cap = $("#par-cap"),
            queue = $("#par-queue"),
            play = $("#par-play"),
            t = 0,
            timer = 0,
            ITEMS = 6;
        function rounds() {
            return Math.ceil(ITEMS / +range.value);
        }
        function text(n, t) {
            var R = Math.ceil(ITEMS / n),
                started = Math.min(ITEMS, t * n),
                running =
                    t >= 1 && t <= R
                        ? Math.min(n, ITEMS - (t - 1) * n)
                        : 0,
                done = Math.min(ITEMS, Math.max(0, t - 1) * n),
                waiting = ITEMS - started;
            return t === 0
                ? "<span><b>Six steps are ready.</b> The limit opens " +
                      n +
                      (n === 1 ? " slot." : " slots.") +
                      '</span><span class="nx">the first ' +
                      (n === 1
                          ? "one takes the slot."
                          : Math.min(n, ITEMS) +
                            " take a slot each.") +
                      "</span>"
                : t <= R
                  ? "<span><b>Round " +
                    t +
                    " of " +
                    R +
                    ".</b> " +
                    running +
                    " running, " +
                    waiting +
                    " waiting for a slot, " +
                    done +
                    ' done.</span><span class="nx">' +
                    (t < R
                        ? "they finish, and the slots they free go to the next waiting steps."
                        : "the last ones finish.") +
                    "</span>"
                  : "<span><b>All six passed, in " +
                    R +
                    (R === 1 ? " round." : " rounds.") +
                    "</b> " +
                    (n < ITEMS
                        ? "A higher limit means fewer rounds, until the machine's own limit caps it."
                        : "Nothing waited: every step had a slot.") +
                    '</span><span class="nx"></span>';
        }
        function draw() {
            var n = +range.value,
                R = rounds(),
                html =
                    '<div class="lane ticks"><span></span>' +
                    [1, 2, 3, 4, 5, 6]
                        .map(function (r) {
                            return (
                                "<span>" +
                                (r <= R ? "round " + r : "") +
                                "</span>"
                            );
                        })
                        .join("") +
                    "</div>";
            for (var l = 0; l < ITEMS; l++) {
                html +=
                    '<div class="lane' +
                    (l < n ? "" : " shut") +
                    '"><span>slot ' +
                    (l + 1) +
                    "</span>";
                for (var r = 0; r < 6; r++) {
                    var item = r * n + l,
                        has = l < n && item < ITEMS,
                        state =
                            !has || r > t - 1
                                ? ""
                                : r === t - 1
                                  ? "run"
                                  : "done";
                    html +=
                        '<span class="cell ' +
                        state +
                        '">' +
                        (state
                            ? K.mini("agent", 20) +
                              "item " +
                              (item + 1) +
                              D.sti(
                                  state === "run"
                                      ? "running"
                                      : "passed",
                              )
                            : "") +
                        "</span>";
                }
                html += "</div>";
            }
            lanes.innerHTML = html;
            var waiting = ITEMS - Math.min(ITEMS, t * n);
            queue.innerHTML = waiting
                ? new Array(waiting + 1).join(K.mini("agent", 22))
                : "<span>nobody</span>";
            $("#par-out").textContent = n;
            // The build coloured the TOML; only its number changes.
            $("#par-toml .tk-n").textContent = n;
            $("#par-back").disabled = t === 0;
            $("#par-next").disabled = t > R;
            cap.innerHTML = text(n, t);
            lanes.dataset.t = t;
        }
        function stop() {
            clearInterval(timer);
            timer = 0;
            play.textContent = "Play";
            play.setAttribute("aria-pressed", "false");
        }
        function go(n) {
            t = Math.max(0, Math.min(rounds() + 1, n));
            draw();
            if (t > rounds()) stop();
        }
        $("#par-next").addEventListener("click", function () {
            stop();
            go(t + 1);
        });
        $("#par-back").addEventListener("click", function () {
            stop();
            go(t - 1);
        });
        $("#par-reset").addEventListener("click", function () {
            stop();
            go(0);
        });
        play.addEventListener("click", function () {
            if (timer) return stop();
            if (t > rounds()) go(0);
            play.textContent = "Pause";
            play.setAttribute("aria-pressed", "true");
            timer = setInterval(function () {
                go(t + 1);
            }, 1700);
        });
        range.addEventListener("input", function () {
            go(Math.min(t, 1));
        });
        draw();
        D.fit(cap, function () {
            var all = [];
            for (var n = 1; n <= ITEMS; n++)
                for (var k = 0; k <= Math.ceil(ITEMS / n) + 1; k++)
                    all.push(text(n, k));
            return all;
        });
    })();

    // ---- Why slow ----
    (function () {
        var tl = $("#tl"),
            segs = $$(".seg", tl),
            cards = $$("#lg > div"),
            picked = "";
        $('#lg [data-c="wait"]').insertAdjacentHTML(
            "afterbegin",
            D.sti("waiting"),
        );
        $('#lg [data-c="run"]').insertAdjacentHTML(
            "afterbegin",
            D.sti("running"),
        );
        function show(c, flash) {
            tl.classList.toggle("has", !!c);
            segs.forEach(function (s) {
                s.classList.toggle("hi", s.dataset.c === c);
                s.setAttribute(
                    "aria-pressed",
                    String(!!picked && s.dataset.c === picked),
                );
            });
            cards.forEach(function (d) {
                var on = d.dataset.c === c;
                d.classList.toggle("hi", on);
                d.classList.remove("flash");
                if (on && flash) {
                    void d.offsetWidth;
                    d.classList.add("flash");
                }
            });
        }
        segs.forEach(function (s) {
            s.addEventListener("click", function () {
                picked = picked === s.dataset.c ? "" : s.dataset.c;
                show(picked, true);
                if (picked)
                    D.say(
                        $('#lg [data-c="' + picked + '"]')
                            .textContent,
                    );
            });
            s.addEventListener("mouseenter", function () {
                show(s.dataset.c);
            });
            s.addEventListener("mouseleave", function () {
                show(picked);
            });
            s.addEventListener("focus", function () {
                show(s.dataset.c);
            });
            s.addEventListener("blur", function () {
                show(picked);
            });
        });
    })();
});
