"""The HTTP side: five routes, no state, no accounts.

    GET  /v1/info                                   the card, and every model with what it needs
    POST /v1/embed?model=&device=                   a picture (bytes) or {"text": "…"}
    POST /v1/faces?model=&device=&min_score=&detail=   a picture (bytes)
    POST /v1/describe                               {"model", "image" (base64), "language", …}

It must only be reachable by the qmember server: loopback, or the private network between two
machines. It refuses to listen on a wildcard address (as the admin plane does, ADR 0009).
"""

from __future__ import annotations

import base64
import binascii
import ipaddress
import json
import logging
import os
from functools import cached_property
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

import numpy as np

from . import __version__, describe, embed, faces, models, pictures
from .runtime import CPU, Runtime, gpu

log = logging.getLogger("qmember-ai")

MAX_BODY = 40 * 2**20
MAX_TEXT = 500


class Refused(Exception):
    """An answer that isn't 200."""

    def __init__(self, status: int, code: str, message: str):
        super().__init__(message)
        self.status, self.code, self.message = status, code, message


def packed(v: np.ndarray) -> str:
    return base64.b64encode(np.asarray(v, "<f4").tobytes()).decode()


class Service:
    def __init__(self, runtime: Runtime, ollama: describe.Ollama, restricted: bool = False):
        self.rt, self.ollama, self.restricted = runtime, ollama, restricted
        runtime.make_room = ollama.release

    @cached_property
    def measured(self) -> dict:
        """What `python -m qmember_ai bench` found on the maintainer's machine, per model."""
        f = Path(__file__).with_name("measured.json")
        return json.loads(f.read_text("utf-8")) if f.is_file() else {}

    def installed(self, m: models.Model, in_ollama: dict[str, int]) -> bool:
        if m.ollama:
            return m.ollama in in_ollama
        return all(self.rt.path(s.folder, f).is_file() for s in m.sources for f in s.files)

    def model(self, model_id: str, task: str) -> models.Model:
        try:
            m = models.get(model_id, task)
        except KeyError:
            raise Refused(404, "unknown_model", "No such model for this task.") from None
        if m.restricted and not self.restricted:
            raise Refused(403, "restricted_model", "This model's licence allows research only.")
        if not self.installed(m, self.ollama.installed() if m.ollama else {}):
            raise Refused(409, "not_installed", f"Not downloaded yet: python -m qmember_ai fetch {m.id}")
        return m

    def info(self) -> dict:
        card, in_ollama = gpu() if self.rt.has_cuda else None, self.ollama.installed()
        by_model = self.measured.get("models", {})
        return {
            "version": __version__,
            "gpu": None if card is None else {"name": card.name, "total_mb": card.total_mb, "used_mb": card.used_mb},
            "measured_on": self.measured.get("machine"),
            "models": [{
                "id": m.id, "task": m.task, "name": m.name, "licence": m.licence, "needs_gb": m.needs_gb, "note": m.note,
                "version": m.version, "installed": self.installed(m, in_ollama),
                **({"max_distance": m.config["max_distance"]} if m.task == models.FACES else {}),
                **({"measured": by_model[m.id]} if m.id in by_model else {}),
            } for m in models.ALL if self.restricted or not m.restricted],
        }

    def embed(self, q: dict[str, str], body: bytes, is_json: bool) -> dict:
        m = self.model(q.get("model", ""), models.EMBED)
        if is_json:
            text = _object(body).get("text")
            if not isinstance(text, str) or not text.strip() or len(text) > MAX_TEXT:
                raise Refused(400, "invalid_request", f"text must be 1 to {MAX_TEXT} characters.")
            # On the processor unless asked otherwise: a sentence is quick, and never waits for the card.
            device = self.rt.device(q.get("device") or CPU)
            v, ms, load_ms = embed.sentence(self.rt, m, text.strip(), device)
        else:
            device = self.rt.device(q.get("device"))
            v, ms, load_ms = embed.picture(self.rt, m, pictures.read(body), device)
        return {"model": m.id, "version": m.version, "device": device, "vector": packed(v), "ms": ms, "load_ms": load_ms}

    def faces(self, q: dict[str, str], body: bytes) -> dict:
        m = self.model(q.get("model", ""), models.FACES)
        try:
            min_score = float(q.get("min_score", "0.7"))
        except ValueError:
            raise Refused(400, "invalid_request", "min_score must be a number.") from None
        im, device = pictures.read(body), self.rt.device(q.get("device"))
        found, ms, load_ms = faces.find(self.rt, m, im, device, min(max(min_score, 0.3), 0.99), q.get("detail", "1") != "0")
        size = np.array([im.width, im.height, im.width, im.height], np.float64)
        return {"model": m.id, "version": m.version, "device": device, "ms": ms, "load_ms": load_ms, "faces": [
            {"box": [round(float(x), 5) for x in f.box / size], "score": round(f.score, 4), "vector": packed(f.vector)} for f in found]}

    def describe(self, body: bytes) -> dict:
        d = _object(body)
        m = self.model(str(d.get("model", "")), models.DESCRIBE)
        language = d.get("language", "en")
        if language not in describe.PROMPTS:
            raise Refused(400, "invalid_request", f"language must be one of {', '.join(describe.PROMPTS)}.")
        try:
            im = pictures.read(base64.b64decode(d.get("image", ""), validate=True))
            longest, temperature = int(d.get("longest", 1024)), float(d.get("temperature", 0.3))
        except (binascii.Error, TypeError, ValueError) as e:
            raise Refused(400, "invalid_request", "image must be a picture in base64; longest and temperature numbers.") from e
        given = d.get("facts") or {}
        facts = {k: " ".join(str(given[k]).split())[:300] for k in describe.FACTS if isinstance(given, dict) and given.get(k)}
        device = self.rt.device(d.get("device"))
        r = self.ollama.describe(self.rt, m, im, language=language, facts=facts, longest=min(max(longest, 256), 1600),
                                 temperature=min(max(temperature, 0), 1.5), device=device)
        return {"model": m.id, "version": m.version, "device": device, **r}


def _object(body: bytes) -> dict:
    try:
        d = json.loads(body)
    except ValueError:
        d = None
    if not isinstance(d, dict):
        raise Refused(400, "invalid_request", "The body must be a JSON object.")
    return d


def handler(service: Service) -> type[BaseHTTPRequestHandler]:
    class Handler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"
        server_version = "qmember-ai"
        timeout = 60

        def _answer(self, status: int, value: dict) -> None:
            data = json.dumps(value).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def _run(self, job) -> None:
            path = urlsplit(self.path).path
            try:
                self._answer(200, job())
                log.info("%s 200", path)
                return
            except Refused as e:
                status, code, message = e.status, e.code, e.message
            except pictures.BadPicture as e:
                status, code, message = 422, "bad_picture", str(e)
            except describe.OllamaError as e:
                status, code, message = 502, "model_failed", str(e)
            except Exception as e:  # noqa: BLE001 - one bad job must not end the service
                log.exception("%s failed", path)
                status, code, message = 500, "failed", type(e).__name__
            log.warning("%s %d %s", path, status, code)
            self._answer(status, {"error": {"code": code, "message": message}})

        def do_GET(self) -> None:  # noqa: N802
            if urlsplit(self.path).path == "/v1/info":
                self._run(service.info)
            else:
                self._answer(404, {"error": {"code": "not_found", "message": "No such route."}})

        def do_POST(self) -> None:  # noqa: N802
            url = urlsplit(self.path)
            q = {k: v[0] for k, v in parse_qs(url.query).items()}
            try:
                length = int(self.headers.get("Content-Length", ""))
            except ValueError:
                length = -1
            if not 0 <= length <= MAX_BODY:
                self.close_connection = True
                self._answer(413, {"error": {"code": "too_large", "message": "Content-Length is missing or too large."}})
                return
            body = self.rfile.read(length)
            is_json = self.headers.get("Content-Type", "").startswith("application/json")
            jobs = {"/v1/embed": lambda: service.embed(q, body, is_json), "/v1/faces": lambda: service.faces(q, body), "/v1/describe": lambda: service.describe(body)}
            if url.path in jobs:
                self._run(jobs[url.path])
            else:
                self._answer(404, {"error": {"code": "not_found", "message": "No such route."}})

        def log_message(self, *args) -> None:
            """The default writes the query, which may hold what somebody searched for."""

    return Handler


def private(host: str) -> bool:
    try:
        ip = ipaddress.ip_address(host)
    except ValueError:
        return False
    return not ip.is_unspecified and (ip.is_loopback or ip.is_private or ip in ipaddress.ip_network("100.64.0.0/10"))


def serve(host: str, port: int, models_dir: Path, ollama_url: str, restricted: bool) -> None:
    if not private(host):
        raise SystemExit("refusing to start: --listen must be a loopback or private IP address, never a wildcard")
    service = Service(Runtime(models_dir), describe.Ollama(ollama_url), restricted)
    card = gpu() if service.rt.has_cuda else None
    log.info("listening on %s:%d, %s, process %d", host, port, card.name if card else "no graphics card", os.getpid())
    ThreadingHTTPServer((host, port), handler(service)).serve_forever()
