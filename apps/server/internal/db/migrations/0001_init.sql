-- KB-CLOUD VALHALLA — initial schema (Phase 01).
-- Only metadata lives in SQLite; file contents live on the filesystem.

CREATE TABLE server_meta (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

-- Registered storage areas (disks or authorised folders). Identified by a
-- persistent UUID written to a marker file inside the area, never by drive
-- letter alone (spec §6.5).
CREATE TABLE storage_areas (
    id              TEXT PRIMARY KEY,               -- UUID, also stored in the marker file
    name            TEXT NOT NULL,
    path            TEXT NOT NULL,                  -- last known absolute path
    kind            TEXT NOT NULL CHECK (kind IN ('internal_ssd','internal_hdd','external_ssd','external_hdd','usb','folder','unknown')),
    status          TEXT NOT NULL CHECK (status IN ('available','unavailable','marker_mismatch','disabled')),
    volume_hint     TEXT,                           -- OS volume identifier when available (informative)
    quota_bytes     INTEGER CHECK (quota_bytes IS NULL OR quota_bytes >= 0),
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    last_seen_at    TEXT,
    last_checked_at TEXT
) STRICT;

CREATE UNIQUE INDEX storage_areas_name ON storage_areas(name);

-- Basic activity log (spec §8.6). Never stores passwords, tokens or content.
CREATE TABLE activity_log (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    actor      TEXT,              -- user id, 'system' or NULL
    action     TEXT NOT NULL,     -- machine-readable code, e.g. storage.registered
    target     TEXT,
    outcome    TEXT NOT NULL CHECK (outcome IN ('success','failure')),
    remote_ip  TEXT,
    details    TEXT               -- JSON, redacted
) STRICT;

CREATE INDEX activity_log_at ON activity_log(at);
CREATE INDEX activity_log_action ON activity_log(action);
