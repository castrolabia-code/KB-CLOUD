-- KB-CLOUD VALHALLA — file request links ("buzón", Phase 11, ADR-0031).
-- A link lets anyone who has it upload into one folder, without seeing anything.
-- Only the SHA-256 of the token is stored.
CREATE TABLE file_requests (
    id           TEXT PRIMARY KEY,                  -- UUID
    token_hash   TEXT NOT NULL UNIQUE,              -- SHA-256 hex of the link token
    owner_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    area_id      TEXT NOT NULL REFERENCES storage_areas(id) ON DELETE CASCADE,
    path         TEXT NOT NULL,                     -- destination folder
    title        TEXT NOT NULL,
    expires_at   TEXT NOT NULL,
    max_bytes    INTEGER NOT NULL CHECK (max_bytes > 0),
    max_files    INTEGER NOT NULL CHECK (max_files > 0),
    used_bytes   INTEGER NOT NULL DEFAULT 0,
    used_files   INTEGER NOT NULL DEFAULT 0,
    revoked_at   TEXT,
    last_used_at TEXT,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE INDEX file_requests_owner ON file_requests(owner_id);

-- Upload sessions opened through a link; the row disappears with the session, so
-- the bytes of unfinished uploads count against the link only while they exist.
CREATE TABLE drop_uploads (
    upload_id  TEXT PRIMARY KEY REFERENCES uploads(id) ON DELETE CASCADE,
    request_id TEXT NOT NULL REFERENCES file_requests(id) ON DELETE CASCADE,
    size_bytes INTEGER NOT NULL
) STRICT;

CREATE INDEX drop_uploads_request ON drop_uploads(request_id);
