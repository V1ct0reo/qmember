"""Faces: YuNet finds them, SFace or AuraFace turns each into numbers.

Both steps run on ONNX Runtime directly. YuNet's file has a fixed input of 640 x 640; a picture
is shown to it whole and, with `detail`, a second time in overlapping quarters, so the small
faces of a group photo are found too.
"""

from __future__ import annotations

import time
from dataclasses import dataclass

import numpy as np
from PIL import Image

from .models import Model
from .runtime import Runtime

SIDE = 640
_DETECTOR = "face_detection_yunet_2023mar.onnx"

# Where the eyes, the nose and the corners of the mouth belong in the 112 x 112 cut-out.
TEMPLATE = np.array([[38.2946, 51.6963], [73.5318, 51.5014], [56.0252, 71.7366], [41.5493, 92.3655], [70.7299, 92.2041]], np.float64)


@dataclass
class Face:
    box: np.ndarray  # x, y, width, height in pixels of the picture
    points: np.ndarray  # 5 x 2
    score: float
    vector: np.ndarray | None = None
    cut: bool = False  # ends at the edge of a quarter: perhaps only a part


def decode(out: dict[str, np.ndarray], min_score: float) -> list[Face]:
    """YuNet's answer: for each cell of three grids a score, a box and five points."""
    faces: list[Face] = []
    for stride in (8, 16, 32):
        cols = SIDE // stride
        cls = out[f"cls_{stride}"].reshape(-1)
        obj = out[f"obj_{stride}"].reshape(-1)
        score = np.sqrt(np.clip(cls, 0, 1) * np.clip(obj, 0, 1))
        box = out[f"bbox_{stride}"].reshape(-1, 4)
        kps = out[f"kps_{stride}"].reshape(-1, 5, 2)
        for i in np.flatnonzero(score >= min_score):
            row, col = divmod(int(i), cols)
            cx, cy = (col + box[i, 0]) * stride, (row + box[i, 1]) * stride
            w, h = np.exp(box[i, 2]) * stride, np.exp(box[i, 3]) * stride
            pts = (kps[i] + (col, row)) * stride
            faces.append(Face(np.array([cx - w / 2, cy - h / 2, w, h]), pts.astype(np.float64), float(score[i])))
    return faces


def overlap(a: np.ndarray, b: np.ndarray) -> float:
    """Shared area over joint area."""
    w = min(a[0] + a[2], b[0] + b[2]) - max(a[0], b[0])
    h = min(a[1] + a[3], b[1] + b[3]) - max(a[1], b[1])
    if w <= 0 or h <= 0:
        return 0.0
    return float(w * h / (a[2] * a[3] + b[2] * b[3] - w * h))


def _inside(a: np.ndarray, b: np.ndarray) -> float:
    """How much of the smaller box lies in the other: a face cut in two by a quarter's edge."""
    w = min(a[0] + a[2], b[0] + b[2]) - max(a[0], b[0])
    h = min(a[1] + a[3], b[1] + b[3]) - max(a[1], b[1])
    return float(max(w, 0) * max(h, 0) / max(min(a[2] * a[3], b[2] * b[3]), 1e-6))


def _area(f: Face) -> float:
    return float(f.box[2] * f.box[3])


def best(faces: list[Face]) -> list[Face]:
    """One box per face, the surest first. A part of a face goes when all of it was found too: it would
    push the whole one out, and then leave room for another part. A box that only touches the edge of
    its quarter, and is about as large as the whole one, is no such part."""
    whole = [f for f in faces if not f.cut]
    faces = [f for f in faces if not (f.cut and any(_inside(f.box, w.box) >= 0.7 and _area(f) < 0.7 * _area(w) for w in whole))]
    kept: list[Face] = []
    for f in sorted(faces, key=lambda f: -f.score):
        if all(overlap(f.box, k.box) < 0.3 and _inside(f.box, k.box) < 0.7 for k in kept):
            kept.append(f)
    return kept


def _look(session, im: Image.Image, area: tuple[int, int, int, int], min_score: float) -> list[Face]:
    """Detects in one part of the picture, scaled to fit the detector's square."""
    left, top, right, bottom = area
    scale = SIDE / max(right - left, bottom - top)
    w, h = max(1, round((right - left) * scale)), max(1, round((bottom - top) * scale))
    square = Image.new("RGB", (SIDE, SIDE))
    square.paste(im.resize((w, h), Image.Resampling.BILINEAR, box=area))
    x = np.asarray(square, np.float32)[:, :, ::-1].transpose(2, 0, 1)[None]  # BGR, 0 to 255
    names = [o.name for o in session.get_outputs()]
    out = dict(zip(names, session.run(names, {session.get_inputs()[0].name: x}), strict=True))
    faces = decode(out, min_score)
    for f in faces:
        f.box = f.box / scale + (left, top, 0, 0)
        f.points = f.points / scale + (left, top)
    return faces


def areas(width: int, height: int, detail: bool) -> list[tuple[int, int, int, int]]:
    whole = [(0, 0, width, height)]
    if not detail or max(width, height) <= SIDE:
        return whole
    w, h = round(width * 0.6), round(height * 0.6)
    return whole + [(x, y, x + w, y + h) for y in (0, height - h) for x in (0, width - w)]


def cut_off(box: np.ndarray, area: tuple[int, int, int, int], width: int, height: int) -> bool:
    """Whether a box found in a quarter ends at an edge that isn't the picture's own."""
    left, top, right, bottom = area
    near = 0.01 * max(right - left, bottom - top)
    return bool(
        (left > 0 and box[0] <= left + near) or (top > 0 and box[1] <= top + near)
        or (right < width and box[0] + box[2] >= right - near) or (bottom < height and box[1] + box[3] >= bottom - near)
    )


def similarity(points: np.ndarray) -> np.ndarray:
    """The turn, scale and shift that puts the five points on TEMPLATE (Umeyama), 2 x 3."""
    src, dst = points - points.mean(0), TEMPLATE - TEMPLATE.mean(0)
    u, s, vt = np.linalg.svd(dst.T @ src / 5)
    d = np.array([1.0, np.sign(np.linalg.det(u) * np.linalg.det(vt)) or 1.0])
    r = u @ np.diag(d) @ vt
    scale = (s * d).sum() / max(src.var(0).sum(), 1e-9)
    m = np.zeros((2, 3))
    m[:, :2] = scale * r
    m[:, 2] = TEMPLATE.mean(0) - scale * r @ points.mean(0)
    return m


def cut(im: Image.Image, points: np.ndarray) -> np.ndarray:
    """The face upright, 112 x 112, RGB."""
    m = np.vstack([similarity(points), [0, 0, 1]])
    inv = np.linalg.inv(m)
    return np.asarray(im.transform((112, 112), Image.Transform.AFFINE, tuple(inv[:2].reshape(-1)), Image.Resampling.BICUBIC), np.float32)


def find(rt: Runtime, m: Model, im: Image.Image, device: str, min_score: float = 0.7, detail: bool = True, min_side: int = 28) -> tuple[list[Face], int, int]:
    """Every face with its numbers; faces smaller than `min_side` pixels say too little."""
    detector_source, recogniser_source = m.sources
    with rt.lanes[device]:
        detector, load_a = rt.session(detector_source.folder, _DETECTOR, device)
        recogniser, load_b = rt.session(recogniser_source.folder, recogniser_source.files[0], device)
        start = time.perf_counter()
        found: list[Face] = []
        for area in areas(im.width, im.height, detail):
            for f in _look(detector, im, area, min_score):
                f.cut = cut_off(f.box, area, im.width, im.height)
                found.append(f)
        faces = [f for f in best(found) if min(f.box[2], f.box[3]) >= min_side]
        name = recogniser.get_inputs()[0].name
        for f in faces:
            x = cut(im, f.points)
            if not m.config["rgb"]:
                x = x[:, :, ::-1]
            x = ((x - m.config["mean"]) / m.config["std"]).transpose(2, 0, 1)[None].astype(np.float32)
            v = recogniser.run(None, {name: x})[0][0].astype(np.float32)
            f.vector = v / max(float(np.linalg.norm(v)), 1e-9)
        ms = round((time.perf_counter() - start) * 1000)
    return faces, ms, load_a + load_b
