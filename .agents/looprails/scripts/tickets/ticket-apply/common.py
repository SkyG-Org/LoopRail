#!/usr/bin/env python3
"""Shared helpers for the ticket-apply scripts: the decision file, the work
folder's record files, the ticket bodies and closing comments, and a thin `gh`
wrapper with a fake mode (`--fake <dir>` or TICKET_APPLY_FAKE) that reads and
writes `<dir>/issues.json` instead of GitHub."""
import fcntl
import json
import os
import re
import subprocess
import sys
import time

DECISIONS = ["reject", "fix", "other", "unset"]
VERDICT_TEXT = {
    "DONE": "already done on main",
    "DUPLICATE": "duplicate",
    "OBSOLETE": "obsolete",
    "NOTE_ONLY": "a note only, nothing to do",
}
TEXT_WIDTH = 110


class Problem(Exception):
    """A problem the script reports and exits 1 on."""


# ---------------------------------------------------------------- outputs


def write_outputs(values):
    """Writes the step's outputs as one JSON object to $LOOPRAIL_OUTPUTS."""
    path = os.environ.get("LOOPRAIL_OUTPUTS")
    if not path:
        return
    with open(path, "w", encoding="utf-8") as f:
        json.dump(values, f)
        f.write("\n")


def run_dir():
    base = os.environ.get("LOOPRAIL_CURRENT_RUN_DIR")
    if not base:
        raise Problem("LOOPRAIL_CURRENT_RUN_DIR is not set; run this under looprail")
    return base


def fake_dir(argv_value):
    return argv_value or os.environ.get("TICKET_APPLY_FAKE") or None


def read_json(path, default=None):
    if not os.path.exists(path):
        if default is not None:
            return default
        raise Problem(f"{path} is missing")
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def write_json(path, data):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    tmp = path + ".tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(data, f, indent=2, ensure_ascii=False)
        f.write("\n")
    os.replace(tmp, path)


def append_record(path, record):
    """Appends one JSON line; O_APPEND keeps parallel items from interleaving."""
    os.makedirs(os.path.dirname(path), exist_ok=True)
    line = json.dumps(record, ensure_ascii=False) + "\n"
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o644)
    try:
        os.write(fd, line.encode("utf-8"))
    finally:
        os.close(fd)


def read_records(path, key):
    """Reads a JSON-lines record file into {key: merged record}; a later line
    for the same key updates the earlier one."""
    out = {}
    if not os.path.exists(path):
        return out
    with open(path, encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            rec = json.loads(line)
            out.setdefault(rec[key], {}).update(rec)
    return out


class Lock:
    """A file lock around the project lookup, so parallel items create it once."""

    def __init__(self, path):
        self.path = path
        self.fd = None

    def __enter__(self):
        os.makedirs(os.path.dirname(self.path), exist_ok=True)
        self.fd = os.open(self.path, os.O_RDWR | os.O_CREAT, 0o644)
        fcntl.flock(self.fd, fcntl.LOCK_EX)
        return self

    def __exit__(self, *exc):
        fcntl.flock(self.fd, fcntl.LOCK_UN)
        os.close(self.fd)


# ---------------------------------------------------------- decision file


def load_decisions(arg):
    """The decision file: a path, or the JSON itself when it starts with `{`."""
    text = arg.strip()
    if text.startswith("{"):
        source = "<inline>"
    else:
        source = arg
        if not os.path.exists(arg):
            raise Problem(f"decision file {arg} does not exist")
        with open(arg, encoding="utf-8") as f:
            text = f.read()
    try:
        data = json.loads(text)
    except json.JSONDecodeError as e:
        raise Problem(f"decision file {source} is not JSON: {e}")
    if not isinstance(data, dict):
        raise Problem(f"decision file {source} must hold one JSON object")
    return data, source


ITEM_RE = re.compile(r"^(\d+)-(\d+)$")


def item_ticket(item_id):
    m = ITEM_RE.match(item_id)
    if not m:
        raise Problem(f"item id {item_id!r} is not <ticket>-<k>")
    return int(m.group(1))


def item_k(item_id):
    return int(ITEM_RE.match(item_id).group(2))


def item_details(dec):
    """The optional per-item details (text, verdict, duplicate_of, ...) the
    decision file may carry under `items`, as a dict or a list; empty without."""
    raw = dec.get("items") or {}
    if isinstance(raw, list):
        return {r["id"]: r for r in raw if isinstance(r, dict) and "id" in r}
    if isinstance(raw, dict):
        return raw
    return {}


def entries(dec):
    """Every feature and group, with its kind, in file order."""
    out = []
    for f in dec.get("features") or []:
        out.append(("feature", f))
    for g in dec.get("groups") or []:
        out.append(("group", g))
    return out


def entry_tickets(entry):
    nums = set(int(n) for n in entry.get("originalTickets") or [])
    for item in entry.get("items") or []:
        nums.add(item_ticket(item))
    return sorted(nums)


def item_destinations(dec):
    """{item id: (where, entry or None)} for every item in the decision file."""
    dest = {}
    for item in dec.get("pruned") or []:
        dest[item] = ("pruned", None)
    for item in dec.get("kept") or []:
        dest[item] = ("kept", None)
    for item in dec.get("lowConfidence") or []:
        dest[item] = ("low", None)
    for kind, entry in entries(dec):
        for item in entry.get("items") or []:
            dest[item] = (kind, entry)
    return dest


def originals(dec):
    """Every original ticket that has at least one item, sorted."""
    nums = set()
    for item in item_destinations(dec):
        nums.add(item_ticket(item))
    for _, entry in entries(dec):
        nums.update(entry_tickets(entry))
    return sorted(nums)


def marker(repo, key):
    return f"<!-- ticket-apply: {repo} {key} -->"


def marker_prefix(repo):
    return f"<!-- ticket-apply: {repo} "


def find_marker(repo, body):
    """The key of the marker in a body, or None."""
    m = re.search(r"<!-- ticket-apply: " + re.escape(repo) + r" ([A-Za-z]+-\d+) -->", body or "")
    return m.group(1) if m else None


def close_marker(repo):
    """The hidden last line of a closing comment, so a later run finds it."""
    return f"<!-- ticket-apply: {repo} close -->"


def note_marker(repo, key):
    """The hidden last line of a note comment for one feature or group."""
    return f"<!-- ticket-apply: {repo} note {key} -->"


def has_comment(issue, marker_line):
    return any(marker_line in (c or "") for c in issue.get("comments") or [])


# -------------------------------------------------------------- the text


def clean(text):
    return (text or "").replace("@", "").replace("~", "").replace("\n", " ").strip()


def short(text, width=TEXT_WIDTH):
    text = clean(text)
    if len(text) > width:
        return text[:width].rstrip() + "..."
    return text


def ticket_title(kind, entry):
    title = (entry.get("title") or entry["id"]).strip()
    return title if kind == "feature" else f"Fix: {title}"


def ticket_body(repo, kind, entry, details, proposal_text=None):
    """The body of a new ticket, after roadmap-issues/NF-*.md and
    fix-tickets/G-*.md, with the marker as its last line."""
    items = sorted(entry.get("items") or [], key=lambda i: (item_ticket(i), item_k(i)))
    tickets = ", ".join(f"#{n}" for n in entry_tickets(entry))
    lines = []
    summary = (entry.get("summary") or "").strip()
    if kind == "feature":
        if summary:
            lines += [summary, ""]
        lines.append(f"**Came from:** {tickets} (their original items are closed either way once this is decided)")
        if entry.get("effort"):
            lines.append(f"**Effort:** {entry['effort']}")
        lines.append(f"**Covers these review items:** {', '.join(items)}")
    else:
        lines.append(f"Fix for: {(entry.get('title') or entry['id']).strip()}" + (f" ({entry['kind']} group)." if entry.get("kind") else "."))
        lines.append("")
        if summary:
            lines += [summary, ""]
        if proposal_text:
            lines.append("**Proposal:** inlined below. The sections for the items describe the fix.")
        elif entry.get("proposal"):
            lines.append(f"**Proposal:** `{entry['proposal']}` in the review run's work folder. Its sections for the items describe the fix.")
        lines.append("")
        lines.append(f"**Items covered:** {', '.join(items)}")
        lines.append("")
        lines.append(f"**Original tickets (closed, point here):** {tickets}")
    if any(i in details and details[i].get("text") for i in items):
        lines.append("")
        lines.append("Items:")
        for i in items:
            text = details.get(i, {}).get("text")
            if text:
                lines.append(f"- {i}: {clean(text)}")
    lines.append("")
    if kind == "feature":
        lines.append(f"Created from the {repo} ticket review. Decision on whether to build it is pending.")
    else:
        lines.append(f"Created from the {repo} ticket review decision (fix: one ticket per group).")
    if proposal_text:
        lines += ["", "## Proposal", "", proposal_text.strip()]
    lines += ["", marker(repo, entry["id"])]
    return "\n".join(lines) + "\n"


def other_comment(repo, kind, entry):
    items = ", ".join(sorted(entry.get("items") or [], key=lambda i: (item_ticket(i), item_k(i))))
    what = "feature" if kind == "feature" else "group"
    return (
        f"From the {repo} ticket review, on {what} {entry['id']} ({(entry.get('title') or '').strip()}), "
        f"covering items {items}. No new ticket is filed; the decision is:\n\n{(entry.get('note') or '').strip()}\n"
        f"\n{note_marker(repo, entry['id'])}\n"
    )


def item_line(item, where, entry, details, resolve):
    """One `- <id>: <text> - <where it went>` line of a closing comment.
    `resolve(key)` gives the new ticket's number, or None when not yet made."""
    d = details.get(item, {})
    text = short(d.get("text", ""))
    head = f"- {item}: {text} -" if text else f"- {item} -"
    if where in ("feature", "group"):
        decision = entry.get("decision", "unset")
        key = entry["id"]
        if decision == "fix":
            number = resolve(key)
            noun = "feature" if where == "feature" else "fix"
            tail = f"{noun} filed in #{number}" if number else f"{noun} to be filed as {key}"
        elif decision == "reject":
            tail = "rejected, not doing it"
        elif decision == "other":
            tail = f"no new ticket; see the note posted above ({key})"
        else:
            tail = f"left undecided in the review ({key}), no action"
    elif where == "pruned":
        verdict = (d.get("verdict") or "").upper()
        if verdict == "DUPLICATE" and d.get("duplicate_of"):
            tail = f"duplicate of {d['duplicate_of']}"
        elif verdict in VERDICT_TEXT:
            tail = VERDICT_TEXT[verdict]
        else:
            tail = "pruned in the review: already done, a duplicate, obsolete or a note only"
    elif where == "kept":
        tail = "still open, not moved to a new ticket"
    else:
        tail = "closed without a new ticket (low confidence in the review)"
    return f"{head} {tail}"


def closing_comment(repo, dec, number, resolve):
    """The closing comment of one original ticket, after close-comments/<N>.md."""
    details = item_details(dec)
    dest = item_destinations(dec)
    items = sorted((i for i in dest if item_ticket(i) == number), key=item_k)
    new = []
    for i in items:
        where, entry = dest[i]
        if where in ("feature", "group") and entry.get("decision") == "fix":
            n = resolve(entry["id"])
            if n and n not in new:
                new.append(n)
    moved = f" ({', '.join(f'#{n}' for n in new)})" if new else ""
    head = (
        f"Closing this ticket as part of the {repo} ticket review. Its remaining items were decided one by one; "
        f"where work continues it moved to a new, more targeted ticket{moved}. Nothing is lost: each item below says where it went."
    )
    lines = [head, ""]
    for i in items:
        where, entry = dest[i]
        lines.append(item_line(i, where, entry, details, resolve))
    lines += ["", close_marker(repo)]
    return "\n".join(lines) + "\n"


# ------------------------------------------------------------------ gh


def _labels(raw):
    out = []
    for l in raw or []:
        out.append(l["name"] if isinstance(l, dict) else str(l))
    return out


class Gh:
    """Calls `gh` for one repo, or a fake that keeps `<dir>/issues.json`,
    `<dir>/projects.json` and `<dir>/discussion.json`."""

    FIELDS = "number,title,state,labels,url,body"
    VIEW_FIELDS = FIELDS + ",comments"

    def __init__(self, repo, fake=None):
        if "/" not in repo:
            raise Problem(f"repo {repo!r} is not owner/name")
        self.repo = repo
        self.owner = repo.split("/")[0]
        self.fake = fake
        if fake and not os.path.isdir(fake):
            raise Problem(f"fake dir {fake} does not exist")

    # ---- plumbing

    def run(self, args, check=True, input_text=None):
        proc = subprocess.run(
            ["gh"] + args, capture_output=True, text=True, input=input_text,
        )
        if check and proc.returncode != 0:
            raise Problem(f"gh {' '.join(args[:3])}... failed: {proc.stderr.strip() or proc.stdout.strip()}")
        return proc

    def _issue(self, raw):
        return {
            "number": int(raw["number"]),
            "title": raw.get("title", ""),
            "state": (raw.get("state") or "OPEN").upper(),
            "labels": _labels(raw.get("labels")),
            "url": raw.get("url") or f"https://github.com/{self.repo}/issues/{raw['number']}",
            "body": raw.get("body") or "",
            "comments": [c.get("body", "") if isinstance(c, dict) else str(c) for c in raw.get("comments") or []],
        }

    def _fake_path(self, name):
        return os.path.join(self.fake, name)

    def _fake_issues(self):
        return read_json(self._fake_path("issues.json"), default=[])

    def _fake_save(self, issues):
        write_json(self._fake_path("issues.json"), issues)

    def _fake_lock(self):
        return Lock(self._fake_path(".lock"))

    def _fake_find(self, issues, number):
        for raw in issues:
            if int(raw["number"]) == int(number):
                return raw
        return None

    # ---- reads

    def login(self):
        if self.fake:
            return "fake-user"
        proc = self.run(["api", "user", "--jq", ".login"], check=False)
        return proc.stdout.strip() if proc.returncode == 0 else "unknown (gh api user failed)"

    def view(self, number):
        """The issue, or None when the repo has no such issue."""
        if self.fake:
            raw = self._fake_find(self._fake_issues(), number)
            return self._issue(raw) if raw else None
        proc = self.run(["issue", "view", str(number), "--repo", self.repo, "--json", self.VIEW_FIELDS], check=False)
        if proc.returncode != 0:
            err = proc.stderr.lower()
            if "could not resolve" in err or "not found" in err or "no issue" in err:
                return None
            raise Problem(f"gh issue view {number} failed: {proc.stderr.strip()}")
        return self._issue(json.loads(proc.stdout))

    def marked(self):
        """Every issue of the repo whose body carries this repo's marker, by key."""
        found = {}
        if self.fake:
            rows = [self._issue(r) for r in self._fake_issues()]
        else:
            rows = []
            seen = set()
            searches = [
                ["--search", f'"ticket-apply: {self.repo}" in:body'],
                ["--label", "feature"],
            ]
            for extra in searches:
                proc = self.run(
                    ["issue", "list", "--repo", self.repo, "--state", "all", "--limit", "1000", "--json", self.FIELDS] + extra,
                    check=False,
                )
                if proc.returncode != 0:
                    if "--label" in extra:
                        continue
                    raise Problem(f"gh issue list failed: {proc.stderr.strip()}")
                for raw in json.loads(proc.stdout or "[]"):
                    if raw["number"] in seen:
                        continue
                    seen.add(raw["number"])
                    rows.append(self._issue(raw))
        for issue in rows:
            key = find_marker(self.repo, issue["body"])
            if key and key not in found:
                found[key] = issue
        return found

    # ---- writes

    def ensure_label(self, name, color="0E8A16", description=""):
        if self.fake:
            return
        proc = self.run(["label", "list", "--repo", self.repo, "--search", name, "--json", "name"], check=False)
        names = [l["name"] for l in json.loads(proc.stdout or "[]")] if proc.returncode == 0 else []
        if name not in names:
            self.run(["label", "create", name, "--repo", self.repo, "--color", color, "--description", description or f"{name} ticket"])

    def create_issue(self, title, body, labels):
        if self.fake:
            with self._fake_lock():
                issues = self._fake_issues()
                number = max([int(r["number"]) for r in issues] + [0]) + 1
                raw = {"number": number, "title": title, "state": "OPEN", "labels": list(labels), "body": body,
                       "url": f"https://github.com/{self.repo}/issues/{number}", "comments": []}
                issues.append(raw)
                self._fake_save(issues)
                return self._issue(raw)
        args = ["issue", "create", "--repo", self.repo, "--title", title, "--body-file", "-"]
        for l in labels:
            args += ["--label", l]
        proc = self.run(args, input_text=body)
        url = proc.stdout.strip().splitlines()[-1]
        m = re.search(r"/issues/(\d+)$", url)
        if not m:
            raise Problem(f"gh issue create gave no issue URL: {proc.stdout.strip()}")
        return {"number": int(m.group(1)), "url": url, "title": title, "state": "OPEN", "labels": list(labels), "body": body}

    def comment(self, number, body):
        if self.fake:
            with self._fake_lock():
                issues = self._fake_issues()
                raw = self._fake_find(issues, number)
                if raw is None:
                    raise Problem(f"fake: no issue #{number}")
                raw.setdefault("comments", []).append(body)
                self._fake_save(issues)
            return
        self.run(["issue", "comment", str(number), "--repo", self.repo, "--body-file", "-"], input_text=body)

    def comment_retry(self, number, body, tries=2, wait=2.0):
        """Posts a comment, retrying once after a short wait."""
        last = None
        for attempt in range(tries):
            try:
                self.comment(number, body)
                return
            except Problem as e:
                last = e
                if attempt + 1 < tries:
                    time.sleep(wait)
        raise Problem(f"comment on #{number} failed twice: {last}")

    def close(self, number, reason="not planned"):
        if self.fake:
            with self._fake_lock():
                issues = self._fake_issues()
                raw = self._fake_find(issues, number)
                if raw is None:
                    raise Problem(f"fake: no issue #{number}")
                raw["state"] = "CLOSED"
                raw["state_reason"] = reason
                self._fake_save(issues)
            return
        self.run(["issue", "close", str(number), "--repo", self.repo, "--reason", reason])

    # ---- projects

    def _fake_projects(self):
        return read_json(self._fake_path("projects.json"), default={})

    def project_find(self, title):
        """The project's number, or None."""
        if self.fake:
            p = self._fake_projects().get(title)
            return int(p["number"]) if p else None
        proc = self.run(["project", "list", "--owner", self.owner, "--format", "json", "--limit", "100"], check=False)
        if proc.returncode != 0:
            raise Problem(f"gh project list failed (does the token have the project scope? gh auth refresh -s project): {proc.stderr.strip()}")
        for p in json.loads(proc.stdout or "{}").get("projects", []):
            if p.get("title") == title and not p.get("closed"):
                return int(p["number"])
        return None

    def project_create(self, title):
        if self.fake:
            with self._fake_lock():
                projects = self._fake_projects()
                number = max([int(p["number"]) for p in projects.values()] + [0]) + 1
                projects[title] = {"number": number, "items": []}
                write_json(self._fake_path("projects.json"), projects)
                return number
        proc = self.run(["project", "create", "--owner", self.owner, "--title", title, "--format", "json"])
        return int(json.loads(proc.stdout)["number"])

    def project_items(self, number):
        """The issue numbers of this repo in the project."""
        if self.fake:
            for p in self._fake_projects().values():
                if int(p["number"]) == int(number):
                    return [int(n) for n in p.get("items", [])]
            return []
        proc = self.run(["project", "item-list", str(number), "--owner", self.owner, "--format", "json", "--limit", "1000"])
        out = []
        for it in json.loads(proc.stdout or "{}").get("items", []):
            c = it.get("content") or {}
            if c.get("type") == "Issue" and c.get("repository", self.repo) in (self.repo, f"https://github.com/{self.repo}"):
                out.append(int(c["number"]))
        return out

    def project_add(self, number, issue_number, issue_url):
        if self.fake:
            with self._fake_lock():
                projects = self._fake_projects()
                for p in projects.values():
                    if int(p["number"]) == int(number):
                        if issue_number not in p.setdefault("items", []):
                            p["items"].append(issue_number)
                write_json(self._fake_path("projects.json"), projects)
            return
        self.run(["project", "item-add", str(number), "--owner", self.owner, "--url", issue_url])

    # ---- discussions

    def discussion_comment(self, discussion, body):
        if self.fake:
            path = self._fake_path("discussion.json")
            rows = read_json(path, default=[])
            rows.append({"discussion": discussion, "body": body})
            write_json(path, rows)
            return f"fake://discussion/{discussion}"
        owner, name = self.repo.split("/", 1)
        query = "query($o:String!,$n:String!,$d:Int!){repository(owner:$o,name:$n){discussion(number:$d){id}}}"
        proc = self.run(["api", "graphql", "-f", f"query={query}", "-F", f"o={owner}", "-F", f"n={name}", "-F", f"d={discussion}"])
        node = json.loads(proc.stdout)["data"]["repository"]["discussion"]["id"]
        mutation = "mutation($id:ID!,$b:String!){addDiscussionComment(input:{discussionId:$id,body:$b}){comment{url}}}"
        proc = self.run(["api", "graphql", "-f", f"query={mutation}", "-F", f"id={node}", "-F", f"b={body}"])
        return json.loads(proc.stdout)["data"]["addDiscussionComment"]["comment"]["url"]


def main_wrapper(fn):
    """Runs a script's main, turning a Problem into exit 1 with its message."""
    try:
        code = fn()
    except Problem as e:
        print(f"error: {e}", file=sys.stderr)
        code = 1
    sys.exit(code or 0)
