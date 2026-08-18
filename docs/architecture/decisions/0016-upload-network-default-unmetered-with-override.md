# ADR 0016: Upload network default — unmetered, with an explicit per-item mobile override (conflict resolution)

**Status:** proposed

## Context

`backend-stack.md` §7 contradicted itself: it recommended an UNMETERED WorkManager constraint
*and* justified resumable uploads with "a large video uploaded over mobile data from a garden
will fail". A 20-minute clip is ~1.2 GB at 1080p and ~7 GB at 4K — silently spending that on
a metered plan is unacceptable, but blocking the garden interview upload defeats the
justification. `android-app.md` §4.4 resolved it.

## Decision

Default constraint is **unmetered (Wi-Fi)**. Every queued item offers an explicit **"upload
now over mobile data"** action that shows the estimated size before confirming. A global
"any network" setting exists for owners with large data plans. Unreachability (tunnel down)
is always "queued", never an error.

## Consequences

- The garden clip is queued safely by default and uploadable immediately on demand, with
  informed consent about size.
- The server sees uploads in bursts (Wi-Fi arrival); tus resume (ADR 0008) makes the mobile
  path safe when chosen.
