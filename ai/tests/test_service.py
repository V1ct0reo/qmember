"""What can be checked without a model or a card: the arithmetic, the checks, and the HTTP side."""

import base64
import io
import json
import threading
import urllib.error
import urllib.request
from http.server import ThreadingHTTPServer

import numpy as np
import pytest
from PIL import Image

from qmember_ai import bench, describe, faces, models, pictures, service
from qmember_ai.embed import pixels
from qmember_ai.runtime import CPU, Runtime


def jpeg(w=320, h=200, colour=(200, 90, 40)) -> bytes:
    out = io.BytesIO()
    Image.new("RGB", (w, h), colour).save(out, "JPEG")
    return out.getvalue()


# --- models ---


def test_models_are_pinned_and_licensed():
    assert len(models.BY_ID) == len(models.ALL)
    for m in models.ALL:
        assert m.licence in ("MIT", "Apache-2.0") or m.restricted
        assert bool(m.ollama) != bool(m.sources)
        for s in m.sources:
            assert len(s.revision) == 40 and s.files
        assert m.config.get("vision", "tokenizer.json") in ("tokenizer.json", *(f for s in m.sources for f in s.files))
    with pytest.raises(KeyError):
        models.get("siglip2-base", models.FACES)


# --- pictures ---


def test_pixels():
    cfg = models.BY_ID["siglip2-base"].config
    x = pixels(Image.new("RGB", (640, 200), (255, 0, 0)), cfg)
    assert x.shape == (1, 3, 224, 224)
    assert x[0, 0].min() == pytest.approx(1) and x[0, 1].max() == pytest.approx(-1)
    # CLIP cuts the middle out of a wide picture instead of squeezing it.
    im = Image.new("RGB", (900, 300), (0, 0, 255))
    im.paste((255, 255, 255), (300, 0, 600, 300))
    clip = models.BY_ID["clip-vit-b32"].config
    assert pixels(im, clip)[0, 0, :, 4:-4].min() > 1.5


def test_bad_picture():
    for data in (b"", b"no picture", jpeg()[:200]):
        with pytest.raises(pictures.BadPicture):
            pictures.read(data)


# --- faces ---


def test_similarity_puts_points_on_the_template():
    turn = np.deg2rad(25)
    r = 3.2 * np.array([[np.cos(turn), -np.sin(turn)], [np.sin(turn), np.cos(turn)]])
    points = faces.TEMPLATE @ r.T + (140, -30)
    m = faces.similarity(points)
    assert np.allclose(points @ m[:, :2].T + m[:, 2], faces.TEMPLATE, atol=1e-6)


def test_cut_brings_a_turned_face_upright():
    im = Image.new("RGB", (400, 400))
    points = faces.TEMPLATE * 2 + 90
    for (x, y), c in zip(points, [(255, 0, 0), (0, 255, 0), (0, 0, 255), (255, 255, 0), (0, 255, 255)], strict=True):
        im.paste(c, (int(x) - 6, int(y) - 6, int(x) + 6, int(y) + 6))
    a = faces.cut(im, points)
    assert a.shape == (112, 112, 3)
    ex, ey = faces.TEMPLATE[0].round().astype(int)
    assert a[ey, ex, 0] > 200 and a[ey, ex, 1] < 60


def test_decode_and_best():
    out = {}
    for s in (8, 16, 32):
        n = (faces.SIDE // s) ** 2
        out |= {f"cls_{s}": np.zeros((1, n, 1)), f"obj_{s}": np.zeros((1, n, 1)), f"bbox_{s}": np.zeros((1, n, 4)), f"kps_{s}": np.zeros((1, n, 10))}
    i = 5 * 20 + 7  # row 5, column 7 of the coarsest grid
    out["cls_32"][0, i], out["obj_32"][0, i] = 0.81, 1
    out["bbox_32"][0, i] = [0.5, 0.5, np.log(4), np.log(5)]
    f, = faces.decode(out, 0.7)
    assert f.score == pytest.approx(0.9) and np.allclose(f.box, [7.5 * 32 - 64, 5.5 * 32 - 80, 128, 160]) and np.allclose(f.points, [7 * 32, 5 * 32])

    def face(x, y, w, h, s):
        return faces.Face(np.array([x, y, w, h], float), np.zeros((5, 2)), s)

    kept = faces.best([face(10, 10, 50, 50, 0.8), face(12, 11, 50, 50, 0.9), face(10, 10, 25, 50, 0.95), face(200, 10, 40, 40, 0.7)])
    assert [k.score for k in kept] == [0.95, 0.7]  # one per face, a half face of a quarter's edge included


def test_areas():
    assert faces.areas(600, 400, True) == [(0, 0, 600, 400)]
    a = faces.areas(1600, 1000, True)
    assert len(a) == 5 and a[-1] == (640, 400, 1600, 1000)
    assert len(faces.areas(1600, 1000, False)) == 1


def test_a_face_at_a_quarters_edge_counts_once():
    size = (1000, 1000)
    # What the detector said about one face at (570..630, 370..460): parts in three quarters, all of it in one.
    said = {
        (0, 0, 600, 600): (570, 370, 31, 90, 0.95),
        (0, 400, 600, 1000): (570, 400, 30, 60, 0.75),
        (400, 400, 1000, 1000): (572, 401, 56, 60, 0.78),
        (400, 0, 1000, 600): (570, 370, 60, 90, 0.9),
        (0, 0, 1000, 1000): (0, 900, 100, 100, 0.8),  # at the picture's own edge: whole
    }
    assert set(said) == set(faces.areas(*size, True))

    def kept(areas):
        found = []
        for area in areas:
            *box, score = said[area]
            box = np.array(box, float)
            found.append(faces.Face(box, np.zeros((5, 2)), score, cut=faces.cut_off(box, area, *size)))
        return sorted(f.score for f in faces.best(found))

    assert kept(said) == [0.8, 0.9]
    # Nobody saw all of it: a part is better than nothing.
    assert kept([(0, 0, 600, 600)]) == [0.95]
    # Nearly all of a face, seen larger and more surely in a quarter, stays before the whole one.
    said = {(0, 0, 600, 600): (300, 300, 300, 290, 0.9), (0, 0, 1000, 1000): (300, 300, 320, 300, 0.8)}
    assert kept(said) == [0.9]


def test_grouping_score():
    v = np.eye(8)[[0, 0, 0, 1, 1, 1, 2]].astype(float)
    who = np.array([0, 0, 0, 1, 1, 1, 2])
    label = bench.group(v, 0.4)
    assert list(label) == [0, 0, 0, 1, 1, 1, -1]
    assert bench.score(label, who) == (1.0, 1.0)
    assert bench.score(np.zeros(7, int), who)[1] < 0.5


# --- titles ---


def test_clean():
    good = describe.clean(json.dumps({"title": ' „low  tide.“ ', "description": "A\nbeach.", "tags": ["Sea", "sea", "", 5, "Boat"]}))
    assert good == {"title": "Low tide", "description": "A beach.", "tags": ["sea", "boat"]}
    for bad in ("", "{", "[]", "{}", '{"title": ""}', '{"title": 3}', '{"title": "."}'):
        with pytest.raises(describe.OllamaError):
            describe.clean(bad)


def test_prompt_tells_only_what_is_known():
    p = describe.prompt("de", {"date": "1987", "people": ""})
    assert p.startswith("Du hilfst") and "Datum: 1987" in p and "Personen" not in p
    assert "What is known" not in describe.prompt("en", {})
    assert set(describe.PROMPTS) == set(describe.KNOWN)


def test_whole_size():
    gb = 10**9
    assert describe.whole_size(3 * gb, int(3.3 * gb)) == 3 * gb  # all of it reported
    assert describe.whole_size(int(3.4 * gb), 15 * gb) == 15 * gb  # most of it only mapped
    assert describe.whole_size(0, 0) == 0


# --- HTTP ---


class FakeOllama(describe.Ollama):
    def __init__(self):
        super().__init__("http://127.0.0.1:1")
        self.asked = []

    def installed(self):
        return {"qwen3.5:4b-q4_K_M": 3_300_000_000}

    def release(self):
        pass

    def describe(self, rt, m, im, **kw):
        self.asked.append((m.id, im.size, kw))
        return {"title": "Low tide", "description": "", "tags": [], "ms": 5}


@pytest.fixture
def http(tmp_path):
    ollama = FakeOllama()
    s = service.Service(Runtime(tmp_path), ollama)
    server = ThreadingHTTPServer(("127.0.0.1", 0), service.handler(s))
    threading.Thread(target=server.serve_forever, daemon=True).start()

    def call(path, body=None, kind="application/json"):
        data = json.dumps(body).encode() if isinstance(body, dict) else body
        req = urllib.request.Request(f"http://127.0.0.1:{server.server_port}{path}", data=data, headers={"Content-Type": kind})
        try:
            with urllib.request.urlopen(req) as r:
                return r.status, json.load(r)
        except urllib.error.HTTPError as e:
            return e.code, json.load(e)

    call.ollama, call.service = ollama, s
    yield call
    server.shutdown()


def test_info(http):
    status, info = http("/v1/info")
    by_id = {m["id"]: m for m in info["models"]}
    assert status == 200 and set(by_id) == {m.id for m in models.ALL if not m.restricted}
    assert by_id["qwen3.5-4b"]["installed"] and not by_id["siglip2-base"]["installed"]
    assert by_id["yunet-sface"]["max_distance"] > 0


def test_refusals(http):
    pic = jpeg()
    for path, body, kind, want in [
        ("/v1/embed?model=nope", pic, "image/jpeg", (404, "unknown_model")),
        ("/v1/embed?model=yunet-sface", pic, "image/jpeg", (404, "unknown_model")),
        ("/v1/embed?model=siglip2-base", pic, "image/jpeg", (409, "not_installed")),
        ("/v1/describe", {"model": "qwen3.5-9b"}, "application/json", (409, "not_installed")),
        ("/v1/describe", {"model": "qwen3.5-4b", "language": "xx"}, "application/json", (400, "invalid_request")),
        ("/v1/describe", {"model": "qwen3.5-4b", "image": "%%"}, "application/json", (400, "invalid_request")),
        ("/v1/describe", {"model": "qwen3.5-4b", "image": base64.b64encode(b"x").decode()}, "application/json", (400, "invalid_request")),
        ("/v1/describe", b"[]", "application/json", (400, "invalid_request")),
        ("/v2/embed", pic, "image/jpeg", (404, "not_found")),
    ]:
        status, answer = http(path, body, kind)
        assert (status, answer["error"]["code"]) == want, path


def test_describe(http):
    body = {"model": "qwen3.5-4b", "image": base64.b64encode(jpeg()).decode(), "language": "de", "longest": 9999, "facts": {"date": " 1987\n", "people": "", "secret": "x"}}
    status, d = http("/v1/describe", body)
    assert status == 200 and d["title"] == "Low tide" and d["version"] == "qwen3.5:4b-q4_K_M"
    model, size, kw = http.ollama.asked[0]
    assert size == (320, 200) and kw["facts"] == {"date": "1987"} and kw["longest"] == 1600 and kw["language"] == "de"


def test_restricted_models_are_hidden_and_refused(http, monkeypatch):
    m = models.Model("research", models.FACES, "R", "research only", 2, "", restricted=True, sources=(models.Source("r", "r/r", "0" * 40, ("x",)),))
    monkeypatch.setattr(models, "ALL", (*models.ALL, m))
    monkeypatch.setitem(models.BY_ID, m.id, m)
    assert "research" not in {x["id"] for x in http("/v1/info")[1]["models"]}
    assert http("/v1/faces?model=research", jpeg(), "image/jpeg")[0] == 403


def test_only_private_addresses():
    assert all(service.private(h) for h in ("127.0.0.1", "192.168.1.4", "100.64.0.10", "::1"))
    assert not any(service.private(h) for h in ("0.0.0.0", "::", "8.8.8.8", "localhost", ""))


def test_devices(tmp_path):
    rt = Runtime(tmp_path)
    assert rt.device(CPU) == CPU
    if not rt.has_cuda:
        assert rt.device("cuda") == CPU
