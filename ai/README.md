# qmember-ai: the optional processing service

Search by meaning, faces, and drafted titles for a Qmember server
([ADR 0027](../docs/architecture/decisions/0027-processing-service-and-models.md)). It is stateless:
it gets a picture or a sentence, runs a model on it and answers. What is processed, for whom, and what
is kept is decided by the Go server ([api.md §3.17](../docs/architecture/api.md)). Without it Qmember
works as before.

- **ONNX Runtime** runs the models for search and faces, on an NVIDIA card or on the processor.
- **[Ollama](https://ollama.com)** runs the vision-language models that draft titles.
- No PyTorch: the Python environment is about 3.5 GB with CUDA's libraries, a few hundred MB without.

## Run it

Needs Linux (or WSL 2), [uv](https://docs.astral.sh/uv/) and Ollama. For the card: an NVIDIA driver
from 525 on. ONNX Runtime is held at 1.26, the last version for CUDA 12; later ones need a driver from
580 on.

```sh
cd ai
uv sync --extra cuda          # or: --extra cpu
export QMEMBER_AI_MODELS=~/qmember-models   # default ~/.cache/qmember-ai
uv run --no-sync python -m qmember_ai list
uv run --no-sync python -m qmember_ai fetch siglip2-base yunet-sface qwen3.5-4b
uv run --no-sync python -m qmember_ai serve --listen 127.0.0.1:8795
```

Then `ai_url = "http://127.0.0.1:8795"` in the data root's `config/config.toml`, restart the server,
and switch it on in the app: **You and your server → What the server recognises**. Everything is off
until then.

The service has no password. It refuses to listen on a public or wildcard address; between two
machines, use the overlay network (NetBird). It writes no picture, no search and no name into its log.

Start Ollama with these, or a large model gets slower with every title:

```sh
export LLAMA_ARG_CACHE_RAM=0 LLAMA_ARG_CTX_CHECKPOINTS=0   # don't keep old prompts, up to 8 GB of them
export OLLAMA_NUM_PARALLEL=1 OLLAMA_MAX_LOADED_MODELS=1
```

## Models

`python -m qmember_ai list` shows them all; `qmember_ai/models.py` has their sources, pinned
revisions and licences. All of them may be used and shipped freely (MIT, Apache-2.0). A model whose
licence allows research only is marked `restricted`; it is hidden unless the service was started with
`--allow-restricted`. There is none at present.

Adding one: an entry in `models.py`. For search it needs an ONNX export with a picture and a text
model; for faces a recogniser with a 112 × 112 input; for titles anything Ollama runs that sees
pictures. The app shows it by itself.

On a small card only one large model fits at a time. The service makes room by itself: a title takes
search and faces off the card, and the other way round. Searching runs on the processor, so
nobody waits for a title that is being written.

## Measure

`qmember_ai/measured.json` is what the app shows under **Compare models → Speed**. To measure your
own machine:

```sh
uv run --no-sync python -m qmember_ai bench --sets ~/sets --machine "RTX 3060 Laptop, 6 GB" siglip2-base siglip2-so400m
```

`~/sets` holds two public sets, never committed:

- `xm/`: [Crossmodal-3600](https://google.github.io/crossmodal-3600/) (photos CC BY 2.0,
  captions CC BY 4.0): `images.tgz` and `captions.zip`, unpacked;
- `lfw/`: [Labeled Faces in the Wild](https://vis-www.cs.umass.edu/lfw/), unpacked.

`bench.py` says what each number means.

## Test

```sh
uv sync --extra cpu && uv run --no-sync pytest
```

The tests need neither a model nor a card.
