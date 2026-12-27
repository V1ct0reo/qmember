"""Drafted titles: a small vision-language model looks at the picture and proposes words.

Ollama runs the model. It splits a model that is too large for the card between card and
processor by itself, which makes it possible to try here what a bigger card would run.
"""

from __future__ import annotations

import base64
import io
import json
import urllib.error
import urllib.request
from contextlib import nullcontext

from PIL import Image

from .models import Model
from .runtime import CPU, CUDA, Runtime

#: Known facts a title may use, in the order they are told.
FACTS = ("date", "people", "place", "albums")

# The description comes first on purpose: a small model that has put into words what it sees
# finds a better title. Each language has its own prompt, because asked in English for German,
# small models drop the capitals and mix the languages.
SCHEMA = {
    "type": "object",
    "properties": {
        "description": {"type": "string"},
        "title": {"type": "string"},
        "tags": {"type": "array", "items": {"type": "string"}, "maxItems": 6},
    },
    "required": ["description", "title", "tags"],
}

PROMPTS = {
    "en": """You help a family to name the photos in their album. Look at the picture and answer in English, with normal spelling and capitals.

description: one or two plain sentences about what can be seen.
title: the caption under this picture in the album. At most 7 words, concrete, about what is special in this picture. No full stop, no quotation marks, never "a photo of".
tags: 3 to 6 single words for finding it again.

Never invent names, places, dates, occasions or family relations: use them only when they are given here or can be read in the picture. Never say who somebody is from their face, not even a famous person: write "a woman" or "two children" instead.""",
    "de": """Du hilfst einer Familie, die Fotos in ihrem Album zu beschriften. Sieh dir das Bild an und antworte auf Deutsch, in richtiger Rechtschreibung mit großen Anfangsbuchstaben bei Hauptwörtern.

description: ein oder zwei schlichte Sätze darüber, was zu sehen ist.
title: die Bildunterschrift im Album. Höchstens 7 Wörter, konkret, das Besondere an diesem Bild. Kein Punkt am Ende, keine Anführungszeichen, nie „Foto von“.
tags: 3 bis 6 einzelne Wörter, um es wiederzufinden.

Erfinde keine Namen, Orte, Daten, Anlässe oder Verwandtschaft: Nenne sie nur, wenn sie hier stehen oder im Bild zu lesen sind. Sage nie anhand des Gesichts, wer jemand ist, auch nicht bei Prominenten: Schreibe stattdessen „eine Frau“ oder „zwei Kinder“.""",
}
KNOWN = {
    "en": ("What is known about it:", {"date": "Date", "people": "People in it", "place": "Place", "albums": "In the albums"}),
    "de": ("Was darüber bekannt ist:", {"date": "Datum", "people": "Personen darauf", "place": "Ort", "albums": "In den Alben"}),
}

#: Changes whenever a prompt or SCHEMA does: drafts of different prompts can't be compared.
PROMPT_VERSION = 1


class OllamaError(RuntimeError):
    pass


def prompt(language: str, facts: dict[str, str]) -> str:
    heading, labels = KNOWN[language]
    known = [f"{labels[key]}: {facts[key]}" for key in FACTS if facts.get(key)]
    return "\n".join([PROMPTS[language], "", heading, *known]) if known else PROMPTS[language]


def shrink(im: Image.Image, longest: int) -> bytes:
    im = im.copy()
    im.thumbnail((longest, longest), Image.Resampling.LANCZOS)
    out = io.BytesIO()
    im.save(out, "JPEG", quality=90)
    return out.getvalue()


def clean(raw: str) -> dict:
    """The model's answer, checked: it is a proposal from a machine, not something to trust."""
    try:
        d = json.loads(raw)
    except json.JSONDecodeError as e:
        raise OllamaError("the model's answer was cut off or isn't what was asked for") from e
    if not isinstance(d, dict) or not isinstance(d.get("title"), str):
        raise OllamaError("the model gave no title")
    title = " ".join(d["title"].split()).strip("\"'„“”‚‘’ ").removesuffix(".")
    if not title:
        raise OllamaError("the model gave an empty title")
    description = d.get("description") if isinstance(d.get("description"), str) else ""
    tags = [" ".join(t.split()).lower()[:60] for t in d.get("tags") or [] if isinstance(t, str) and t.strip()]
    title = title[0].upper() + title[1:]  # the smallest models forget it
    return {"title": title[:200], "description": " ".join(description.split())[:1000], "tags": list(dict.fromkeys(tags))[:6]}


def whole_size(reported: int, files: int) -> int:
    """What the model takes in all. Ollama leaves out what it only maps from the file into ordinary memory,
    which for a large mixture-of-experts model is most of it."""
    return reported if reported >= 0.7 * files else files


class Ollama:
    def __init__(self, url: str):
        self.url = url.rstrip("/")

    def _call(self, path: str, body: dict | None = None, timeout: float = 900) -> dict:
        req = urllib.request.Request(
            self.url + path, data=None if body is None else json.dumps(body).encode(), headers={"Content-Type": "application/json"},
        )
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                return json.load(r)
        except urllib.error.HTTPError as e:
            try:
                message = json.load(e).get("error", "")
            except ValueError:
                message = ""
            raise OllamaError(message or f"Ollama answered {e.code}") from e
        except (OSError, ValueError) as e:
            raise OllamaError("Ollama can't be reached") from e

    def installed(self) -> dict[str, int]:
        """The models that are there, with the size of their files."""
        try:
            return {m["name"]: m.get("size") or 0 for m in self._call("/api/tags", timeout=3).get("models", [])}
        except OllamaError:
            return {}

    def loaded(self) -> list[dict]:
        try:
            return self._call("/api/ps", timeout=3).get("models", [])
        except OllamaError:
            return []

    def release(self) -> None:
        """Takes every model off the card."""
        for m in self.loaded():
            try:
                self._call("/api/generate", {"model": m["name"], "keep_alive": 0}, timeout=30)
            except OllamaError:
                pass

    def describe(self, rt: Runtime, m: Model, im: Image.Image, *, language: str, facts: dict[str, str], longest: int, temperature: float, device: str) -> dict:
        options: dict = {"temperature": temperature, "num_ctx": 4096, "num_predict": 400, "seed": 1}
        if device == CPU:
            options["num_gpu"] = 0
        # Ollama is a process of its own: without the card, searches needn't wait for it.
        with rt.lanes[CUDA] if device == CUDA else nullcontext():
            if device == CUDA:
                rt.unload()
            r = self._call("/api/chat", {
                "model": m.ollama, "stream": False, "think": False, "format": SCHEMA, "options": options, "keep_alive": "3m",
                "messages": [{"role": "user", "content": prompt(language, facts), "images": [base64.b64encode(shrink(im, longest)).decode()]}],
            })
            here = next((x for x in self.loaded() if x["name"] == m.ollama), {})
        size = whole_size(here.get("size") or 0, self.installed().get(m.ollama, 0))
        ms = lambda key: round(r.get(key, 0) / 1e6)  # noqa: E731 - nanoseconds to milliseconds
        return {
            **clean(r.get("message", {}).get("content", "")),
            "ms": ms("total_duration") - ms("load_duration"), "load_ms": ms("load_duration"),
            "read_ms": ms("prompt_eval_duration"), "write_ms": ms("eval_duration"), "words": r.get("eval_count", 0),
            "memory_mb": round(size / 2**20), "on_gpu": round((here.get("size_vram") or 0) / size, 2) if size else 0.0,
            "prompt_version": PROMPT_VERSION,
        }
