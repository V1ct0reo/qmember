-- Auth material (ADR 0005 "re-creatable by a human", ADR 0007, ADR 0015).
-- Unlike the memories table, nothing here can be rebuilt from the sidecars:
-- `qmember reindex` rewrites only `memories` and leaves these tables alone.
-- Losing them costs a new admin password (`qmember admin set-password`) and
-- re-pairing every phone, never a memory. They never travel on the plain-file
-- backup leg (ADR 0011), and no secret is stored in clear: passwords as
-- Argon2id, tokens, session IDs and pairing codes as SHA-256.
-- Times are Unix seconds.

-- The one admin password (single admin, ADR 0007). No row: logins are refused.
CREATE TABLE admin_password (
    id      INTEGER PRIMARY KEY NOT NULL CHECK (id = 1),
    phc     TEXT NOT NULL,     -- $argon2id$v=19$m=65536,t=3,p=2$<salt>$<key>
    set_at  INTEGER NOT NULL
) STRICT;

-- Admin browser sessions. The cookie carries the session ID; only its hash is here.
CREATE TABLE admin_sessions (
    id_sha256    TEXT PRIMARY KEY NOT NULL, -- hex SHA-256 of the cookie value
    created_at   INTEGER NOT NULL,          -- absolute expiry counts from here
    last_seen_at INTEGER NOT NULL           -- idle expiry counts from here
) STRICT;

-- The active pairing code (ADR 0015): at most one; minting a new one replaces it.
-- A used, expired or exhausted code is deleted.
CREATE TABLE pairing_code (
    id            INTEGER PRIMARY KEY NOT NULL CHECK (id = 1),
    code_sha256   TEXT NOT NULL,    -- hex SHA-256 of the 8 normalised symbols
    created_at    INTEGER NOT NULL,
    expires_at    INTEGER NOT NULL,
    attempts_left INTEGER NOT NULL  -- well-formed wrong attempts still allowed
) STRICT;

-- Paired devices (api.md §2.4). A revoked device keeps its row for the admin's
-- list; its token no longer authenticates.
CREATE TABLE devices (
    id              TEXT PRIMARY KEY NOT NULL, -- ULID
    name            TEXT NOT NULL,
    token_sha256    TEXT NOT NULL UNIQUE,      -- hex SHA-256 of the whole token, qmd_ prefix included
    paired_at       INTEGER NOT NULL,
    last_seen_at    INTEGER,
    last_user_agent TEXT,
    revoked_at      INTEGER
) STRICT;
