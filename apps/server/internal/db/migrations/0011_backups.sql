-- KB-CLOUD VALHALLA — server backups (Phase 12, ADR-0034).
-- Deleting a plan never deletes the copies already written on disk.
CREATE TABLE backup_plans (
    id               TEXT PRIMARY KEY,
    name             TEXT NOT NULL,
    dest             TEXT NOT NULL,                  -- existing folder on another disk
    areas            TEXT NOT NULL DEFAULT '[]',     -- JSON array of area IDs
    include_versions INTEGER NOT NULL DEFAULT 1 CHECK (include_versions IN (0,1)),
    include_trash    INTEGER NOT NULL DEFAULT 0 CHECK (include_trash IN (0,1)),
    every_hours      INTEGER NOT NULL DEFAULT 24 CHECK (every_hours IN (0,6,12,24,168)),
    at_time          TEXT,                           -- "HH:MM" local, daily/weekly plans
    keep_count       INTEGER NOT NULL DEFAULT 7 CHECK (keep_count BETWEEN 1 AND 365),
    lock             TEXT,                           -- JSON public key of the backup password; NULL = no identity
    enabled          INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
    next_run_at      TEXT,
    created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE TABLE backup_runs (
    id           TEXT PRIMARY KEY,
    plan_id      TEXT NOT NULL REFERENCES backup_plans(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('backup','verify')),
    state        TEXT NOT NULL CHECK (state IN ('running','ok','warning','failed')),
    snapshot     TEXT,
    started_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    finished_at  TEXT,
    files        INTEGER NOT NULL DEFAULT 0,
    bytes        INTEGER NOT NULL DEFAULT 0,
    copied_files INTEGER NOT NULL DEFAULT 0,
    copied_bytes INTEGER NOT NULL DEFAULT 0,
    linked_files INTEGER NOT NULL DEFAULT 0,
    problems     INTEGER NOT NULL DEFAULT 0,          -- skipped / damaged / missing files
    error        TEXT,                                -- code: no_space, dest, database, interrupted, ...
    notes        TEXT                                 -- JSON array, capped
) STRICT;
CREATE INDEX backup_runs_plan ON backup_runs(plan_id, started_at);
