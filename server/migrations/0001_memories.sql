-- The memory index: a cache of the sidecars, rebuildable by `qmember reindex`
-- (ADR 0005). The sidecar stays the system of record, link state included.
CREATE TABLE memories (
    id                    TEXT PRIMARY KEY NOT NULL, -- ULID, equals the directory name
    slug                  TEXT NOT NULL,             -- canonical form, with hyphen
    slug_key              TEXT NOT NULL UNIQUE,      -- the 21 symbols a lookup uses
    sha256                TEXT NOT NULL,
    dir                   TEXT NOT NULL,             -- relative to the data root
    kind                  TEXT NOT NULL,
    recorded_at           TEXT,
    recorded_at_precision TEXT NOT NULL,
    title                 TEXT NOT NULL,
    link_state            TEXT NOT NULL,             -- cache; the sidecar decides
    sidecar               TEXT NOT NULL              -- the sidecar JSON as last written
) STRICT;

CREATE INDEX memories_sha256 ON memories (sha256);
