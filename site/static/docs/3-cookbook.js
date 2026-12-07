// The cookbook: filter by word and by group, mark the recipe being read, open the bullets, and play stop and resume.
// The js class marks a page whose scripts run, so the list of recipes can be a drawer on a phone.
document.documentElement.classList.add("js");
LooprailKit.ready(function () {
    "use strict";
    var D = window.Demo,
        $ = D.$,
        $$ = D.$$,
        secs = $$(".sec"),
        q = $("#q"),
        group = "",
        links = $$("#toc a");
    var rail = D.rail($("#page"), function () {
        return secs;
    });

    function filter() {
        var words = q.value
                .toLowerCase()
                .trim()
                .split(/\s+/)
                .filter(Boolean),
            shown = 0;
        secs.forEach(function (s) {
            var hay = (
                s.dataset.k +
                " " +
                $("h2", s).textContent
            ).toLowerCase();
            var hit =
                (!group || s.dataset.g === group) &&
                words.every(function (w) {
                    return hay.indexOf(w) >= 0;
                });
            s.hidden = !hit;
            if (hit) shown++;
            $('#toc a[href="#' + s.id + '"]').hidden = !hit;
        });
        $$("#toc .grp").forEach(function (g) {
            g.hidden = !links.some(function (a) {
                return a.dataset.g === g.dataset.g && !a.hidden;
            });
        });
        $("#shown").textContent =
            shown === secs.length
                ? ""
                : shown + " of " + secs.length + " recipes shown";
        $("#none").hidden = shown > 0;
        rail.rebuild();
        current();
    }
    q.addEventListener("input", filter);
    $$(".side .chips .btn").forEach(function (b) {
        b.addEventListener("click", function () {
            group = b.dataset.g;
            $$(".side .chips .btn").forEach(function (x) {
                x.setAttribute("aria-pressed", String(x === b));
            });
            filter();
        });
    });
    $("#clear").addEventListener("click", function () {
        q.value = "";
        $(".side .chips .btn").click();
        q.focus();
    });
    document.addEventListener("keydown", function (e) {
        if (
            e.key === "/" &&
            !e.target.closest("input, textarea")
        ) {
            nav(true, false);
            q.focus();
            e.preventDefault();
        }
    });

    // The list marks the recipe being read, by the rule the rail uses.
    function current() {
        var line = innerHeight * 0.42,
            at = null;
        secs.forEach(function (s) {
            if (
                !s.hidden &&
                (at === null ||
                    s.getBoundingClientRect().top <= line)
            )
                at = s;
        });
        if (
            at &&
            innerHeight + scrollY >=
                document.documentElement.scrollHeight - 4
        )
            at = secs
                .filter(function (s) {
                    return !s.hidden;
                })
                .pop();
        links.forEach(function (a) {
            if (at && a.getAttribute("href") === "#" + at.id)
                a.setAttribute("aria-current", "true");
            else a.removeAttribute("aria-current");
        });
    }
    var pend = 0;
    addEventListener(
        "scroll",
        function () {
            if (!pend)
                pend = requestAnimationFrame(function () {
                    pend = 0;
                    current();
                });
        },
        { passive: true },
    );
    current();

    // On a phone the list is a drawer that the bar's menu button opens, shut at first. Its close button, picking a
    // recipe, Escape or a tap beside it shuts it. While it is open the page behind is inert, so Tab stays in the drawer.
    var menu = $("#menu"),
        side = $("#side"),
        root = document.documentElement,
        phone = matchMedia("(max-width: 860px)");
    function nav(open, focus) {
        open = open && phone.matches;
        if (open === root.classList.contains("nav-open")) return;
        root.classList.toggle("nav-open", open);
        menu.setAttribute("aria-expanded", String(open));
        [$(".top"), $("#bar"), $("#page"), $(".foot")].forEach(
            function (el) {
                if (el) el.inert = open;
            },
        );
        if (open && focus !== false) {
            var at = $("#toc a[aria-current]");
            if (at)
                side.scrollTop =
                    at.offsetTop - side.clientHeight / 2;
            side.focus({ preventScroll: true });
        }
        if (!open && focus) menu.focus();
    }
    menu.addEventListener("click", function () {
        nav(menu.getAttribute("aria-expanded") !== "true");
    });
    $("#scrim").addEventListener("click", function () {
        nav(false);
    });
    $("#shut").addEventListener("click", function () {
        nav(false, true);
    });
    side.addEventListener("click", function (e) {
        if (e.target.closest("a")) nav(false);
    });
    document.addEventListener("keydown", function (e) {
        if (
            e.key === "Escape" &&
            root.classList.contains("nav-open")
        )
            nav(false, true);
    });
    phone.addEventListener("change", function () {
        nav(false);
    });

    var all = $("#openall");
    all.addEventListener("click", function () {
        var open = all.getAttribute("aria-pressed") !== "true";
        all.setAttribute("aria-pressed", String(open));
        all.textContent = open
            ? 'Close every "good to know"'
            : 'Open every "good to know"';
        $$("details.know:not(.sup)").forEach(function (d) {
            d.open = open;
        });
    });

    // See the looprail: the steps of fix-and-review, each drawn as its kind.
    $("#see-steps").innerHTML = [
        ["inputs", "inputs"],
        ["agent", "code"],
        ["shell-gate", "tests"],
        ["shell", "diff"],
        ["decision-model", "size"],
        ["agent-gate", "review"],
    ]
        .map(function (s) {
            return D.step(s[0], s[1]);
        })
        .join("");
    $$("#see-steps .step").forEach(function (el, n) {
        $(".sw", el).textContent = [
            "what you give it",
            "agent",
            "shell-gate",
            "shell",
            "decision-model",
            "agent-gate",
        ][n];
    });

    // Stop a run, then resume it.
    var ID = "a-028aac4ddb2f",
        term = D.terminal($("#stop-term")),
        state = $("#stop-state"),
        ck = $("#stop-ck");
    $("#stop-steps").innerHTML =
        D.step("agent", "code") +
        D.step("shell-gate", "tests") +
        D.step("agent-gate", "review");
    var els = $$("#stop-steps .step");
    var flow = [
        {
            cmd: 'looprail run --detach fix-and-review \'{"task":"Fix the flaky test"}\'',
            out: ID,
            run: ["running", "running"],
            s: ["running", "pending", "pending"],
            ck: "Checkpoint: nothing has finished yet.",
            cap: "<b>The run starts in the background</b> and prints its run id. <code>code</code> is running.",
            next: "ask how it is doing.",
        },
        {
            cmd: "looprail runs status " + ID,
            out: "fix-and-review   running\n  code     passed\n  tests    running\n  review   not started",
            run: ["running", "running"],
            s: ["passed", "running", "pending"],
            ck: "Checkpoint: <code>code</code> passed.",
            cap: "<b><code>code</code> passed, and the checkpoint has it.</b> <code>tests</code> is mid-way.",
            next: "stop the run for today.",
        },
        {
            cmd: "looprail runs",
            out:
                ID +
                '   fix-and-review   running\n<span class="cm">Enter</span> opens the run, <span class="cm">s</span> stops it\n<span class="bad">stopped</span>, the checkpoint stays',
            run: ["asking", "stopped"],
            s: ["passed", "interrupted", "pending"],
            ck: "Checkpoint kept: <code>code</code> passed.",
            cap: '<b>You stopped it.</b> <code>tests</code> was cut off mid-way. What had finished is kept. <code>Ctrl-C</code> then "kill" does the same from the terminal UI.',
            next: "come back tomorrow and look for the run.",
        },
        {
            cmd: "looprail runs",
            out: ID + "   fix-and-review   interrupted   resumable",
            run: ["asking", "stopped"],
            s: ["passed", "interrupted", "pending"],
            ck: "Checkpoint kept: <code>code</code> passed.",
            cap: "<b>Nothing was lost overnight.</b> The run is listed as resumable.",
            next: "continue it. The start of the id is enough.",
        },
        {
            cmd: "looprail runs resume a-028a",
            out: "  code     passed, not run again\n  tests    running",
            run: ["running", "running"],
            s: [
                ["passed", "passed, kept"],
                ["running", "running again"],
                "pending",
            ],
            ck: "Checkpoint: <code>code</code> passed.",
            cap: "<b>It carries on from the checkpoint.</b> <code>code</code> is skipped. <code>tests</code> was mid-way, so it runs again. Same thing from a run folder: <code>looprail run --continue</code>.",
            next: "the tests pass and the review starts.",
        },
        {
            cmd: "looprail runs status --watch a-028a",
            out: '  tests    <span class="ok">passed</span>\n  review   running',
            run: ["running", "running"],
            s: [["passed", "passed, kept"], "passed", "running"],
            ck: "Checkpoint: <code>code</code> and <code>tests</code> passed.",
            cap: "<b><code>tests</code> passed.</b> <code>review</code> is running. Ctrl-C here stops watching, not the run.",
            next: "the last step passes.",
        },
        {
            cmd: "looprail runs status --watch a-028a",
            out: '  tests    <span class="ok">passed</span>\n  review   <span class="ok">passed</span>\n<span class="ok">fix-and-review passed</span>',
            run: ["passed", "passed"],
            s: [["passed", "passed, kept"], "passed", "passed"],
            ck: "Checkpoint removed: there is nothing left to resume.",
            cap: "<b>The run passed.</b> A run that passes removes its checkpoint.",
            next: "",
        },
    ];
    D.fit(ck, function () {
        return flow.map(function (f) {
            return f.ck;
        });
    });
    D.player($("#stop-player"), flow, function (i, forward) {
        var f = flow[i],
            same = i > 0 && flow[i - 1].cmd === f.cmd && i === 6;
        var done = flow
            .slice(0, same ? i - 1 : i)
            .filter(function (x, n, a) {
                return !(
                    n < a.length - 1 &&
                    a[n + 1].cmd === x.cmd &&
                    n === 5
                );
            })
            .map(function (x) {
                return [x.cmd, x.out];
            });
        term(done, f.cmd, f.out, forward && !same);
        state.className = "runstate st-" + f.run[0];
        state.textContent = f.run[1];
        ck.innerHTML = f.ck;
        f.s.forEach(function (s, n) {
            if (typeof s === "string") D.setStep(els[n], s);
            else D.setStep(els[n], s[0], s[1]);
        });
    });
});
