-- KB-CLOUD VALHALLA — family albums (Phase 10, ADR-0026).
-- An album holds references to photos and videos, never copies. Private to its
-- owner unless members are added; removing a member or the album deletes no file.
CREATE TABLE albums (
    id         TEXT PRIMARY KEY,                    -- UUID
    name       TEXT NOT NULL,
    owner_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE INDEX albums_owner ON albums(owner_id);

-- viewer: sees the album; contributor: may also add photos it can read itself.
CREATE TABLE album_members (
    album_id TEXT NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    user_id  TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role     TEXT NOT NULL CHECK (role IN ('viewer','contributor')),
    added_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (album_id, user_id)
) STRICT;

CREATE INDEX album_members_user ON album_members(user_id);

-- A photo is served to members with the access of whoever added it, checked on
-- every request: if that person loses access, the photo stops being shared.
CREATE TABLE album_items (
    id       TEXT PRIMARY KEY,                      -- UUID
    album_id TEXT NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    area_id  TEXT NOT NULL REFERENCES storage_areas(id) ON DELETE CASCADE,
    path     TEXT NOT NULL,
    added_by TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    added_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (album_id, area_id, path)
) STRICT;

CREATE INDEX album_items_album ON album_items(album_id, added_at);
