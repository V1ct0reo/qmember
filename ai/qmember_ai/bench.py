"""Measures the models on this machine and writes measured.json, which the app shows under "Speed".

    python -m qmember_ai bench --sets <dir> [model …]

<dir> holds two public sets of pictures (ai/README.md says where they come from):
    xm/    Crossmodal-3600: photos with captions written by native speakers, in English and German
    lfw/   Labeled Faces in the Wild: photos of known people

What the numbers mean:
    found_en, found_de   for a caption, how often its photo comes first of 1,000; found5_…, how often it is
                         among the first five. With 1,000 captions, differences below 0.02 mean nothing
    recall, precision    faces: photos put into their person's group; pairs in a group that belong together.
                         Portraits are easy for every model, so this is with faces of about 40 pixels, as in
                         a group photo; recall_large and precision_large are the portraits as they are
    gpu_ms, cpu_ms       median per picture; for titles, a whole title
    vram_mb              video memory the model takes, everything else on the card not counted
"""

from __future__ import annotations

import io
import json
import random
import statistics
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import numpy as np
from PIL import Image

from . import describe, embed, faces, models, pictures
from .runtime import CPU, CUDA, Runtime, gpu

PICTURES, CPU_PICTURES, TITLES = 1000, 6, 6


def _used() -> int:
    g = gpu()
    return g.used_mb if g else 0


def _captions(folder: Path) -> tuple[list[Path], dict[str, list[tuple[int, str]]]]:
    """1,000 photos, always the same, and which caption belongs to which."""
    rows = [json.loads(line) for line in (folder / "captions.jsonl").read_text("utf-8").splitlines()]
    files = {p.stem: p for p in folder.rglob("*.jpg")}
    rows = [r for r in rows if r["image/key"] in files and r.get("en", {}).get("caption") and r.get("de", {}).get("caption")]
    random.Random(1).shuffle(rows)
    rows = rows[:PICTURES]
    asked = {lang: [(i, r[lang]["caption"][0]) for i, r in enumerate(rows)] for lang in ("en", "de")}
    return [files[r["image/key"]] for r in rows], asked


def bench_embed(rt: Runtime, m: models.Model, sets: Path) -> dict:
    files, asked = _captions(sets / "xm")
    with ThreadPoolExecutor(8) as pool:
        ims = list(pool.map(lambda f: pictures.read(f.read_bytes()), files))
    out: dict = {}
    before = _used()
    device = rt.device(None)
    embed.picture(rt, m, ims[0], device)  # loads and warms up
    vectors, times = [], []
    for im in ims:
        v, ms, _ = _timed(lambda im=im: embed.picture(rt, m, im, device))
        vectors.append(v)
        times.append(ms)
    if device == CUDA:
        out |= {"gpu_ms": round(statistics.median(times), 1), "vram_mb": max(0, _used() - before)}
        embed.picture(rt, m, ims[0], CPU)
        out["cpu_ms"] = round(statistics.median(_timed(lambda im=im: embed.picture(rt, m, im, CPU))[1] for im in ims[:CPU_PICTURES]), 1)
    else:
        out["cpu_ms"] = round(statistics.median(times), 1)
    index = np.stack(vectors)
    text_times = []
    # Sentences run where the server runs them: on the card here only to be done sooner; the numbers are the same.
    for lang, pairs in asked.items():
        better = []  # how many photos fit the caption better than its own
        for i, text in pairs:
            v, _, _ = embed.sentence(rt, m, text, device)
            better.append(int((index @ v > index[i] @ v).sum()))
        out[f"found_{lang}"] = round(sum(b == 0 for b in better) / len(better), 3)
        out[f"found5_{lang}"] = round(sum(b < 5 for b in better) / len(better), 3)
    embed.sentence(rt, m, "warm up", CPU)
    for _, text in asked["de"][:CPU_PICTURES]:
        text_times.append(_timed(lambda text=text: embed.sentence(rt, m, text, CPU))[1])
    out["text_ms"] = round(statistics.median(text_times), 1)
    return out


def _timed(job):
    """The result, the whole time including preparing the picture, and the job's own report."""
    start = time.perf_counter()
    r = job()
    return r[0], (time.perf_counter() - start) * 1000, r


def group(vectors: np.ndarray, distance: float, min_faces: int = 3) -> np.ndarray:
    """The server's grouping (server/internal/ai/group.go) without names: a label per face, -1 for none."""
    near = vectors @ vectors.T >= 1 - distance
    core = near.sum(1) >= min_faces
    label = np.full(len(vectors), -1)
    n = 0
    for i in np.flatnonzero(core):
        if label[i] >= 0:
            continue
        todo = [i]
        while todo:
            j = todo.pop()
            if label[j] < 0:
                label[j] = n
                todo += [k for k in np.flatnonzero(near[j] & core) if label[k] < 0]
        n += 1
    sims = vectors @ vectors.T
    for i in np.flatnonzero(~core):
        reach = np.flatnonzero(near[i] & core)
        if len(reach):
            label[i] = label[reach[np.argmax(sims[i, reach])]]
    return label


def score(label: np.ndarray, who: np.ndarray) -> tuple[float, float]:
    """Recall over people with at least 3 photos, and how many pairs in a group are the same person."""
    kept = total = right = pairs = 0
    for p in np.unique(who):
        mine = label[who == p]
        if len(mine) >= 3:
            total += len(mine)
            mine = mine[mine >= 0]
            kept += np.bincount(mine).max() if len(mine) else 0
    for g in range(label.max() + 1):
        _, counts = np.unique(who[label == g], return_counts=True)
        n = counts.sum()
        pairs += n * (n - 1) / 2
        right += (counts * (counts - 1) / 2).sum()
    return kept / max(total, 1), right / max(pairs, 1)


def _as_in_a_group(im: Image.Image) -> Image.Image:
    """The portrait shrunk until the face has about 40 pixels, inside a larger grey picture."""
    small = im.resize((80, 80), Image.Resampling.LANCZOS)
    out = io.BytesIO()
    small.save(out, "JPEG", quality=80)
    big = Image.new("RGB", (400, 400), (90, 90, 90))
    big.paste(pictures.read(out.getvalue()), (160, 160))
    return big


def bench_faces(rt: Runtime, m: models.Model, sets: Path) -> dict:
    people = sorted(p for p in (sets / "lfw").rglob("*") if p.is_dir() and any(p.glob("*.jpg")))
    rng = random.Random(1)
    many = [p for p in people if 5 <= len(list(p.glob("*.jpg"))) <= 20]
    once = [p for p in people if len(list(p.glob("*.jpg"))) == 1]
    chosen = rng.sample(many, min(60, len(many))) + rng.sample(once, min(300, len(once)))
    device, before = rt.device(None), _used()
    ims = [(i, pictures.read(f.read_bytes())) for i, p in enumerate(chosen) for f in sorted(p.glob("*.jpg"))]
    faces.find(rt, m, ims[0][1], device)
    out: dict = {"photos": len(ims)}
    times: list[float] = []
    for suffix, change in (("_large", lambda im: im), ("", _as_in_a_group)):
        vectors, who, missed = [], [], 0
        for i, im in ims:
            shown = change(im)
            found, ms, _ = _timed(lambda shown=shown: faces.find(rt, m, shown, device, min_side=20))
            if not suffix:
                times.append(ms)
            # The person the photo is of is in its middle; others in the background aren't labelled.
            middle = [f for f in found if abs(f.box[0] + f.box[2] / 2 - shown.width / 2) < shown.width / 5 and abs(f.box[1] + f.box[3] / 2 - shown.height / 2) < shown.height / 5]
            if not middle:
                missed += 1
                continue
            vectors.append(max(middle, key=lambda f: f.box[2] * f.box[3]).vector)
            who.append(i)
        v, w = np.stack(vectors), np.array(who)
        sweep = {round(float(d), 2): score(group(v, d), w) for d in np.arange(0.35, 0.66, 0.05)}
        print(f"   {suffix or '_small'} distance: recall/precision  " + "  ".join(f"{d}: {r:.2f}/{p:.2f}" for d, (r, p) in sweep.items()), flush=True)
        recall, precision = score(group(v, m.config["max_distance"]), w)
        out |= {f"recall{suffix}": round(float(recall), 3), f"precision{suffix}": round(float(precision), 3), f"missed{suffix}": missed}
    if device == CUDA:
        out |= {"gpu_ms": round(statistics.median(times), 1), "vram_mb": max(0, _used() - before)}
        faces.find(rt, m, ims[0][1], CPU)
        out["cpu_ms"] = round(statistics.median(_timed(lambda im=im: faces.find(rt, m, im, CPU))[1] for _, im in ims[:CPU_PICTURES]), 1)
    else:
        out["cpu_ms"] = round(statistics.median(times), 1)
    return out


def bench_describe(rt: Runtime, m: models.Model, sets: Path, ollama: describe.Ollama, cpu: bool) -> dict:
    files, _ = _captions(sets / "xm")
    ims = [pictures.read(f.read_bytes()) for f in files[: TITLES + 1]]

    def run(im, device):
        return ollama.describe(rt, m, im, language="en", facts={}, longest=1024, temperature=0.3, device=device)

    device = rt.device(None)
    run(ims[0], device)
    rs = [run(im, device) for im in ims[1:]]
    for r in rs:
        print(f"   {r['ms'] / 1000:5.1f} s  {r['title']}", flush=True)
    out = {("gpu_ms" if device == CUDA else "cpu_ms"): round(statistics.median(r["ms"] for r in rs)), "vram_mb": round(rs[-1]["memory_mb"] * rs[-1]["on_gpu"]),
           "on_gpu": rs[-1]["on_gpu"], "load_ms": 0, "words_per_s": round(statistics.median(r["words"] / max(r["write_ms"], 1) * 1000 for r in rs), 1)}
    if device == CUDA and cpu:
        run(ims[0], CPU)
        out["cpu_ms"] = round(statistics.median(run(im, CPU)["ms"] for im in ims[1:3]))
    return out


def main(rt: Runtime, ollama: describe.Ollama, sets: Path, wanted: list[str], machine: str, no_cpu: bool) -> None:
    target = Path(__file__).with_name("measured.json")
    measured = json.loads(target.read_text("utf-8")) if target.is_file() else {"machine": "", "models": {}}
    measured["machine"] = machine or measured["machine"]
    for m in (models.BY_ID[i] for i in wanted):
        rt.unload()
        ollama.release()
        time.sleep(1)
        print(m.id, flush=True)
        if m.task == models.EMBED:
            r = bench_embed(rt, m, sets)
        elif m.task == models.FACES:
            r = bench_faces(rt, m, sets)
        else:
            r = bench_describe(rt, m, sets, ollama, not no_cpu)
        print("  ", r, flush=True)
        measured["models"][m.id] = r
        target.write_text(json.dumps(measured, indent=2, sort_keys=True) + "\n", "utf-8")
