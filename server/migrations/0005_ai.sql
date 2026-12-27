-- What the processing service found (ADR 0026 §5, ADR 0027; api.md §3.17).
--
-- All of it can be computed again, except the settings and the drafts' verdicts. What a person
-- decided goes to the files: an accepted title to memory.json, a name to people/<ULID>/person.json.
-- `qmember reindex` leaves these tables alone.

-- The owner's switches and choice of models, one row.
CREATE TABLE ai_settings (
    id         INTEGER PRIMARY KEY NOT NULL CHECK (id = 1),
    settings   TEXT NOT NULL,   -- JSON as in api.md §3.17
    updated_at INTEGER NOT NULL -- Unix seconds
) STRICT;

-- Whose photos may be searched for faces: nobody's until they say so themselves.
CREATE TABLE ai_members (
    member TEXT PRIMARY KEY NOT NULL REFERENCES members (handle),
    faces  INTEGER NOT NULL CHECK (faces IN (0, 1))
) STRICT;

-- One row per memory, task and model. What has no row for a model that is wanted is the work
-- list; there is no queue to lose (ADR 0005).
CREATE TABLE ai_results (
    memory_id TEXT NOT NULL,
    task      TEXT NOT NULL CHECK (task IN ('embed', 'faces')),
    model     TEXT NOT NULL,
    version   TEXT NOT NULL,    -- the revision of the model's files
    sha256    TEXT NOT NULL,    -- of the original it looked at
    status    TEXT NOT NULL CHECK (status IN ('done', 'failed')),
    attempts  INTEGER NOT NULL,
    vector    BLOB,             -- embed: 32-bit floats, little endian, length 1
    device    TEXT NOT NULL,    -- cuda | cpu
    ms        INTEGER NOT NULL, -- the model's own time, without loading it
    at        INTEGER NOT NULL, -- Unix seconds
    PRIMARY KEY (memory_id, task, model)
) STRICT;
CREATE INDEX ai_results_by_model ON ai_results (task, model);

CREATE TABLE ai_faces (
    id        TEXT PRIMARY KEY NOT NULL, -- ULID
    memory_id TEXT NOT NULL,
    model     TEXT NOT NULL,
    x REAL NOT NULL, y REAL NOT NULL, w REAL NOT NULL, h REAL NOT NULL, -- 0 to 1 of the picture
    score     REAL NOT NULL,             -- how sure the detector is that this is a face
    vector    BLOB NOT NULL
) STRICT;
CREATE INDEX ai_faces_by_model ON ai_faces (model, memory_id);

-- Drafted titles: suggestions until somebody decides (ADR 0026 §6).
CREATE TABLE ai_drafts (
    id          TEXT PRIMARY KEY NOT NULL, -- ULID
    memory_id   TEXT NOT NULL,
    model       TEXT NOT NULL,
    draft       TEXT NOT NULL,             -- JSON as in api.md §3.17, without the verdict
    state       TEXT NOT NULL CHECK (state IN ('open', 'accepted', 'changed', 'dismissed', 'failed')),
    decided_by  TEXT,
    decided_at  INTEGER
) STRICT;
CREATE INDEX ai_drafts_by_memory ON ai_drafts (memory_id);
