# Qmember — Owner feedback

_Generated from `FEEDBACK.json` by the kickoff review site (`site/server.py`)._
_This file is the input for the next working session: it contains the owner's_
_answers to `OPEN-QUESTIONS.md` and inline annotations on the kickoff docs._

## General notes

2026-10-31 — owner direction on printed codes and sharing (given in chat after the three-way review round; recorded verbatim in substance, not as answers to numbered questions):

- A printed QR code must contain a real, shareable link — "like a Dropbox link" — that anyone can open in a browser without installing or registering an app. An app-only scheme is rejected: it would make the app a requirement for everyone.
- The slug inside the code must be the true, self-sufficient identifier. The owner's app (and people the owner grants app access) should be able to read any printed code, ignore the domain part, and find the data again — even if the printed domain no longer works. The domain in the QR code is a "best guess" address that a browser can use while it lives.
- Separately, the owner wants to create share links for other people from the app. These may use any domain or host (e.g. a home server's public URL now, a cloud-hosted domain later), may change over time, and are not guaranteed to keep working.
- The owner raised printing codes before a permanent domain exists ("may or may not have a domain depending on if I have one yet") — recorded as an open question (#20), not as a decision.
- The owner asked what a slug should contain — opaque gibberish or a semantic/dated key — and noted it is a decision still to be made (open question #19).
- The owner questioned the "domain ≤ 9 characters" finding (QR codes hold far more data); clarified in ADR 0003 as a label-size trade-off, not a limit.

Folded into ADR 0020 (proposed, owner direction 2026-10-31) and the amendments listed in STATUS.md (2026-10-31).

## Answers to open questions

_None yet._

## Annotations on documents

_None yet._

