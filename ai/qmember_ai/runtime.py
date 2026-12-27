"""ONNX Runtime sessions: loaded on first use, a few kept, one run at a time."""

from __future__ import annotations

import os
import subprocess
import threading
import time
from collections import OrderedDict
from dataclasses import dataclass
from pathlib import Path

import onnxruntime as ort

CPU, CUDA = "cpu", "cuda"


def _preload() -> bool:
    """CUDA's libraries come as Python packages; ONNX Runtime has to be told to load them."""
    if "CUDAExecutionProvider" not in ort.get_available_providers():
        return False
    try:
        ort.preload_dlls()
        return gpu() is not None
    except Exception:  # noqa: BLE001 - whatever is missing, the processor still works
        return False


@dataclass(frozen=True)
class Gpu:
    name: str
    total_mb: int
    used_mb: int


def gpu() -> Gpu | None:
    """The first NVIDIA card, or None."""
    try:
        out = subprocess.run(
            ["nvidia-smi", "--query-gpu=name,memory.total,memory.used", "--format=csv,noheader,nounits"],
            capture_output=True, text=True, timeout=10, check=True,
        ).stdout.splitlines()[0]
        name, total, used = (x.strip() for x in out.rsplit(",", 2))
        return Gpu(name, int(total), int(used))
    except (OSError, subprocess.SubprocessError, IndexError, ValueError):
        return None


class Runtime:
    """Holds the sessions. Each device has a lane that one job uses at a time, so two models never
    compete for video memory that only one of them fits into, and a search (which runs on the
    processor) never waits for a title that is being written on the card."""

    def __init__(self, models_dir: Path, keep: int = 4):
        self.models_dir = models_dir
        self.keep = keep
        self.lanes = {CPU: threading.RLock(), CUDA: threading.RLock()}
        self._sessions: dict[str, OrderedDict[str, ort.InferenceSession]] = {CPU: OrderedDict(), CUDA: OrderedDict()}
        self.has_cuda = _preload()
        #: Called before a session is loaded onto the card: makes others give theirs back.
        self.make_room = lambda: None

    def device(self, wanted: str | None) -> str:
        if wanted == CPU or not self.has_cuda:
            return CPU
        return CUDA

    def path(self, folder: str, file: str) -> Path:
        return self.models_dir / folder / file

    def session(self, folder: str, file: str, device: str) -> tuple[ort.InferenceSession, int]:
        """The session and how long loading it took now, in milliseconds (0 when it was loaded)."""
        key, loaded = f"{folder}/{file}", self._sessions[device]
        with self.lanes[device]:
            if key in loaded:
                loaded.move_to_end(key)
                return loaded[key], 0
            while len(loaded) >= self.keep:
                loaded.popitem(last=False)
            start = time.perf_counter()
            options = ort.SessionOptions()
            options.log_severity_level = 3
            if device == CPU:
                # Half the threads: the machine has other things to do.
                options.intra_op_num_threads = max(1, (os.cpu_count() or 2) // 2)
                providers: list = ["CPUExecutionProvider"]
            else:
                self.make_room()
                providers = [("CUDAExecutionProvider", {"arena_extend_strategy": "kSameAsRequested"}), "CPUExecutionProvider"]
            # This fusion looks for a node by a name it has just changed in half-precision models, and
            # the session fails (seen with ONNX Runtime 1.26 and SigLIP 2).
            session = ort.InferenceSession(str(self.path(folder, file)), options, providers=providers, disabled_optimizers=["SimplifiedLayerNormFusion"])
            if device == CUDA and "CUDAExecutionProvider" not in session.get_providers():
                raise RuntimeError("the graphics card can't be used; see the service's log")
            loaded[key] = session
            return session, round((time.perf_counter() - start) * 1000)

    def unload(self) -> None:
        """Gives the card's memory back, for a model that needs all of it."""
        with self.lanes[CUDA]:
            self._sessions[CUDA].clear()
