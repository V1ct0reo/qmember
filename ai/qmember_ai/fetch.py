"""Downloads a model's files at their pinned revision and checks them against Hugging Face's hashes."""

from __future__ import annotations

import hashlib
import json
import subprocess
import urllib.request
from pathlib import Path

from .models import Model, Source

HUB = "https://huggingface.co"


def _hashes(s: Source) -> dict[str, tuple[int, str]]:
    """Size and SHA-256 of each large file; small ones are kept in git and have no SHA-256."""
    folders = {f.rpartition("/")[0] for f in s.files}
    out = {}
    for folder in folders:
        with urllib.request.urlopen(f"{HUB}/api/models/{s.repo}/tree/{s.revision}/{folder}", timeout=30) as r:
            for f in json.load(r):
                if f["type"] == "file":
                    out[f["path"]] = (f["size"], (f.get("lfs") or {}).get("oid", ""))
    return out


def _sha256(path: Path) -> str:
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def fetch(m: Model, models_dir: Path, say=print) -> None:
    if m.ollama:
        say(f"{m.id}: ollama pull {m.ollama}")
        subprocess.run(["ollama", "pull", m.ollama], check=True)
        return
    for s in m.sources:
        known = _hashes(s)
        for name in s.files:
            size, sha = known[name]
            target = models_dir / s.folder / name
            if not (target.is_file() and target.stat().st_size == size):
                target.parent.mkdir(parents=True, exist_ok=True)
                part = target.with_name(target.name + ".part")
                say(f"{m.id}: {name}, {size / 1e6:.0f} MB")
                subprocess.run(["curl", "-fsSL", "--retry", "5", "-C", "-", "-o", str(part), f"{HUB}/{s.repo}/resolve/{s.revision}/{name}"], check=True)
                part.replace(target)
            if sha and _sha256(target) != sha:
                target.unlink()
                raise SystemExit(f"{m.id}: {name} doesn't have the expected SHA-256 and was deleted; try again")
    say(f"{m.id}: complete")
