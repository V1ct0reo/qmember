# ADR 0019: Confidentiality at rest — an explicit decision per storage location

**Status:** proposed (revision pass 2026-08-18; plain-disk choice remains with the owner —
OPEN-QUESTIONS #6)

## Context

Before this revision, "encrypt" appeared in the architecture only as restic's built-in
property. That left four undecided-by-omission facts: (1) the live box stores the whole
archive in plaintext, and burglary of a home server is more probable than remote compromise
of a GET-only Go binary; (2) over 20 years a mirror sheds several disks (RMA, e-waste), each
leaving the house with family video on it, and only the old *box* wipe was covered;
(3) OPEN-QUESTIONS #6 framed the plain-file disk as unencrypted-vs-LUKS-with-remote-key, a
false dichotomy; (4) 01-context §3 placed the sealed restic-password envelope at the
relative's house — the same household as the plain-file disk — while ADR 0011 said "a
different building": one burglary would have yielded both the plain copy and the key to every
encrypted repo.

## Decision

One line per location; every line is a decision, including the accepted risks.

| Location | Decision |
|---|---|
| **Live box (mirror)** | **LUKS on both mirror members, key sealed in the TPM** (`systemd-cryptenroll --tpm2-device=auto`). Unattended reboots keep working (the reboot window in ADR 0012 is preserved), while a stolen or RMA'd disk is ciphertext. Recovery passphrase printed in the succession envelope; the annual drill tests unlocking with it on the scratch box. If the box has no TPM, the fallback is plaintext-accepted-in-writing: "unattended reboot beats theft confidentiality", recorded here so it is a choice, not an omission. |
| **Local USB restic disk** | restic's own encryption; no additional layer. |
| **Cloud repo (Storage Box)** | restic's own encryption; the provider never sees plaintext. |
| **Plain-file disk at relative's** | Owner decision, OPEN-QUESTIONS #6 — recommended option (c): LUKS with the passphrase printed on paper **inside the disk's own case**, plus in `ARCHIVE-README.txt` and the succession envelope. Recoverability costs one documented `cryptsetup open`; casual loss, resale, and "it became a household spare" are defeated. Unencrypted (a) remains acceptable if the household is trusted and the owner prefers zero ceremony for the 2046 reader. |
| **Succession envelope** | Plaintext by design (it *is* the key material) — therefore stored in a **third location**: not on the box, not in the same household as the plain-file disk. 01-context §3 is corrected accordingly. Contents: restic password + repo URL + restore command, registrar + account + payment method + domain expiry date, LUKS recovery passphrases, Android keystore password, root password for the physical console. Verified annually (existing ritual). |

- **Failed-disk disposal is an ops procedure, not an improvisation:** a replaced mirror
  member is either destroyed or `cryptsetup luksErase`'d before leaving the house; with LUKS
  in place, a dead disk that cannot be wiped is safe anyway. Added to the ops calendar
  alongside the existing old-box wipe in flow (e).
- No backup leg is confidentiality-safe against a compromised live host except the two
  offline ones (unplugged USB, plain disk) — stated here so nobody reads restic encryption as
  host-compromise protection. (Containment of *destruction* is ADR 0011's job.)

## Consequences

- One more secret class in the envelope (LUKS passphrases) — the envelope-verification ritual
  already exists and now covers it.
- TPM-sealed LUKS adds one provisioning step and one drill assertion; it adds **zero**
  steady-state ops burden, which is why it beats passphrase-at-boot (which would break
  unattended reboots and thus ADR 0012).
- Rejected: encrypting sidecars/media at the application layer — it would destroy the
  "readable with a file manager in 2046" property that the whole recovery story rests on.
  Disk-level encryption with documented, physically co-located keys is the deliberate
  compromise.
