(function () {
  var q = document.getElementById("q");
  var results = document.getElementById("results");
  var toc = document.getElementById("toc");
  var main = document.getElementById("content");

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

  // Theme: the system's until the reader picks one.
  document.getElementById("theme").addEventListener("click", function () {
    var root = document.documentElement;
    var dark = root.getAttribute("data-theme")
      ? root.getAttribute("data-theme") === "dark"
      : matchMedia("(prefers-color-scheme: dark)").matches;
    var next = dark ? "light" : "dark";
    root.setAttribute("data-theme", next);
    try {
      localStorage.setItem("guide-theme", next);
    } catch (e) {}
  });

  var menu = document.getElementById("menu");
  function setMenu(open) {
    document.body.classList.toggle("menu", open);
    menu.setAttribute("aria-expanded", open ? "true" : "false");
  }
  menu.addEventListener("click", function () {
    setMenu(!document.body.classList.contains("menu"));
  });
  toc.addEventListener("click", function (e) {
    if (e.target.closest("a")) setMenu(false);
  });

  // Syntax colours for the TOML and JSON examples. Each grammar is one
  // pattern whose groups are tried in order at every position.
  var grammars = {
    toml: {
      re: /("""[\s\S]*?"""|'''[\s\S]*?'''|"(?:\\.|[^"\\\n])*"|'[^'\n]*')|(#.*)|(^[ \t]*\[\[?[\w.\-"' ]+\]\]?(?=[ \t]*(?:#|$)))|([\w.\-]+(?=[ \t]*=))|\b(true|false)\b|([+-]?\b\d[\d_:.\-TZ]*\b)/gm,
      kinds: ["str", "com", "tab", "key", "lit", "num"],
    },
    json: {
      re: /("(?:\\.|[^"\\])*"(?=\s*:))|("(?:\\.|[^"\\])*")|\b(true|false|null)\b|(-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b)/g,
      kinds: ["key", "str", "lit", "num"],
    },
  };
  grammars.ini = grammars.toml;
  function colour(code, grammar) {
    var text = code.textContent;
    var frag = document.createDocumentFragment();
    var last = 0;
    var m;
    grammar.re.lastIndex = 0;
    while ((m = grammar.re.exec(text))) {
      if (m[0] === "") {
        grammar.re.lastIndex++;
        continue;
      }
      var kind = "";
      for (var g = 1; g < m.length; g++) if (m[g] != null) kind = grammar.kinds[g - 1];
      frag.appendChild(document.createTextNode(text.slice(last, m.index)));
      var span = el("span", "t-" + kind);
      if (kind === "str") {
        // A {{ reference }} inside a string stands out from the text around it.
        m[0].split(/(\{\{.*?\}\})/).forEach(function (part, i) {
          if (part) span.appendChild(i % 2 ? el("span", "t-ref", part) : document.createTextNode(part));
        });
      } else {
        span.textContent = m[0];
      }
      frag.appendChild(span);
      last = m.index + m[0].length;
    }
    frag.appendChild(document.createTextNode(text.slice(last)));
    code.textContent = "";
    code.appendChild(frag);
  }
  all("main pre code[class^='language-']").forEach(function (code) {
    var grammar = grammars[code.className.slice("language-".length)];
    if (grammar) colour(code, grammar);
  });

  all("main pre").forEach(function (pre) {
    var b = el("button", "copy", "Copy");
    b.type = "button";
    b.addEventListener("click", function () {
      navigator.clipboard.writeText(pre.querySelector("code").textContent).then(function () {
        b.textContent = "Copied";
        setTimeout(function () {
          b.textContent = "Copy";
        }, 1200);
      });
    });
    pre.appendChild(b);
  });

  all("main h2, main h3[id], main h4[id]").forEach(function (h) {
    var id = h.id || h.parentNode.id;
    if (!id) return;
    var a = el("a", "hash", "#");
    a.href = "#" + id;
    a.setAttribute("aria-label", "Link to this heading");
    h.appendChild(a);
  });

  // Filter chips: a bar names its list, a button its group.
  all(".chips").forEach(function (bar) {
    var list = document.getElementById(bar.getAttribute("data-for"));
    bar.addEventListener("click", function (e) {
      var b = e.target.closest("button");
      if (!b) return;
      all("button", bar).forEach(function (o) {
        o.setAttribute("aria-pressed", o === b ? "true" : "false");
      });
      var want = b.getAttribute("data-group");
      all("[data-group]", list).forEach(function (item) {
        item.hidden = want !== "" && item.getAttribute("data-group") !== want;
      });
    });
  });
  function showAll(node) {
    var bar = document.querySelector('.chips[data-for="' + node.parentNode.id + '"]');
    if (bar) bar.querySelector("button").click();
  }

  // A table or code block that scrolls becomes a stop for the keyboard, so it
  // can be scrolled without a mouse, named by what it holds and where it is.
  // One that fits stays out of the tab order.
  function placeOf(node) {
    for (var n = node; n && n !== main; n = n.parentNode) {
      for (var p = n.previousElementSibling; p; p = p.previousElementSibling) {
        if (/^H[2-4]$/.test(p.tagName)) return squash(p.textContent.replace(/#$/, ""));
      }
      if (n.hasAttribute && n.hasAttribute("data-name")) return n.getAttribute("data-name");
      if (n.tagName === "SECTION") return n.getAttribute("data-title");
    }
    return "";
  }
  function whatOf(box) {
    if (box.tagName === "PRE") {
      var code = box.querySelector("code");
      var lang = code && code.className.indexOf("language-") === 0 ? code.className.slice(9).toUpperCase() + " " : "";
      return (lang || "Code ") + "example";
    }
    var heads = all("thead th", box).map(function (th) {
      return squash(th.textContent);
    });
    return heads.length ? "Table of " + heads.join(", ") : "Table";
  }
  function scrollStops() {
    var used = {};
    all("main pre, main .tablewrap").forEach(function (box) {
      var scrolls = box.scrollWidth > box.clientWidth + 1 || box.scrollHeight > box.clientHeight + 1;
      if (!scrolls) {
        ["tabindex", "role", "aria-label"].forEach(function (a) {
          box.removeAttribute(a);
        });
        return;
      }
      var place = placeOf(box);
      var label = whatOf(box) + (place ? ", " + place : "");
      used[label] = (used[label] || 0) + 1;
      if (used[label] > 1) label += " (" + used[label] + ")";
      box.setAttribute("tabindex", "0");
      box.setAttribute("role", "region");
      box.setAttribute("aria-label", label);
    });
  }
  scrollStops();
  var stopsQueued = 0;
  window.addEventListener("resize", function () {
    clearTimeout(stopsQueued);
    stopsQueued = setTimeout(scrollStops, 200);
  });
  document.addEventListener(
    "toggle",
    function () {
      clearTimeout(stopsQueued);
      stopsQueued = setTimeout(scrollStops, 50);
    },
    true,
  );

  // Groups of the contents fold, and stay as the reader left them.
  var folded = {};
  try {
    folded = JSON.parse(localStorage.getItem("guide-toc") || "{}") || {};
  } catch (e) {}
  all("details.group", toc).forEach(function (d) {
    var name = d.getAttribute("data-group");
    if (Object.prototype.hasOwnProperty.call(folded, name)) d.open = !folded[name];
    d.addEventListener("toggle", function () {
      folded[name] = !d.open;
      try {
        localStorage.setItem("guide-toc", JSON.stringify(folded));
      } catch (e) {}
    });
  });

  // reveal opens every fold that hides a node of the page, and the group of
  // the contents that lists its section.
  function reveal(node) {
    for (var d = node.closest("details"); d; d = d.parentNode.closest("details")) d.open = true;
    var s = node.closest("section");
    var a = s && links[s.id];
    var group = a && a.closest("details");
    if (group) group.open = true;
  }
  window.addEventListener("hashchange", function () {
    var n = location.hash && document.getElementById(decodeURIComponent(location.hash.slice(1)));
    if (n && !toc.contains(n)) reveal(n);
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
    var line = 90;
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
    var top = a.closest("#toc ol:not(.sub) > li");
    top.classList.add("open");
    top.querySelector("a").classList.add("here");
    var group = a.closest("details");
    if (group && !group.open) return;
    var box = a.getBoundingClientRect();
    var frame = toc.getBoundingClientRect();
    if (box.top < frame.top + 8 || box.bottom > frame.bottom - 8) {
      toc.scrollTop += box.top - frame.top - frame.height / 2;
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
  var opened = location.hash && document.getElementById(decodeURIComponent(location.hash.slice(1)));
  if (opened && !toc.contains(opened)) reveal(opened);

  // Search: every command, permission, tool and event has an entry of its
  // own, then every heading, then every table row that names something.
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
      rank: /tool$/.test(n.getAttribute("data-kind")) && n.closest("article") !== n ? 1 : 0,
    });
  });
  all("section", main).forEach(function (s) {
    var heads = [s].concat(all("h3[id], h4[id]", s).filter(function (h) {
      return !h.closest("[data-kind]");
    }));
    heads.forEach(function (h, i) {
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
  var searchPrefix = (document.body.getAttribute("data-search-prefix") || "").toLowerCase();
  entries.forEach(function (e) {
    e.lt = e.title.toLowerCase();
    if (searchPrefix && e.lt.indexOf(searchPrefix) === 0) e.lt = e.lt.slice(searchPrefix.length);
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
  function go(e) {
    close();
    q.blur();
    reveal(e.node);
    var hiddenBy = e.node.closest("[hidden]");
    if (hiddenBy) showAll(hiddenBy);
    var target = e.node.id ? e.node : e.node.closest("[id]");
    if (e.node.id) history.replaceState(null, "", "#" + e.node.id);
    e.node.scrollIntoView({ block: e.kind === "Row" ? "center" : "start" });
    var flash = e.kind === "Section" ? target : e.node;
    flash.classList.remove("flash");
    void flash.offsetWidth;
    flash.classList.add("flash");
  }
  function close() {
    results.hidden = true;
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
      var kind = el("span", "badge " + e.kind.toLowerCase().split(" ")[0], e.kind);
      var wrap = el("span");
      wrap.appendChild(kind);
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
      q.focus();
      q.select();
    }
  });
})();
