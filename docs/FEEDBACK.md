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

2026-12-12 — owner direction on process, hosting and portability (given in chat):

- Work continues on the planning branch (plan/review-round-1) until the open decisions needed before implementation are settled. Then one pull request carries everything from planning that should persist into main; implementation happens on separate branches from there.
- Exploration branches may be deleted if they hold nothing that is not already in the plan (verified identical; deleted). General branch cleanup wanted (master renamed to main).
- The server will first be hosted (at least for testing) on this Ubuntu machine, which is limited in resources and disk space. The whole homelab is planned to move to a proper NAS later, so portability of the system and its data is a real concern and should shape the architecture (ADR 0022).
- Start with a development state: the server runs from source, and an Android app can connect to it. Refinement follows. CI, maybe CI/CD, production-like deployment with a clean install and update path, and data export/import come later.

2026-12-13 — owner direction on testing with the family (given in chat after M1 slice 2; recorded in substance):

- Phones should authenticate with a token or key exchange that is simple to set up: an invite link someone opens with the app, or a token they enter, that sets everything up for them.
- On the LAN there will be no HTTPS at first, and nothing should fail because of that during development. Servers on a LAN or NetBird IP address with a port should be usable directly without HTTPS.
- Permanent URLs, slugs and printed codes can come later; the final domain isn't known yet. The priority is to try uploading, organising, browsing and viewing in the app and refine the user experience.
- Answers to the follow-up questions: invite link + per-phone token (not key pairs); members see their own uploads plus albums shared with them; the native background uploader comes first; development moves to another machine once this planning step is merged into main on GitHub. Recorded in ADR 0023.

## Answers to open questions

### Q4. GitHub repository visibility (server and app)
**Status:** answered · _updated 2026-12-12_

Public — this is a good project to start publishing with. Condition: secret cleansing and protection must actually be in place before the first push (not just planned). Implemented on plan/review-round-1: gitleaks config + pre-commit hook (fail-closed) + CI secret scan pinned by digest; full-history scan with the project config clean (17 commits); the hook verified to refuse a commit with a staged keystore. Remaining before the first push: the publishing checklist in ENGINEERING.md §4 (author email / history rewrite decision, GitHub push protection + branch protection when the repo is created).

### Q12. Is there a second uploader (e.g. spouse)?
**Status:** answered · _updated 2026-12-13_

Yes: family members, invited with a link that sets up the app ("creating an invite link that somebody can open with the app or a token they can enter in the app"). Each member sees their own uploads plus the albums shared with them. Recorded in ADR 0023.

### Q13. Accept Go on the server (Kotlin stays on Android)?
**Status:** answered · _updated 2026-12-12_

Server and Android app must be independent of each other in tech stack and language; choose what is adequate for each. Go for the server is fine (ADR 0004, accepted). For the app: strongly wants a way to update the app (logic/UI) without reinstalling it — e.g. React Native's over-the-air updates or a wrapped web UI — while staying secure, because the app needs file-system access and camera/microphone. Owner is not an Android expert; the architect picks the stack (ADR 0021).

### Q18. License
**Status:** answered · _updated 2026-12-12_

Must stay open source; no strong preference on details. Apache-2.0 is fine. LICENSE added.

### Q19. What is a slug — opaque or meaningful?
**Status:** answered · _updated 2026-12-12_

Keep a readable part: the date (year, month, day) followed by an auto-generated identifier that fits the character budget and leaves enough room for individual references. Not worried about the date leaking or making codes guessable, as long as the generated part tells nothing. Architect to design the length against how many memories one system holds and what is feasible to print. Result: YYYYMMDD- + 12 random Crockford base32 chars (60 bits) + 1 check char (ADR 0003, accepted).

### Q25. Confirm the app stack: React Native + Expo with signed, self-hosted OTA updates (ADR 0021)?
**Status:** answered · _updated 2026-12-13_

(a) as ADR 0021: "the app stack is probably good enough". Also approved: rewrite the never-pushed history once (personal e-mail -> GitHub noreply address) before the first push.

### Q26. Permanent names: GitHub repository, Go module path, Android application ID?
**Status:** answered · _updated 2026-12-13_

(a) keep the defaults: "The names are fine I think." Create the public repository, push, configure CI and GitHub settings, and add a workflow where a pull request to main builds the app (alternative: ADB deployment to the owner's phone). Then continue with the next stages.

## Annotations on documents

_None yet._

