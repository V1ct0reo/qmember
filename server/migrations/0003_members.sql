-- Members, invites and albums (M1b, ADR 0023; api.md §3.8–§3.11).
--
-- members, invites and the new device and pairing-code columns are auth
-- material like 0002's tables: not rebuildable from the files, kept by
-- `qmember reindex`. The archive's own files name members by handle only,
-- so losing these tables loses display names and pairings, never who
-- uploaded what. group_index is the opposite: a cache of the group sidecars
-- (groups/<ULID>/group.json) that reindex rebuilds, like the memories table.
-- Times are Unix seconds.

-- People (ADR 0023 §3). A handle is unique, immutable and never reused: a
-- revoked member keeps the row, so the handle stays taken.
CREATE TABLE members (
    handle       TEXT PRIMARY KEY NOT NULL CHECK (handle GLOB '[a-z]*' AND length(handle) <= 32),
    display_name TEXT NOT NULL,
    role         TEXT NOT NULL CHECK (role IN ('owner', 'member')),
    created_at   INTEGER NOT NULL,
    revoked_at   INTEGER
) STRICT;

-- The archive's owner exists from the start; every device paired before
-- this migration belongs to them.
INSERT INTO members (handle, display_name, role, created_at)
VALUES ('owner', 'Owner', 'owner', CAST(strftime('%s', 'now') AS INTEGER));

-- The member each device belongs to. (No REFERENCES clause: SQLite can't
-- add a foreign key column with a non-null default. The store only ever
-- writes existing handles.)
ALTER TABLE devices ADD COLUMN member TEXT NOT NULL DEFAULT 'owner';
CREATE INDEX devices_member ON devices (member);

-- The member the active typed pairing code is for (default: the owner).
ALTER TABLE pairing_code ADD COLUMN member TEXT NOT NULL DEFAULT 'owner';

-- Invite links (ADR 0023 §2): single use, stored as SHA-256 only.
CREATE TABLE invites (
    id             TEXT PRIMARY KEY NOT NULL,      -- ULID, for the admin page's list
    token_sha256   TEXT NOT NULL UNIQUE,           -- hex SHA-256 of the whole token, qmi_ prefix included
    member         TEXT NOT NULL REFERENCES members (handle),
    created_at     INTEGER NOT NULL,
    expires_at     INTEGER NOT NULL,
    used_at        INTEGER,
    used_by_device TEXT,
    revoked_at     INTEGER
) STRICT;
CREATE INDEX invites_member ON invites (member);

-- The group index: a cache of the group sidecars, rebuildable by
-- `qmember reindex` (ADR 0005). Group slugs share the memories' namespace.
CREATE TABLE group_index (
    id       TEXT PRIMARY KEY NOT NULL, -- ULID, equals the directory name
    slug     TEXT NOT NULL,
    slug_key TEXT NOT NULL UNIQUE,
    sidecar  TEXT NOT NULL              -- group.json as last written
) STRICT;
