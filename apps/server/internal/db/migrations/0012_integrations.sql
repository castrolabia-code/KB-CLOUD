-- KB-CLOUD VALHALLA — integration credentials and preventive protection (Phase 12, ADR-0036).
-- A credential reaches one folder only; only the SHA-256 of its token is stored.
CREATE TABLE integration_tokens (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, -- the administrator who created it
    token_hash   TEXT NOT NULL UNIQUE,
    area_id      TEXT NOT NULL REFERENCES storage_areas(id) ON DELETE CASCADE,
    path         TEXT NOT NULL DEFAULT '',
    can_write    INTEGER NOT NULL DEFAULT 0 CHECK (can_write IN (0, 1)),
    created_at   TEXT NOT NULL,
    expires_at   TEXT,
    last_used_at TEXT,
    revoked_at   TEXT
);
CREATE INDEX integration_tokens_user ON integration_tokens(user_id);

-- Clients paused after a burst of deletions/moves (ADR-0036). A row stays until an
-- administrator lets the client continue.
CREATE TABLE protection_pauses (
    key        TEXT PRIMARY KEY, -- "session:<id>" or "integration:<id>"
    label      TEXT NOT NULL,
    user_id    TEXT,
    items      INTEGER NOT NULL,
    paused_at  TEXT NOT NULL
);
