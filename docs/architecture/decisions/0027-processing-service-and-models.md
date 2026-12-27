# ADR 0027: The processing service, its models, and comparing them

**Status:** proposed 2026-12-26, built on the branch `feat/local-ai-comparison`. It settles ADR 0026 §5
for three tasks: search by meaning, faces, drafted titles. The owner asked for a first version of these on
the machine at hand (RTX 3060 Laptop, 6 GB) that would also run on an RTX 3050, and for a way to compare
models in the app, to see what a better graphics card is worth.

## Context

ADR 0026 §5 fixed the shape: a separate, stateless service; tasks instead of products; results stored
per item, task and model; three levels of switches; nothing saved until somebody accepts it. It left
open how the service is built, which models it runs, and the licence question for faces (§9).

The order of work in ADR 0026 has the library before processing. Processing works on memories for now;
the tables are keyed by the item's ULID, which survives promoting, so the library can use them as they are.

## Decisions

### 1. The service is a small Python program next to Ollama

`ai/`: ONNX Runtime for search and faces, Ollama for the models that write. The HTTP side is the
standard library; four direct dependencies. **No PyTorch:** it would add several gigabytes for models that
exist as ONNX files. It holds no data and no accounts, listens on private addresses only and logs neither
pictures' names nor what somebody searched for.

- *Go calling the models itself* would need cgo and CUDA in the server binary, against ADR 0004.
- *Immich's machine-learning container* does search and faces well, but it is AGPL, has no title task, and
  its default face model isn't licensed for us (§3).

### 2. The server keeps everything

- `ai_url` in the config names the service; empty means the feature doesn't exist. Only an IP address on
  this machine or in a private network is accepted, because the pictures go there.
- Migration 0005: settings, results per memory, task and model, faces, drafts with their verdicts.
  All of it can be computed again, except the settings and verdicts.
- One background goroutine, one picture at a time, no queue: what has no result for a wanted model is
  the work list. A title somebody waits for goes first.
- Search compares the words' numbers with every visible picture's in memory, as measured in ADR 0026.
- **Visibility** (api.md §3.9) is applied to the results of every request, not to what is stored.

### 3. Faces: consent, and models we may ship

- **Each member decides for their own uploads, and the default is no.** Switching off deletes the
  faces found. If two members uploaded the same file, both must agree.
- **InsightFace's models are not used.** The project makes them available for non-commercial research
  only, and the permission it gave Immich doesn't extend to others. This closes ADR 0026 §9's open question for now:
  YuNet (MIT) finds faces; SFace or AuraFace (both Apache-2.0) tells them apart.
- Faces are grouped by density (ADR 0026: at least 3 faces; the distance is the model's own, adjustable).
  A name somebody gave holds two look-alikes apart.
- **A name is a file:** `people/<ULID>/person.json` records which face in which picture, by place and
  not by a model's numbers, so names outlive every model and show how well a new one does.

### 4. Titles are suggestions

A draft becomes the title only when somebody takes it, and `memory.json` then notes the model
(`title_origin`) until somebody writes the title by hand. The model is told the date, people, place and
albums the asking person can see; it is told not to invent any. Each language has its own prompt: asked in
English for German titles, a small model dropped the capitals and garbled words.

### 5. Models are compared on one's own pictures

- **Several models may look at everything.** One is in use, the others are compared. The app asks all of
  them the same question and shows the answers side by side.
- **Quality needs no second machine.** A model too large for the card runs partly on the processor. Its answers are those of the larger card, so what a 24 GB card would write can be read today.
- **Counted, not felt:** for search, how often the right one of 1,000 photos comes first for a caption, in English and
  German; for faces, how many of a person's photos are found, and *mistakes* that show without anybody
  checking (one person twice in one picture); for titles, which ones the family took.
- `ai/qmember_ai/measured.json` holds the benchmark; the app shows it next to the times on one's own
  pictures.

### 6. What was measured (2026-12-27)

On an RTX 3060 Laptop with 6 GB, next to an i5-12500H, in WSL 2. "Without" is the processor alone.

**Search by meaning:** how often the right one of 1,000 photos came first for its caption. Differences
below 2 points mean nothing.

| Model | English | German | With the card | Without | Video memory |
|---|---|---|---|---|---|
| CLIP ViT-B/32 (2021) | 42% | 13% | 8 ms | 42 ms | 0.3 GB |
| **SigLIP 2 base** (default) | 47% | 56% | 8 ms | 133 ms | 0.4 GB |
| SigLIP 2 So400m | 47% | 58% | 53 ms | 1.6 s | 1.3 GB |
| SigLIP 2 giant (4-bit) | 45% | 56% | 237 ms | 3.5 s | 1.4 GB |

**Faces:** how many of 551 photos of 60 people ended up with their person, among 300 strangers. Neither model put two
people together at its own distance.

| Model | Portraits | Faces of 40 pixels | With the card | Without |
|---|---|---|---|---|
| **SFace** (default) | 99% | 91% | 13 ms | 32 ms |
| AuraFace | 98% | 78% | 18 ms | 121 ms |

**Drafted titles:** time per title, once the model is loaded.

| Model | With the card | Without | Memory it needs | On this 6 GB card |
|---|---|---|---|---|
| Qwen 3.5 2B | 0.8 s | 7.0 s | 1.6 GB | all of it |
| **Qwen 3.5 4B** (default) | 1.4 s | 14 s | 3.0 GB | all of it |
| Qwen 3.5 9B | 6.2 s | 26 s | 5.9 GB | 57% |
| Gemma 4 26B | 4.5 s | not measured | 15 GB | a fifth, the rest in ordinary memory |

What follows from it:

- **Search and faces don't need a better card, and hardly need one at all.** The small models are as good as the
  large ones, within what this test can tell. Without a card, 50,000 photos take about two hours for search and
  half an hour for faces, once.
- **Titles are where the card counts:** four to ten times faster, and larger models see and write better.
- **The wording of the prompt matters as much as the size of the model.** Asked for what somebody would write "by
  hand", the 2B called German landscapes "Handzeichnung"; asked for a caption, it was usable. What stays is that
  the small ones invent: told not to, the 2B still saw a "family" and the 4B named a mountain range. The 9B didn't,
  in the few pictures looked at. This is why a title is only ever proposed.
- **Memory decides, not the model number of the card.** The 4B was checked to fit with only 3.8 GB free, so
  also on a 4 GB card. The 9B needs a card with 8 GB: a desktop RTX 3050 with 8 GB holds all of it, this RTX 3060
  Laptop doesn't.
- **Ordinary memory counts as well.** Gemma 4 26B was picked to show what a 24 GB card would write. It uses only a
  part of itself for each word (mixture of experts), so with 15 GB of free memory next to this 6 GB card it is
  faster than the 9B. The first title takes longer, because the server reads 15 GB from the disk.
- **It has to stay free, though.** `llama-server`, which Ollama starts, keeps old prompts in memory, up to 8 GB.
  In a run of many titles that pushed Gemma out, and a title went from 7 to 40 seconds. Titles are asked once, so
  it is switched off (`ai/README.md`); then 56 titles in a row took a steady 5 seconds each.
- **Half precision has to be checked per model.** SigLIP 2 giant gave nonsense for some pictures in half
  precision on the card (0.3 instead of 1.0 alike with the exact result), which looked like a bad model until it was compared.

**First run on real family pictures** (56, with a child from birth to nearly two):

- Search: of 20 things looked for, the right picture came first in German for CLIP 6 times, base 14, So400m 17,
  giant 18; in English 14, 19, 17, 19. With so few this is a hint, not a measurement: So400m may be worth it for
  German, at no cost that matters with a card.
- Faces: both models kept the child in one group from the first weeks on, and by eye mixed no two people in
  a group of three or more (SFace did in one of two). A face cut by two of the detector's quarters had counted twice; the benchmark's pictures are too
  small to be looked at in quarters, so it hadn't shown.
- Titles in German: the 2B and the 4B make mistakes of grammar, and the 2B now and then writes a Chinese word. The
  9B and Gemma write properly, and see more of what is special in a picture.

## Consequences

- A second runtime (Python) to keep up to date, apart from the server: it may be off, broken or years
  old, and nothing but these three features is missing.
- ONNX Runtime stays at 1.26 until the driver is 580 or newer (CUDA 13).
- Grouping compares every face with every other on each request. That is fine for some thousands of
  faces; the library (ADR 0026 step 2) will need it to be kept and extended step by step.
- Still open: text in pictures; what looks alike as a filter; categories; one search over words and meaning
  together; a cloud provider per task.
- To change with it: api.md §3.17, sidecar-schema §1 (`title_origin`) and §3.2 (`person.json`).
