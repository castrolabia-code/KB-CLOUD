-- KB-CLOUD VALHALLA — space accounting for quotas (Phase 04, ADR-0015).

-- One row per file written through KB-CLOUD: who wrote it and how big it is.
-- path_key is area-relative with '/' separators, lowercased on case-insensitive
-- filesystems. Items in the trash live under '.kbcloud-trash/<id>/item/...'.
CREATE TABLE file_usage (
    area_id    TEXT NOT NULL REFERENCES storage_areas(id) ON DELETE CASCADE,
    path_key   TEXT NOT NULL,
    user_id    TEXT REFERENCES users(id) ON DELETE SET NULL,
    size_bytes INTEGER NOT NULL CHECK (size_bytes >= 0),
    PRIMARY KEY (area_id, path_key)
) STRICT;

CREATE INDEX file_usage_user ON file_usage(user_id);

-- Measured size of each area plus what KB-CLOUD added or removed since.
CREATE TABLE area_usage (
    area_id       TEXT PRIMARY KEY REFERENCES storage_areas(id) ON DELETE CASCADE,
    scanned_bytes INTEGER,          -- NULL until the first scan finishes
    file_count    INTEGER,
    delta_bytes   INTEGER NOT NULL DEFAULT 0,
    scanned_at    TEXT
) STRICT;
