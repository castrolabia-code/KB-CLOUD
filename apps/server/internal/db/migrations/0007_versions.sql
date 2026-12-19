-- KB-CLOUD VALHALLA — file version history (Phase 11, ADR-0030).

-- Folders where replacing a file keeps the previous content as a version instead
-- of sending it to the trash. path '' = the whole area; the longest covering
-- prefix wins. 0 in a limit means "no limit".
CREATE TABLE version_policies (
    area_id      TEXT NOT NULL REFERENCES storage_areas(id) ON DELETE CASCADE,
    path         TEXT NOT NULL DEFAULT '',
    keep_days    INTEGER NOT NULL DEFAULT 0 CHECK (keep_days >= 0),
    max_versions INTEGER NOT NULL DEFAULT 0 CHECK (max_versions >= 0),
    max_bytes    INTEGER NOT NULL DEFAULT 0 CHECK (max_bytes >= 0),
    created_by   TEXT,
    updated_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (area_id, path)
) STRICT;

-- Previous contents of files. The payload is .kbcloud-versions/<id> in the area.
CREATE TABLE file_versions (
    id          TEXT PRIMARY KEY,                 -- UUID; file name under .kbcloud-versions
    area_id     TEXT NOT NULL REFERENCES storage_areas(id) ON DELETE CASCADE,
    path        TEXT NOT NULL,                    -- the file it was, '/'-separated
    size_bytes  INTEGER NOT NULL,
    modified_at TEXT NOT NULL,                    -- modification time of that content
    created_by  TEXT,                             -- who replaced it
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE INDEX file_versions_path ON file_versions(area_id, path, created_at);
CREATE INDEX file_versions_age ON file_versions(area_id, created_at);
