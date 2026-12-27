"""Search by meaning: one point for a picture, one for a sentence, close when they fit."""

from __future__ import annotations

import time
from functools import lru_cache

import numpy as np
from PIL import Image
from tokenizers import CompiledTokenizer, Tokenizer

from .models import Model
from .runtime import Runtime


def pixels(im: Image.Image, cfg: dict) -> np.ndarray:
    """The picture as the model was trained to see it: CLIP cuts out the middle, SigLIP squeezes."""
    size = cfg["size"]
    if cfg["crop"]:
        scale = size / min(im.size)
        w, h = max(size, round(im.width * scale)), max(size, round(im.height * scale))
        im = im.resize((w, h), Image.Resampling.BICUBIC)
        left, top = (w - size) // 2, (h - size) // 2
        im = im.crop((left, top, left + size, top + size))
    else:
        im = im.resize((size, size), Image.Resampling.BILINEAR)
    x = np.asarray(im, dtype=np.float32) / 255
    x = (x - np.asarray(cfg["mean"], np.float32)) / np.asarray(cfg["std"], np.float32)
    return x.transpose(2, 0, 1)[None]


@lru_cache(maxsize=8)
def _tokenizer(path: str) -> CompiledTokenizer:
    return Tokenizer.from_file(path).compile()


def tokens(rt: Runtime, m: Model, text: str) -> np.ndarray:
    cfg = m.config
    tk = _tokenizer(str(rt.path(m.sources[0].folder, "tokenizer.json")))
    ids = list(tk.encode(text.lower() if cfg["lower"] else text, padding=None, truncation=None).ids)
    n = cfg["context"]
    if len(ids) > n:
        ids = [*ids[: n - 1], ids[-1]]  # the end mark stays: the models read their answer there
    return np.asarray([ids + [cfg["pad"]] * (n - len(ids))], dtype=np.int64)


def _run(rt: Runtime, m: Model, file: str, feed_value: np.ndarray, name: str, device: str) -> tuple[np.ndarray, int, int]:
    with rt.lanes[device]:
        session, load_ms = rt.session(m.sources[0].folder, file, device)
        inputs = {i.name: i for i in session.get_inputs()}
        if name == "pixel_values" and inputs[name].type == "tensor(float16)":
            feed_value = feed_value.astype(np.float16)
        feed = {name: feed_value}
        if "attention_mask" in inputs:
            feed["attention_mask"] = np.ones_like(feed_value)
        outputs = [o.name for o in session.get_outputs()]
        # The pooled output is the point; the other one describes every patch or word.
        want = next(o for o in ("image_embeds", "text_embeds", "pooler_output") if o in outputs)
        start = time.perf_counter()
        v = session.run([want], feed)[0][0].astype(np.float32)
        ms = (time.perf_counter() - start) * 1000
    norm = float(np.linalg.norm(v))
    if not np.isfinite(norm) or norm == 0:
        raise RuntimeError(f"{m.id} gave no usable numbers")
    return v / norm, round(ms), load_ms


def picture(rt: Runtime, m: Model, im: Image.Image, device: str) -> tuple[np.ndarray, int, int]:
    return _run(rt, m, m.config.get("vision", "onnx/vision_model_fp16.onnx"), pixels(im, m.config), "pixel_values", device)


def sentence(rt: Runtime, m: Model, text: str, device: str) -> tuple[np.ndarray, int, int]:
    return _run(rt, m, "onnx/text_model_fp16.onnx", tokens(rt, m, text), "input_ids", device)
