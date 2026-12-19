-- KB-CLOUD VALHALLA — download centre (Phase 11, ADR-0032).

-- Who opened an upload session: a client app ('client'), a file request link
-- ('drop', ADR-0031) or the download centre ('download'). Only client sessions
-- are listed to apps for resuming.
ALTER TABLE uploads ADD COLUMN kind TEXT NOT NULL DEFAULT 'client' CHECK (kind IN ('client','drop','download'));

CREATE TABLE downloads (
    id             TEXT PRIMARY KEY,                -- UUID
    user_id        TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    area_id        TEXT NOT NULL REFERENCES storage_areas(id) ON DELETE CASCADE,
    dir            TEXT NOT NULL,                   -- destination folder
    name           TEXT NOT NULL DEFAULT '',        -- requested name; '' = from the server or the URL
    url            TEXT NOT NULL,
    priority       INTEGER NOT NULL DEFAULT 0 CHECK (priority BETWEEN -1 AND 1),
    state          TEXT NOT NULL DEFAULT 'queued'
                   CHECK (state IN ('queued','running','paused','done','failed','cancelled')),
    size_bytes     INTEGER,                         -- NULL until known
    received_bytes INTEGER NOT NULL DEFAULT 0,
    sha256         TEXT,                            -- expected hash, verified before publishing
    speed_limit    INTEGER NOT NULL DEFAULT 0,      -- bytes per second, 0 = none
    attempts       INTEGER NOT NULL DEFAULT 0,
    next_try_at    TEXT,
    error          TEXT,                            -- stable code of the last failure
    error_detail   TEXT,
    upload_id      TEXT REFERENCES uploads(id) ON DELETE SET NULL, -- partial data, for resuming
    validator      TEXT,                            -- ETag or Last-Modified of the partial data
    result_name    TEXT,                            -- final name in the folder
    created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    finished_at    TEXT
) STRICT;

CREATE INDEX downloads_queue ON downloads(state, priority DESC, created_at);
CREATE INDEX downloads_user ON downloads(user_id, created_at DESC);
