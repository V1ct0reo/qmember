#!/usr/bin/env python3
"""Qmember kickoff review site.

Serves the docs/ tree as a browsable site with inline annotations and an
answer form for docs/OPEN-QUESTIONS.md. All owner input is persisted to
docs/FEEDBACK.json (machine-readable) and docs/FEEDBACK.md (generated,
human/session-readable). stdlib only.

Run:  python3 site/server.py [port]     (default 8787, binds 0.0.0.0)
"""
import json
import os
import sys
import tempfile
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SITE = os.path.join(ROOT, "site")
FEEDBACK_JSON = os.path.join(ROOT, "docs", "FEEDBACK.json")
FEEDBACK_MD = os.path.join(ROOT, "docs", "FEEDBACK.md")

EMPTY_FEEDBACK = {"answers": {}, "annotations": [], "general_notes": ""}


def md_title(path):
    try:
        with open(os.path.join(ROOT, path), encoding="utf-8") as f:
            for line in f:
                if line.startswith("# "):
                    return line[2:].strip()
    except OSError:
        pass
    return os.path.basename(path)


def group(title, paths):
    return {
        "title": title,
        "docs": [{"path": p, "title": md_title(p)} for p in paths if os.path.isfile(os.path.join(ROOT, p))],
    }


def listdir_md(rel):
    d = os.path.join(ROOT, rel)
    if not os.path.isdir(d):
        return []
    return sorted(rel + "/" + f for f in os.listdir(d) if f.endswith(".md"))


def doc_tree():
    return [
        group("Start here", ["README.md", "STATUS.md", "docs/BRIEF.md", "docs/ROADMAP.md", "docs/ENGINEERING.md"]),
        group("Architecture", listdir_md("docs/architecture")),
        group("Decisions (ADRs)", listdir_md("docs/architecture/decisions")),
        group("Research", listdir_md("docs/research")),
        group("Adversarial reviews", listdir_md("docs/reviews")),
        group("Ops runbooks", listdir_md("docs/ops")),
    ]


def safe_doc_path(rel):
    """Resolve a repo-relative .md path, refusing escapes and non-markdown."""
    if not rel.endswith(".md"):
        return None
    full = os.path.realpath(os.path.join(ROOT, rel))
    if not full.startswith(os.path.realpath(ROOT) + os.sep):
        return None
    return full if os.path.isfile(full) else None


def load_feedback():
    try:
        with open(FEEDBACK_JSON, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, ValueError):
        return dict(EMPTY_FEEDBACK)


def atomic_write(path, data):
    fd, tmp = tempfile.mkstemp(dir=os.path.dirname(path), suffix=".tmp")
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        f.write(data)
    os.replace(tmp, path)


def regen_feedback_md(fb):
    lines = [
        "# Qmember — Owner feedback",
        "",
        "_Generated from `FEEDBACK.json` by the kickoff review site (`site/server.py`)._",
        "_This file is the input for the next working session: it contains the owner's_",
        "_answers to `OPEN-QUESTIONS.md` and inline annotations on the kickoff docs._",
        "",
    ]
    if fb.get("general_notes", "").strip():
        lines += ["## General notes", "", fb["general_notes"].strip(), ""]

    answers = fb.get("answers", {})
    lines += ["## Answers to open questions", ""]
    if not answers:
        lines += ["_None yet._", ""]
    for key in sorted(answers, key=lambda k: (len(k), k)):
        a = answers[key]
        status = a.get("status", "open")
        lines.append(f"### Q{key}. {a.get('question', '')}")
        lines.append(f"**Status:** {status}" + (f" · _updated {a.get('updated', '')}_" if a.get("updated") else ""))
        lines.append("")
        lines.append(a.get("answer", "").strip() or "_(no answer text)_")
        lines.append("")

    anns = fb.get("annotations", [])
    lines += ["## Annotations on documents", ""]
    if not anns:
        lines += ["_None yet._", ""]
    by_doc = {}
    for a in anns:
        by_doc.setdefault(a.get("doc", "?"), []).append(a)
    for doc in sorted(by_doc):
        lines.append(f"### `{doc}`")
        lines.append("")
        for a in by_doc[doc]:
            heading = a.get("anchor", {}).get("heading") or ""
            snippet = a.get("anchor", {}).get("snippet") or ""
            loc = f"under **{heading}**, " if heading else ""
            lines.append(f"- {loc}on: “{snippet[:120]}”")
            for cl in a.get("comment", "").strip().splitlines():
                lines.append(f"  > {cl}")
            if a.get("created"):
                lines.append(f"  · _{a['created']}_")
        lines.append("")
    atomic_write(FEEDBACK_MD, "\n".join(lines) + "\n")


class Handler(BaseHTTPRequestHandler):
    server_version = "qmember-review/1.0"

    def _send(self, code, body, ctype="application/json; charset=utf-8"):
        data = body if isinstance(body, bytes) else body.encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(data)

    def _json(self, obj, code=200):
        self._send(code, json.dumps(obj, ensure_ascii=False))

    def do_GET(self):
        url = urlparse(self.path)
        if url.path in ("/", "/index.html"):
            with open(os.path.join(SITE, "index.html"), "rb") as f:
                return self._send(200, f.read(), "text/html; charset=utf-8")
        if url.path == "/icon.svg":
            with open(os.path.join(ROOT, "app", "assets", "icon", "small.svg"), "rb") as f:
                return self._send(200, f.read(), "image/svg+xml")
        if url.path.startswith("/vendor/"):
            name = os.path.basename(url.path)
            full = os.path.join(SITE, "vendor", name)
            if os.path.isfile(full):
                with open(full, "rb") as f:
                    return self._send(200, f.read(), "application/javascript; charset=utf-8")
            return self._json({"error": "not found"}, 404)
        if url.path == "/api/tree":
            return self._json(doc_tree())
        if url.path == "/api/doc":
            rel = parse_qs(url.query).get("path", [""])[0]
            full = safe_doc_path(rel)
            if not full:
                return self._json({"error": "bad path"}, 404)
            with open(full, encoding="utf-8") as f:
                return self._json({"path": rel, "markdown": f.read()})
        if url.path == "/api/feedback":
            return self._json(load_feedback())
        return self._json({"error": "not found"}, 404)

    def do_POST(self):
        if urlparse(self.path).path != "/api/feedback":
            return self._json({"error": "not found"}, 404)
        try:
            length = int(self.headers.get("Content-Length", 0))
            fb = json.loads(self.rfile.read(length).decode("utf-8"))
            assert isinstance(fb.get("answers"), dict)
            assert isinstance(fb.get("annotations"), list)
        except (ValueError, AssertionError):
            return self._json({"error": "invalid feedback payload"}, 400)
        fb.setdefault("general_notes", "")
        atomic_write(FEEDBACK_JSON, json.dumps(fb, indent=2, ensure_ascii=False) + "\n")
        regen_feedback_md(fb)
        return self._json({"ok": True})

    def log_message(self, fmt, *args):  # quieter logs: method + path only
        sys.stderr.write("%s %s\n" % (self.address_string(), fmt % args))


if __name__ == "__main__":
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 8787
    srv = ThreadingHTTPServer(("0.0.0.0", port), Handler)
    print(f"Qmember review site on http://0.0.0.0:{port} (root: {ROOT})")
    srv.serve_forever()
