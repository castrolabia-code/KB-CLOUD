-- KB-CLOUD VALHALLA — file access grants and trash (Phase 04, ADR-0014).

-- Who may read or write which area/folder. path '' = the whole area; otherwise a
-- cleaned relative path with '/' separators. The longest covering prefix wins.
CREATE TABLE file_grants (
    area_id    TEXT NOT NULL REFERENCES storage_areas(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    path       TEXT NOT NULL DEFAULT '',
    access     TEXT NOT NULL CHECK (access IN ('read','write')),
    created_by TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (area_id, user_id, path)
) STRICT;

CREATE INDEX file_grants_user ON file_grants(user_id);

-- Items moved to an area's trash. The trash folder also holds info.json per
-- item, so it stays recoverable without this table.
CREATE TABLE trash_items (
    id            TEXT PRIMARY KEY,               -- UUID; folder name under .kbcloud-trash
    area_id       TEXT NOT NULL REFERENCES storage_areas(id) ON DELETE CASCADE,
    original_path TEXT NOT NULL,
    name          TEXT NOT NULL,
    is_dir        INTEGER NOT NULL CHECK (is_dir IN (0,1)),
    size_bytes    INTEGER,                        -- files only
    deleted_by    TEXT,
    deleted_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE INDEX trash_items_area ON trash_items(area_id, deleted_at);
