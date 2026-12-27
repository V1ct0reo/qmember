"""The models that can be compared, with their source, licence and what they need.

Every file is pinned to a revision, so the same id always means the same weights. `needs_gb` is
the video memory a card must have to run the model entirely on it, next to a desktop.
"""

from __future__ import annotations

from dataclasses import dataclass, field

EMBED, FACES, DESCRIBE = "embed", "faces", "describe"


@dataclass(frozen=True)
class Source:
    """Files of one Hugging Face repository at one revision."""

    folder: str
    repo: str
    revision: str
    files: tuple[str, ...]


@dataclass(frozen=True)
class Model:
    id: str
    task: str
    name: str
    licence: str
    needs_gb: int
    note: str
    sources: tuple[Source, ...] = ()
    #: Ollama's name for a model that Ollama runs.
    ollama: str = ""
    #: Not for Qmember as it is shipped: the licence allows research only. Off unless asked for.
    restricted: bool = False
    config: dict = field(default_factory=dict)

    @property
    def version(self) -> str:
        """What results are recorded under: other weights are another version."""
        if self.ollama:
            return self.ollama
        steps = [_FACE_STEPS] if self.task == FACES else []
        return "+".join([s.revision[:8] for s in self.sources] + steps)


_CLIP_FILES = (
    "tokenizer.json",
    "onnx/vision_model_fp16.onnx",
    "onnx/text_model_fp16.onnx",
)
_SIGLIP = {"mean": 0.5, "std": 0.5, "context": 64, "pad": 0, "crop": False, "lower": True}

#: Counts up when faces are found or cut out in another way, so that servers look again.
_FACE_STEPS = "3"

_YUNET = Source(
    "yunet", "opencv/face_detection_yunet", "3cc26e7f1014a5ee5d74a42acee58bafc9d0a310",
    ("face_detection_yunet_2023mar.onnx",),
)

ALL: tuple[Model, ...] = (
    # Search by meaning: a picture and a sentence become points in the same space.
    Model(
        "clip-vit-b32", EMBED, "CLIP ViT-B/32", "MIT", 2,
        "OpenAI's model of 2021. The yardstick; understands English only.",
        (Source("clip-vit-b32", "Xenova/clip-vit-base-patch32", "6b7c523703ae26e39be4b03774966f8571c7f523", _CLIP_FILES),),
        config={"size": 224, "context": 77, "pad": 49407, "crop": True, "lower": False,
                "mean": (0.48145466, 0.4578275, 0.40821073), "std": (0.26862954, 0.26130258, 0.27577711)},
    ),
    Model(
        "siglip2-base", EMBED, "SigLIP 2 base", "Apache-2.0", 2,
        "Small, many languages, quick even without a graphics card.",
        (Source("siglip2-base", "onnx-community/siglip2-base-patch16-224-ONNX", "dedd1e35000301332db9d8d769b3c0f9d5af72ad", _CLIP_FILES),),
        config={"size": 224, **_SIGLIP},
    ),
    Model(
        "siglip2-so400m", EMBED, "SigLIP 2 So400m", "Apache-2.0", 4,
        "Looks at finer detail (384 pixels), many languages. Measured hardly better than base.",
        (Source("siglip2-so400m", "onnx-community/siglip2-so400m-patch16-384-ONNX", "29f74e673c298fd07482d8e20138179282001eb7", _CLIP_FILES),),
        config={"size": 384, **_SIGLIP},
    ),
    Model(
        "siglip2-giant", EMBED, "SigLIP 2 giant", "Apache-2.0", 4,
        "The largest of the family, in 4 bits. Measured no better than base, thirty times slower.",
        (Source("siglip2-giant", "onnx-community/siglip2-giant-opt-patch16-384-ONNX", "5eb77343667e0bd747a4aea8a59746184c3d50a4",
                ("tokenizer.json", "onnx/vision_model_q4.onnx", "onnx/text_model_fp16.onnx")),),
        # Not half precision: this model's numbers grow beyond it, and some pictures come out as nonsense
        # (0.3 instead of 1.0 alike with the exact result). The 4-bit file calculates in full precision.
        config={"size": 384, **_SIGLIP, "vision": "onnx/vision_model_q4.onnx"},
    ),
    # Faces: found by a detector, then described by numbers that are close for the same person.
    Model(
        "yunet-sface", FACES, "SFace", "Apache-2.0", 2,
        "Tiny and quick, and the better one for the small faces of group photos.",
        (_YUNET, Source("sface", "opencv/face_recognition_sface", "3d7082438a6e4551e840c9b2bb60b71e8da4b524",
                        ("face_recognition_sface_2021dec.onnx",))),
        config={"mean": 0.0, "std": 1.0, "rgb": True, "max_distance": 0.47},
    ),
    Model(
        "yunet-auraface", FACES, "AuraFace", "Apache-2.0", 2,
        "Five times larger. As good on portraits, misses more small faces.",
        (_YUNET, Source("auraface", "fal/AuraFace-v1", "af6d057c9b0ec4071d4c49c80e3539258798b609", ("glintr100.onnx",))),
        config={"mean": 127.5, "std": 127.5, "rgb": True, "max_distance": 0.52},
    ),
    # Drafted titles: small vision-language models, run by Ollama.
    Model(
        "qwen3.5-2b", DESCRIBE, "Qwen 3.5 2B", "Apache-2.0", 4,
        "The smallest that writes usable titles.", ollama="qwen3.5:2b-q4_K_M",
    ),
    Model(
        "qwen3.5-4b", DESCRIBE, "Qwen 3.5 4B", "Apache-2.0", 4,
        "Takes 3 GB, so it fits even a 4 GB card. Good in English, sometimes odd in German.", ollama="qwen3.5:4b-q4_K_M",
    ),
    Model(
        "qwen3.5-9b", DESCRIBE, "Qwen 3.5 9B", "Apache-2.0", 8,
        "Needs a card with 8 GB; on a smaller one part of it runs on the processor. Reads writing in pictures.",
        ollama="qwen3.5:9b-q4_K_M",
    ),
    Model(
        "gemma4-26b", DESCRIBE, "Gemma 4 26B", "Apache-2.0", 24,
        "Made for a 24 GB card, but it also runs on 6 GB with 16 GB of free memory next to it, faster than the 9B.",
        ollama="gemma4:26b-a4b-it-qat",
    ),
)

BY_ID = {m.id: m for m in ALL}


def get(model_id: str, task: str) -> Model:
    m = BY_ID.get(model_id)
    if m is None or m.task != task:
        raise KeyError(model_id)
    return m
