-- KB-CLOUD VALHALLA — resumable upload sessions (Phase 05, ADR-0016).
-- The partial content lives in '<area>/.kbcloud-uploads/<id>.part'.
CREATE TABLE uploads (
    id              TEXT PRIMARY KEY,               -- UUID
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    area_id         TEXT NOT NULL REFERENCES storage_areas(id) ON DELETE CASCADE,
    dir             TEXT NOT NULL,                  -- destination folder, '/'-separated
    name            TEXT NOT NULL,
    size_bytes      INTEGER NOT NULL CHECK (size_bytes >= 0),
    received_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (received_bytes >= 0 AND received_bytes <= size_bytes),
    sha256_expected TEXT,                           -- lowercase hex, optional
    hash_state      BLOB NOT NULL,                  -- serialized SHA-256 state at received_bytes
    on_conflict     TEXT NOT NULL CHECK (on_conflict IN ('fail','rename','replace')),
    modified_at     TEXT,                           -- RFC 3339, optional
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE INDEX uploads_user ON uploads(user_id);
CREATE INDEX uploads_updated ON uploads(updated_at);
