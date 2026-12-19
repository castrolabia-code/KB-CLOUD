-- KB-CLOUD VALHALLA — vault ("caja fuerte", Phase 11, ADR-0033).
-- No foreign keys on purpose: deleting a user or an area must never destroy the
-- only copy of the wrapped keys (the encrypted blobs stay on disk).
CREATE TABLE vaults (
    user_id         TEXT PRIMARY KEY,
    area_id         TEXT NOT NULL,                 -- where the encrypted blobs live
    kdf             TEXT NOT NULL,                 -- "argon2id;m=65536;t=3;p=1"
    salt            BLOB NOT NULL,
    wrapped_key     BLOB NOT NULL,                 -- master key under the passphrase
    recovery_key    BLOB NOT NULL,                 -- master key under the recovery key
    failed_attempts INTEGER NOT NULL DEFAULT 0,
    locked_until    TEXT,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE TABLE vault_files (
    id             TEXT PRIMARY KEY,
    user_id        TEXT NOT NULL,
    area_id        TEXT NOT NULL,
    name_sealed    BLOB NOT NULL,                  -- file name, encrypted with the master key
    file_key       BLOB NOT NULL,                  -- per-file key, encrypted with the master key
    size_bytes     INTEGER NOT NULL CHECK (size_bytes >= 0),
    received_bytes INTEGER NOT NULL DEFAULT 0,
    state          TEXT NOT NULL DEFAULT 'partial' CHECK (state IN ('partial','ready')),
    modified_sealed BLOB,                          -- modification time, encrypted
    created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE INDEX vault_files_user ON vault_files(user_id, state);
