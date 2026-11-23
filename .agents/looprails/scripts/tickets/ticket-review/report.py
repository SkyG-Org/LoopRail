#!/usr/bin/env python3
"""Builds the ticket-review report: report.py <workdir>.

Reads items.json, verdicts/*.json, assign/*.json, low.json, groups.json,
proposals/*.md, final-review.json and tickets.json from the work folder and
writes <workdir>/report/review-report.html, one self-contained page whose
Copy JSON button gives the version 2 decision file. Also copies the proposals
to <workdir>/report/proposals/ and writes <workdir>/report/decisions-template.json.
"""
import html
import json
import os
import re
import shutil
import sys
from collections import defaultdict

VERSION = 2
CLEAR_KEYS = ["1", "2", "3", "4a", "4b", "4c", "4d"]
ORDER = CLEAR_KEYS + ["6", "7"]

SET_META = {
    "1": ("Already fixed", "DONE",
          "The code, docs or tests already do what this item asks, so the item can be closed. Each reason cites the code or the closed ticket that shows it."),
    "2": ("Duplicates of another item", "DUPLICATE",
          "The same request is tracked by another item or open ticket. Clearing these is safe only while the named item stays open."),
    "3": ("Obsolete: the thing it talks about is gone", "OBSOLETE",
          "The item describes code, a flag, a file or a design that no longer exists at the reviewed commit."),
    "4a": ("Wave and sequencing notes", "NOTE_ONLY",
           "Planning notes about the order in which waves or tickets land. They carry no work of their own."),
    "4b": ("Triage bookkeeping and restated criteria", "NOTE_ONLY",
           "Items that only restate acceptance criteria or record how a ticket is closed. The real work sits in the other items."),
    "4c": ("Findings the ticket already marked ignored or record-only", "NOTE_ONLY",
           "The ticket itself records these as ignored, by design, or for the record. No action is left."),
    "4d": ("Context observations with no action left", "NOTE_ONLY",
           "Background facts that motivated a request. They add no work once the request is tracked."),
    "6": ("Needs a human call", "UNSURE",
          "The review could not decide from the code and the tickets. Read these before deciding; tick one to prune it."),
    "7": ("Keep: still needed", "KEEP",
          "Still true at the reviewed commit and not covered by another item. Listed for completeness; these go on to the Decide section."),
}

NOTE_SEQ = re.compile(r"wave|sequenc|sequencing|order of|landing|split into|one PR", re.I)
NOTE_BOOK = re.compile(r"bookkeep|acceptance|triage|umbrella|restat|tracker|close(?:s|d)? ticket|closing|close-out|close out|record each", re.I)
NOTE_IGN = re.compile(r"ignor|record[- ]only|record for|for the record|no action|by design|dismiss|deliberately|accepted|low impact|low-impact|no change", re.I)


def note_group(item):
    hay = (item.get("text") or "") + " " + (item.get("reason") or "")
    if NOTE_SEQ.search(hay):
        return "4a"
    if NOTE_BOOK.search(hay):
        return "4b"
    if NOTE_IGN.search(hay):
        return "4c"
    return "4d"


def set_key(verdict):
    return {"DONE": "1", "DUPLICATE": "2", "OBSOLETE": "3", "UNSURE": "6", "KEEP": "7"}.get(verdict)


def read_json(path, default):
    if not os.path.isfile(path):
        return default
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def read_dir(folder):
    out = {}
    if not os.path.isdir(folder):
        return out
    for name in sorted(os.listdir(folder)):
        if name.endswith(".json"):
            out[name[:-5]] = read_json(os.path.join(folder, name), {})
    return out


def ticket_of(iid):
    m = re.match(r"(\d+)-", str(iid))
    return int(m.group(1)) if m else 0


def item_sort(iid):
    m = re.match(r"(\d+)-(\d+)$", str(iid))
    return (int(m.group(1)), int(m.group(2))) if m else (ticket_of(iid), 0)


def esc(s):
    return html.escape("" if s is None else str(s), quote=True)


def load(workdir):
    tickets = read_json(os.path.join(workdir, "tickets.json"), [])
    items = {it["id"]: dict(it) for it in read_json(os.path.join(workdir, "items.json"), [])}
    verdicts = read_dir(os.path.join(workdir, "verdicts"))
    for iid, v in verdicts.items():
        items.setdefault(iid, {"id": iid, "number": ticket_of(iid)})
        items[iid].update({k: v.get(k) for k in ("verdict", "code", "reason", "evidence", "duplicate_of")})
        for k in ("text", "kind", "category", "difficulty", "title"):
            if not items[iid].get(k) and v.get(k):
                items[iid][k] = v[k]
    for iid, a in read_dir(os.path.join(workdir, "assign")).items():
        if iid in items:
            items[iid]["assign"] = {k: a.get(k) for k in ("feature", "component", "confidence")}
    low = read_json(os.path.join(workdir, "low.json"), [])
    low_ids = [x if isinstance(x, str) else x.get("id") for x in low]
    groups = read_json(os.path.join(workdir, "groups.json"), [])
    review = read_json(os.path.join(workdir, "final-review.json"), {})
    repo = commit = ""
    for t in tickets:
        repo = repo or t.get("repo", "")
        commit = commit or t.get("commit", "")
    for it in items.values():
        repo = repo or it.get("repo", "")
        commit = commit or it.get("commit", "")
    repo = review.get("repo") or repo
    commit = review.get("commit") or commit
    titles = {int(t["number"]): t.get("title", "") for t in tickets if "number" in t}
    for it in items.values():
        n = int(it.get("number") or ticket_of(it["id"]))
        it["number"] = n
        if n not in titles and it.get("title"):
            titles[n] = it["title"]
    return tickets, items, low_ids, groups, review, repo, commit, titles


def build_sets(items):
    sets = defaultdict(list)
    for iid, it in items.items():
        v = it.get("verdict")
        if v == "NOTE_ONLY":
            key = note_group(it)
        else:
            key = set_key(v)
        if key is None:
            key = "6"
            it["reason"] = it.get("reason") or "No verdict was recorded for this item."
            it["verdict"] = v or "UNSURE"
        it["set"] = key
        sets[key].append(it)
    for key in sets:
        sets[key].sort(key=lambda i: item_sort(i["id"]))
    return sets


def tickets_of(entry):
    given = entry.get("originalTickets")
    if given:
        return [int(n) for n in given]
    return sorted({ticket_of(i) for i in entry.get("items", [])})


def feature_entry(f):
    return {
        "id": f.get("id", ""),
        "title": f.get("title") or f.get("name") or "",
        "summary": f.get("summary", ""),
        "items": list(f.get("items", [])),
        "originalTickets": tickets_of(f),
        "effort": f.get("effort", ""),
    }


def group_entry(g, groups_by_item):
    proposal = g.get("proposal")
    if not proposal:
        fc = None
        if g.get("feature") and g.get("component"):
            fc = f"{g['feature']}-{g['component']}"
        else:
            for iid in g.get("items", []):
                if iid in groups_by_item:
                    fc = groups_by_item[iid]
                    break
        proposal = f"proposals/{fc}.md" if fc else ""
    return {
        "id": g.get("id", ""),
        "kind": g.get("kind", ""),
        "title": g.get("title") or g.get("name") or "",
        "summary": g.get("summary", ""),
        "items": list(g.get("items", [])),
        "originalTickets": tickets_of(g),
        "proposal": proposal,
    }


def item_map(items):
    """Every item of the work folder, for ticket-apply's closing comments."""
    out = {}
    for iid in sorted(items, key=item_sort):
        it = items[iid]
        out[iid] = {
            "text": it.get("text") or "",
            "verdict": it.get("verdict") or "",
            "duplicate_of": it.get("duplicate_of") or "",
        }
    return out


def decision_file(repo, commit, pruned, kept, features, groups, low_ids, items):
    def with_decision(e):
        out = dict(e)
        out["decision"] = "unset"
        out["note"] = ""
        return out
    return {
        "version": VERSION,
        "repo": repo,
        "commit": commit,
        "originalTickets": "closed either way",
        "pruned": pruned,
        "kept": kept,
        "features": [with_decision(f) for f in features],
        "groups": [with_decision(g) for g in groups],
        "lowConfidence": list(low_ids),
        "items": item_map(items),
    }


# ---------------------------------------------------------------- HTML pieces

def item_line(it):
    kind = it.get("kind")
    prefix = f"<span class=\"kd\">{esc(kind.capitalize())}:</span> " if kind else ""
    tail = " ".join(x for x in (it.get("category"), it.get("difficulty")) if x)
    tail = f" <span class=\"tk\">({esc(tail)})</span>" if tail else ""
    return f"{prefix}{esc(it.get('text', ''))}{tail}"


def prune_item(it, tickable, default_on):
    iid = it["id"]
    if tickable:
        box = f"<input type=\"checkbox\" data-id=\"{esc(iid)}\" data-default=\"{'1' if default_on else '0'}\"{' checked' if default_on else ''}>"
    else:
        box = "<span class=\"nobox\"></span>"
    ev = it.get("evidence")
    ev_html = f"<div class=\"ev\">Evidence: {esc(ev)}</div>" if ev and ev != "none" else ""
    dup = it.get("duplicate_of")
    dup_html = f"<div class=\"ev\">Duplicate of: {esc(dup)}</div>" if dup else ""
    code = f" <span class=\"pill\">{esc(it['code'])}</span>" if it.get("code") else ""
    return (f"<div class=\"item\" data-item=\"{esc(iid)}\"><div class=\"row\">{box}<div class=\"body\">"
            f"<div class=\"meta\"><b>{esc(iid)}</b> <span class=\"tk\">ticket #{it['number']}</span> "
            f"<span class=\"pill {esc(it.get('verdict', ''))}\">{esc(it.get('verdict', ''))}</span>{code}</div>"
            f"<div class=\"text\">{item_line(it)}</div>"
            f"<div class=\"reason\"><b>Why:</b> {esc(it.get('reason', ''))}</div>{ev_html}{dup_html}"
            f"</div></div></div>")


def prune_set(key, its, titles):
    title, verdict, why = SET_META[key]
    tickable = key != "7"
    default_on = key in CLEAR_KEYS
    n = len(its)
    count = (f" <span class=\"tick\" data-set-count=\"{key}\">0 of {n} ticked</span>" if tickable else "")
    buttons = ""
    if tickable and n:
        buttons = (f"<div class=\"bar\"><button type=\"button\" class=\"btn\" data-all=\"{key}\" data-on=\"1\">Tick all</button>"
                   f"<button type=\"button\" class=\"btn\" data-all=\"{key}\" data-on=\"0\">Untick all</button>"
                   f"<button type=\"button\" class=\"btn\" data-reset=\"{key}\">Reset to default</button></div>")
    body = []
    per_ticket = defaultdict(list)
    for it in its:
        per_ticket[it["number"]].append(it)
    for t in sorted(per_ticket):
        body.append(f"<div class=\"tgroup\">#{t} {esc(titles.get(t, ''))} <span class=\"pill\">{len(per_ticket[t])}</span></div>")
        body.extend(prune_item(it, tickable, default_on) for it in per_ticket[t])
    if not its:
        body.append("<p class=\"why\">No items in this set.</p>")
    is_open = " open" if (n and key != "7") else ""
    return (f"<details class=\"set\" data-set=\"{key}\"{is_open}><summary><span class=\"stitle\">{esc(title)}</span> "
            f"<span class=\"pill {esc(verdict)}\">{esc(verdict)}</span> <span class=\"pill\">{n}</span>{count}</summary>"
            f"<p class=\"why\">{esc(why)}</p>{buttons}{''.join(body)}</details>")


def card(entry, is_feature, items, titles, workdir):
    cid = entry["id"]
    its = [items.get(i, {"id": i, "number": ticket_of(i), "text": ""}) for i in entry["items"]]
    tick_list = ", ".join(f"#{n}" for n in entry["originalTickets"])
    meta = [f"<b>Tickets:</b> {esc(tick_list) or 'none'}"]
    kind_html = ""
    if is_feature:
        if entry.get("effort"):
            meta.append(f"<b>Effort:</b> <span class=\"eff eff-{esc(entry['effort'])}\">{esc(entry['effort'])}</span>")
    else:
        if entry.get("kind"):
            kind_html = f"<span class=\"kind kind-{esc(entry['kind'])}\">{esc(entry['kind'])}</span>"
        if entry.get("proposal"):
            if os.path.isfile(os.path.join(workdir, entry["proposal"])):
                meta.append(f"<b>Proposal:</b> <a href=\"{esc(entry['proposal'])}\">{esc(entry['proposal'])}</a>")
            else:
                meta.append(f"<b>Proposal:</b> {esc(entry['proposal'])} (file missing)")
    meta.append(f"<b>Items:</b> {len(its)}")
    lis = "".join(
        f"<li><b>{esc(it['id'])}</b> <span class=\"tk\">(ticket #{it.get('number', ticket_of(it['id']))})</span> {item_line(it)}</li>"
        for it in its)
    search_parts = [cid, entry["title"], entry["summary"], tick_list,
                    " ".join(entry["items"]), " ".join(it.get("text", "") for it in its),
                    " ".join(titles.get(it.get("number", 0), "") for it in its)]
    search = esc(" ".join(search_parts).lower())
    name = f"d-{cid}"
    radios = "".join(
        f"<label class=\"opt opt-{v}\" title=\"{esc(t)}\"><input type=\"radio\" name=\"{esc(name)}\" value=\"{v}\"{' checked' if v == 'unset' else ''}> {label}</label>"
        for v, label, t in (
            ("unset", "not decided", "not decided yet"),
            ("reject", "reject", "do nothing with these items; cross them out. The original tickets are closed."),
            ("fix", "fix", "file one ticket with the proposal to fix these items. The original tickets are closed."),
            ("other", "other", "say what to do instead in the note; it is posted on the original tickets, which are closed."),
        ))
    return (f"<section class=\"card\" id=\"{esc(cid)}\" data-card=\"{esc(cid)}\" data-search=\"{search}\">"
            f"<header class=\"ch\"><span class=\"code\">{esc(cid)}</span><h3>{esc(entry['title'])}</h3>{kind_html}</header>"
            f"<p class=\"summary\">{esc(entry['summary'])}</p>"
            f"<p class=\"meta\">{' &middot; '.join(meta)}</p>"
            f"<details class=\"items\"><summary>Items ({len(its)})</summary><ul>{lis}</ul></details>"
            f"<div class=\"decide\"><div class=\"opts\">{radios}</div>"
            f"<textarea class=\"note\" rows=\"2\" placeholder=\"Note (what to do for other, or anything to record)\"></textarea>"
            f"<p class=\"closed\">Either way the original tickets are closed.</p></div></section>")


CSS = """
:root{--fg:#1d1f23;--muted:#5b6170;--line:#dfe3ea;--bg:#f5f7fa;--card:#fff;--accent:#2457c5;--ok:#1f7a4d}
*{box-sizing:border-box}
body{margin:0;font:14px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;color:var(--fg);background:var(--bg)}
#bar{position:sticky;top:0;z-index:10;background:#fff;border-bottom:1px solid var(--line);padding:10px 20px;display:flex;flex-wrap:wrap;gap:12px;align-items:center}
#bar b{font-size:15px;white-space:nowrap}
#prog{flex:0 0 140px;height:8px;background:var(--line);border-radius:4px;overflow:hidden}
#prog i{display:block;height:100%;width:0;background:var(--accent)}
#bar select,#bar input{font:inherit;padding:5px 8px;border:1px solid var(--line);border-radius:6px}
#q{flex:1;min-width:160px}
#bar a{color:var(--accent)}
#bar .pr{color:var(--muted);white-space:nowrap}
main{max-width:1000px;margin:0 auto;padding:16px 20px 80px}
h1{font-size:22px;margin:10px 0 4px}
h1 small,h2 small{color:var(--muted);font-weight:normal;font-size:14px}
h2{font-size:19px;margin:28px 0 6px}
h3{margin:0;font-size:17px}
.sub{color:var(--muted);margin:0 0 10px}
.kpis{display:grid;grid-template-columns:repeat(5,minmax(110px,1fr));gap:10px;margin:10px 0 16px}
.kpi{background:#fff;border:1px solid var(--line);border-radius:8px;padding:8px 12px}
.kpi b{display:block;font-size:22px;font-variant-numeric:tabular-nums}
.kpi span{color:var(--muted);font-size:12.5px}
.legend{margin:10px 0;padding:10px 14px;background:#f4f6fa;border-radius:6px}
.why{color:var(--muted);margin:4px 0 10px;max-width:780px}
.bar{display:flex;gap:8px;align-items:center;flex-wrap:wrap;margin:6px 0 10px}
.btn{background:#fff;border:1px solid #cdd4e0;border-radius:6px;padding:4px 10px;cursor:pointer;font:inherit}
.btn:hover{border-color:#9aa6bd}
.pill{display:inline-block;font-size:11.5px;padding:0 8px;border-radius:999px;border:1px solid var(--line);background:#fff;color:var(--muted);vertical-align:middle}
.pill.DONE{color:var(--ok);border-color:#b8e0cb;background:#f1faf5}
.pill.DUPLICATE,.pill.OBSOLETE{color:#7a4f00;border-color:#ecd9a8;background:#fdf8ec}
.pill.NOTE_ONLY{color:#3b4a63;border-color:#c9d3e6;background:#f4f7fc}
.pill.UNSURE{color:#8a2b2b;border-color:#e7b8b8;background:#fdf1f1}
.pill.KEEP{color:#4b5563}
details.set{background:#fff;border:1px solid var(--line);border-radius:8px;padding:8px 14px;margin:10px 0}
details.set>summary{cursor:pointer;font-weight:600;font-size:15px;list-style-position:inside}
details.set>summary .tick{font-weight:normal;color:var(--muted);font-size:13px;margin-left:6px}
.tgroup{margin:14px 0 2px;font-weight:600}
.item{border:1px solid var(--line);border-radius:8px;padding:8px 12px;margin:6px 0;background:#fff}
.item.on{background:#fbfbfc}
.item .row{display:flex;gap:10px;align-items:flex-start}
.item input[type=checkbox]{margin-top:4px;width:16px;height:16px;flex:0 0 auto}
.item .nobox{width:16px;flex:0 0 auto}
.item .body{flex:1;min-width:0}
.item .meta{color:var(--muted);font-size:12.5px;margin-bottom:2px}
.item .text{margin-bottom:3px}
.item .reason{font-size:13px;color:#33405a}
.item .ev{font-size:12px;color:var(--muted);margin-top:2px;word-break:break-word}
.kd{color:var(--muted)}
.tk{color:var(--muted)}
.card{background:var(--card);border:1px solid var(--line);border-left:5px solid var(--line);border-radius:8px;padding:12px 16px;margin-bottom:14px}
.card[data-d=fix]{border-left-color:#2e8b57}.card[data-d=reject]{border-left-color:#c0392b}
.card[data-d=other]{border-left-color:#d68910}
.card[data-d=reject] h3{text-decoration:line-through;color:var(--muted)}
.ch{display:flex;gap:10px;align-items:baseline;flex-wrap:wrap}
.code{font:600 12px ui-monospace,Menlo,monospace;color:var(--accent);background:#eaf0fc;padding:2px 8px;border-radius:4px;white-space:nowrap}
.kind{font-size:12px;padding:1px 8px;border-radius:10px;background:#f2f4f7;color:var(--muted);white-space:nowrap}
.kind-new{background:#e6f4ea;color:#1e6b3a}.kind-test{background:#eaf0fc;color:#2457c5}.kind-nice-to-have{background:#fdf1e0;color:#8a5a00}
.summary{margin:6px 0}
.meta{margin:4px 0;color:var(--muted);font-size:13px}
.meta a{color:var(--accent)}
.eff{padding:0 6px;border-radius:4px;background:#f2f4f7}.eff-hard{background:#fbe9e7;color:#a33}.eff-medium{background:#fdf1e0;color:#8a5a00}.eff-easy{background:#e6f4ea;color:#1e6b3a}
.items summary{cursor:pointer;font-size:13.5px;color:var(--muted)}
.items ul{margin:6px 0;padding-left:20px;font-size:13px}
.items li{margin:3px 0}
.items b,#low b,.item .meta b{font:600 12px ui-monospace,Menlo,monospace}
.decide{margin:10px 0 0}
.opts{display:flex;flex-wrap:wrap;gap:6px;margin-bottom:6px}
.opt{border:1px solid var(--line);border-radius:6px;padding:3px 9px;cursor:pointer}
.opt:has(input:checked){background:#eaf0fc;border-color:var(--accent)}
.note{width:100%;font:inherit;padding:6px 8px;border:1px solid var(--line);border-radius:6px;resize:vertical}
.closed{margin:4px 0 0;font-size:12px;color:var(--muted)}
#low ul{padding-left:20px;font-size:13px}
#low li{margin:3px 0}
.hidden{display:none}
#export textarea{width:100%;height:320px;font:12px ui-monospace,Menlo,monospace;border:1px solid var(--line);border-radius:6px;padding:8px}
#export button{font:inherit;padding:6px 14px;margin-right:8px}
#none{color:var(--muted)}
@media (max-width:800px){.kpis{grid-template-columns:repeat(2,1fr)}}
"""

JS = r"""
(function () {
var DATA = __DATA__;
var KEY = "ticket-review:" + DATA.repo + "@" + DATA.commit;
var DECS = ["unset", "reject", "fix", "other"];
var ALL = DATA.features.concat(DATA.groups);
var state = {prune: {}, decisions: {}};
try {
  var saved = JSON.parse(localStorage.getItem(KEY) || "{}") || {};
  if (saved && typeof saved === "object") {
    state.prune = saved.prune && typeof saved.prune === "object" ? saved.prune : {};
    state.decisions = saved.decisions && typeof saved.decisions === "object" ? saved.decisions : {};
  }
} catch (e) {}
function save() { try { localStorage.setItem(KEY, JSON.stringify(state)); } catch (e) {} }
function $(id) { return document.getElementById(id); }
function all(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }

// Prune: checkbox state, defaults from the page, overrides from localStorage.
var boxes = all('input[type=checkbox][data-id]');
boxes.forEach(function (b) {
  var v = state.prune[b.dataset.id];
  if (typeof v === "boolean") b.checked = v;
  b.addEventListener("change", function () {
    state.prune[b.dataset.id] = b.checked; save(); render();
  });
});
all("[data-all]").forEach(function (btn) {
  btn.addEventListener("click", function () {
    var on = btn.dataset.on === "1";
    all('input[type=checkbox][data-id]', btn.closest("details")).forEach(function (b) {
      b.checked = on; state.prune[b.dataset.id] = on;
    });
    save(); render();
  });
});
all("[data-reset]").forEach(function (btn) {
  btn.addEventListener("click", function () {
    all('input[type=checkbox][data-id]', btn.closest("details")).forEach(function (b) {
      b.checked = b.dataset.default === "1"; delete state.prune[b.dataset.id];
    });
    save(); render();
  });
});

// Decide: one card per feature and group.
var cards = all(".card");
function get(id) {
  var s = state.decisions[id] || {};
  return {decision: DECS.indexOf(s.decision) >= 0 ? s.decision : "unset", note: typeof s.note === "string" ? s.note : ""};
}
cards.forEach(function (c) {
  var id = c.dataset.card, s = get(id);
  c.dataset.d = s.decision;
  var r = c.querySelector('input[value="' + s.decision + '"]'); if (r) r.checked = true;
  var note = c.querySelector(".note"); note.value = s.note;
  all('input[type=radio]', c).forEach(function (inp) {
    inp.addEventListener("change", function () {
      state.decisions[id] = {decision: inp.value, note: note.value};
      c.dataset.d = inp.value; save(); render();
    });
  });
  note.addEventListener("input", function () {
    state.decisions[id] = {decision: get(id).decision, note: note.value}; save(); render();
  });
});

function entry(m) {
  var out = {}, s = get(m.id);
  Object.keys(m).forEach(function (k) { out[k] = m[k]; });
  out.decision = s.decision; out.note = s.note;
  return out;
}
function decisions() {
  var pruned = [], kept = [];
  DATA.sets.forEach(function (set) {
    set.items.forEach(function (id) {
      var v = state.prune[id];
      var on = typeof v === "boolean" ? v : set.defaultOn;
      if (!set.tickable) return;
      if (on) pruned.push(id); else if (set.defaultOn) kept.push(id);
    });
  });
  return {
    version: DATA.version, repo: DATA.repo, commit: DATA.commit,
    originalTickets: "closed either way",
    pruned: pruned, kept: kept,
    features: DATA.features.map(entry), groups: DATA.groups.map(entry),
    lowConfidence: DATA.lowConfidence,
    items: DATA.items
  };
}
function render() {
  var done = 0;
  ALL.forEach(function (m) { if (get(m.id).decision !== "unset") done++; });
  var d = decisions();
  $("json").value = JSON.stringify(d, null, 2);
  $("done").textContent = done;
  $("prog").firstElementChild.style.width = (ALL.length ? 100 * done / ALL.length : 0) + "%";
  $("pruned-n").textContent = d.pruned.length;
  $("kept-n").textContent = d.kept.length;
  DATA.sets.forEach(function (set) {
    var el = document.querySelector('[data-set-count="' + set.key + '"]');
    if (!el) return;
    var n = 0;
    set.items.forEach(function (id) {
      var v = state.prune[id];
      if (typeof v === "boolean" ? v : set.defaultOn) n++;
    });
    el.textContent = n + " of " + set.items.length + " ticked";
  });
  boxes.forEach(function (b) { b.closest(".item").classList.toggle("on", b.checked); });
  applyFilter();
}
function applyFilter() {
  var f = $("filter").value;
  var q = $("q").value.trim().toLowerCase();
  var shown = 0;
  cards.forEach(function (c) {
    var d = get(c.dataset.card).decision;
    var hit = (f === "all" || f === d) && (!q || c.dataset.search.indexOf(q) >= 0);
    c.classList.toggle("hidden", !hit);
    if (hit) shown++;
  });
  $("none").classList.toggle("hidden", shown > 0 || !cards.length);
}
$("filter").addEventListener("change", applyFilter);
$("q").addEventListener("input", applyFilter);
$("copy").addEventListener("click", function () {
  var ta = $("json"), msg = $("copied");
  function fallback() {
    ta.focus(); ta.select();
    var ok = false; try { ok = document.execCommand("copy"); } catch (e) {}
    msg.textContent = ok ? " Copied." : " Selected, press Ctrl+C to copy.";
  }
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(ta.value).then(function () { msg.textContent = " Copied."; }, fallback);
  } else { fallback(); }
});
$("clear").addEventListener("click", function () {
  if (!window.confirm("Forget every tick and decision saved in this browser for this report?")) return;
  state = {prune: {}, decisions: {}}; save();
  boxes.forEach(function (b) { b.checked = b.dataset.default === "1"; });
  cards.forEach(function (c) {
    c.dataset.d = "unset";
    var r = c.querySelector('input[value="unset"]'); if (r) r.checked = true;
    c.querySelector(".note").value = "";
  });
  render();
});
render();
})();
"""


def page(repo, commit, counts, sets, features, groups, low_ids, items, titles, workdir, blob):
    short = commit[:7]
    title = f"Ticket review: {repo} @ {short}"
    prune_html = "".join(prune_set(k, sets.get(k, []), titles) for k in ORDER)
    feature_cards = "".join(card(f, True, items, titles, workdir) for f in features)
    group_cards = "".join(card(g, False, items, titles, workdir) for g in groups)
    low_lis = []
    for iid in low_ids:
        it = items.get(iid, {"id": iid, "number": ticket_of(iid), "text": ""})
        low_lis.append(f"<li><b>{esc(iid)}</b> <span class=\"tk\">(ticket #{it.get('number', ticket_of(iid))})</span> {item_line(it)}</li>")
    low_html = f"<ul>{''.join(low_lis)}</ul>" if low_lis else "<p class=\"why\">None.</p>"
    n_cards = len(features) + len(groups)
    return f"""<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{esc(title)}</title>
<style>{CSS}</style></head><body>
<div id="bar">
<b><span id="done">0</span> of {n_cards} decided</b><div id="prog"><i></i></div>
<label>Show <select id="filter"><option value="all">all</option><option value="unset">not decided</option><option value="reject">reject</option><option value="fix">fix</option><option value="other">other</option></select></label>
<input id="q" type="search" placeholder="Search the Decide cards: id, title, ticket, item">
<span class="pr"><span id="pruned-n">0</span> pruned, <span id="kept-n">0</span> kept</span>
<a href="#export">Decisions JSON</a>
</div>
<main>
<h1>{esc(title)}</h1>
<p class="sub">Repo <code>{esc(repo)}</code>, judged against commit <code>{esc(commit)}</code>. Ticks and decisions are saved in this browser; copy the JSON at the end when you are done.</p>
<div class="kpis">
<div class="kpi"><b>{counts['tickets']}</b><span>tickets</span></div>
<div class="kpi"><b>{counts['items']}</b><span>items</span></div>
<div class="kpi"><b>{counts['prune']}</b><span>to prune by default</span></div>
<div class="kpi"><b>{counts['decide']}</b><span>items to decide, in {n_cards} cards</span></div>
<div class="kpi"><b>{counts['low']}</b><span>low confidence</span></div>
</div>

<h2 id="prune">Prune <small>items the review found done, duplicate, obsolete or note-only</small></h2>
<p class="legend"><b>Ticked = pruned.</b> The original ticket is closed and the closing comment says why. <b>Unticked</b> in a default-ticked set = kept: the item stays open with no new ticket. Items in "Needs a human call" start unticked; tick one to prune it. "Keep" items are listed for completeness and go on to the Decide section.</p>
{prune_html}

<h2 id="decide">Decide <small>one card per new feature and per topic group</small></h2>
<p class="legend"><b>Each card has three choices, and the original tickets are closed either way.</b><br><b>reject</b>: do nothing with these items; cross them out.<br><b>fix</b>: file one ticket with the proposal to fix these items.<br><b>other</b>: say what to do in the note; it is posted on the original tickets.</p>
<h2 id="features" style="font-size:17px">New features ({len(features)})</h2>
{feature_cards or '<p class="why">No new features proposed.</p>'}
<h2 id="groups" style="font-size:17px">Groups ({len(groups)}) <small>fixes and tests of existing behaviour, by topic</small></h2>
{group_cards or '<p class="why">No groups proposed.</p>'}
<p id="none" class="hidden">No card matches the filter.</p>

<h2 id="low">Low confidence, not proposed <small>the assignment to a feature and component had low confidence, so these got no proposal; they are closed without a ticket</small></h2>
<section id="low-list">{low_html}</section>

<section id="export"><h2>Decisions JSON</h2>
<p><button type="button" id="copy">Copy JSON</button><button type="button" id="clear" class="btn">Forget saved choices</button><span id="copied"></span></p>
<textarea id="json" readonly></textarea>
</section>
</main>
<script>{JS.replace("__DATA__", blob)}</script>
</body></html>
"""


def main():
    if len(sys.argv) != 2:
        print("usage: report.py <workdir>", file=sys.stderr)
        return 2
    workdir = os.path.abspath(sys.argv[1])
    tickets, items, low_ids, groups_raw, review, repo, commit, titles = load(workdir)
    sets = build_sets(items)

    groups_by_item = {}
    for g in groups_raw:
        fc = g.get("group") or f"{g.get('feature')}-{g.get('component')}"
        for iid in g.get("items", []):
            groups_by_item[iid] = fc
    features = [feature_entry(f) for f in (review.get("features") or review.get("newFeatures") or [])]
    groups = [group_entry(g, groups_by_item) for g in (review.get("groups") or [])]
    if review.get("lowConfidence") is not None:
        low_ids = [str(x) for x in review["lowConfidence"]]
    low_ids = [i for i in low_ids if i]

    report_dir = os.path.join(workdir, "report")
    os.makedirs(os.path.join(report_dir, "proposals"), exist_ok=True)
    src = os.path.join(workdir, "proposals")
    if os.path.isdir(src):
        for name in sorted(os.listdir(src)):
            if name.endswith(".md"):
                shutil.copyfile(os.path.join(src, name), os.path.join(report_dir, "proposals", name))

    default_pruned = [it["id"] for k in CLEAR_KEYS for it in sets.get(k, [])]
    decide_ids = {i for e in features + groups for i in e["items"]}
    counts = {
        "tickets": len(tickets) or len({it["number"] for it in items.values()}),
        "items": len(items),
        "prune": len(default_pruned),
        "decide": len(decide_ids),
        "low": len(low_ids),
    }
    set_data = [{"key": k, "tickable": k != "7", "defaultOn": k in CLEAR_KEYS,
                 "items": [it["id"] for it in sets.get(k, [])]} for k in ORDER]
    data = {
        "version": VERSION, "repo": repo, "commit": commit,
        "sets": set_data, "features": features, "groups": groups, "lowConfidence": low_ids,
        "items": item_map(items),
    }
    blob = json.dumps(data, ensure_ascii=False).replace("</", "<\\/")

    html_path = os.path.join(report_dir, "review-report.html")
    with open(html_path, "w", encoding="utf-8") as f:
        f.write(page(repo, commit, counts, sets, features, groups, low_ids, items, titles, report_dir, blob))
    template = decision_file(repo, commit, default_pruned, [], features, groups, low_ids, items)
    with open(os.path.join(report_dir, "decisions-template.json"), "w", encoding="utf-8") as f:
        json.dump(template, f, indent=2, ensure_ascii=False)
        f.write("\n")

    print(html_path)
    out = os.environ.get("LOOPRAIL_OUTPUTS")
    if out:
        with open(out, "w", encoding="utf-8") as f:
            json.dump({"report": html_path}, f)
            f.write("\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
