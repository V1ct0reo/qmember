-- The sheet in progress and the print index (ADR 0025; api.md §3.15, §3.16).

-- Each member's sheet of labels to print, the same on all of their phones.
-- SQLite only, like auth material: `qmember reindex` keeps it, and losing it
-- loses a list, never a memory.
CREATE TABLE member_sheets (
    member     TEXT PRIMARY KEY NOT NULL REFERENCES members (handle),
    sheet      TEXT NOT NULL,   -- JSON as in api.md §3.15
    updated_at INTEGER NOT NULL -- Unix seconds
) STRICT;

-- The print runs: a cache of labels/batches/<ULID>/print.json, rebuildable by
-- `qmember reindex` (ADR 0005), like group_index.
CREATE TABLE print_index (
    id      TEXT PRIMARY KEY NOT NULL, -- ULID, equals the directory name
    sidecar TEXT NOT NULL              -- print.json as last written
) STRICT;
