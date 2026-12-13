-- KB-CLOUD VALHALLA — users, sessions and authentication (Phase 02).

CREATE TABLE users (
    id                  TEXT PRIMARY KEY,
    username            TEXT NOT NULL COLLATE NOCASE UNIQUE,
    display_name        TEXT NOT NULL,
    role                TEXT NOT NULL CHECK (role IN ('admin','standard','guest')),
    status              TEXT NOT NULL CHECK (status IN ('active','disabled')) DEFAULT 'active',
    password_hash       TEXT NOT NULL,          -- Argon2id PHC string, never plaintext
    password_changed_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    totp_secret_enc     BLOB,                   -- AES-256-GCM sealed; NULL when not configured
    totp_enabled        INTEGER NOT NULL DEFAULT 0 CHECK (totp_enabled IN (0,1)),
    totp_last_step      INTEGER NOT NULL DEFAULT 0, -- anti-replay
    quota_bytes         INTEGER CHECK (quota_bytes IS NULL OR quota_bytes >= 0),
    failed_logins       INTEGER NOT NULL DEFAULT 0, -- consecutive failures, informative for admins
    created_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

-- One session per signed-in device. Revoking it signs the device out.
CREATE TABLE sessions (
    id                 TEXT PRIMARY KEY,
    user_id            TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_name        TEXT NOT NULL,
    device_kind        TEXT NOT NULL CHECK (device_kind IN ('windows','android','web','cli','integration','other')),
    refresh_hash       TEXT NOT NULL UNIQUE,    -- SHA-256 of the current refresh token
    prev_refresh_hash  TEXT,                    -- detects refresh-token reuse
    refresh_expires_at TEXT NOT NULL,
    created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    last_used_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    last_ip            TEXT,
    revoked_at         TEXT,
    revoke_reason      TEXT
) STRICT;
CREATE INDEX sessions_user ON sessions(user_id);

CREATE TABLE access_tokens (
    token_hash  TEXT PRIMARY KEY,               -- SHA-256 of the bearer token
    session_id  TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    expires_at  TEXT NOT NULL
) STRICT;
CREATE INDEX access_tokens_session ON access_tokens(session_id);
CREATE INDEX access_tokens_expiry ON access_tokens(expires_at);

CREATE TABLE recovery_codes (
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash  TEXT NOT NULL,                   -- HMAC-SHA256 with the server secret
    used_at    TEXT,
    PRIMARY KEY (user_id, code_hash)
) STRICT;
