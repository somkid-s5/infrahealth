CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS credential_profiles (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    provider_ref TEXT NOT NULL UNIQUE,
    account_hint TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS targets (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    checker_key TEXT NOT NULL,
    endpoint TEXT NOT NULL,
    configuration_json TEXT NOT NULL,
    credential_profile_id TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    transport_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_targets_enabled ON targets(enabled);
CREATE INDEX IF NOT EXISTS idx_targets_checker ON targets(checker_key);

CREATE TABLE IF NOT EXISTS runs (
    id TEXT PRIMARY KEY,
    scope TEXT NOT NULL,
    state TEXT NOT NULL,
    started_at TEXT NOT NULL,
    completed_at TEXT,
    overall_status TEXT NOT NULL DEFAULT 'UNKNOWN',
    immutable INTEGER NOT NULL DEFAULT 0 CHECK (immutable IN (0, 1)),
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_runs_history ON runs(started_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_runs_active ON runs(state, immutable);

CREATE TABLE IF NOT EXISTS run_targets (
    run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    target_id TEXT NOT NULL,
    target_json TEXT NOT NULL,
    result_json TEXT,
    result_status TEXT,
    started_at TEXT,
    completed_at TEXT,
    PRIMARY KEY (run_id, target_id)
);

CREATE INDEX IF NOT EXISTS idx_run_targets_target ON run_targets(target_id, completed_at DESC);

CREATE TABLE IF NOT EXISTS findings (
    run_id TEXT NOT NULL,
    target_id TEXT NOT NULL,
    finding_index INTEGER NOT NULL,
    finding_json TEXT NOT NULL,
    PRIMARY KEY (run_id, target_id, finding_index),
    FOREIGN KEY (run_id, target_id) REFERENCES run_targets(run_id, target_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS measurements (
    run_id TEXT NOT NULL,
    target_id TEXT NOT NULL,
    measurement_index INTEGER NOT NULL,
    measurement_json TEXT NOT NULL,
    PRIMARY KEY (run_id, target_id, measurement_index),
    FOREIGN KEY (run_id, target_id) REFERENCES run_targets(run_id, target_id) ON DELETE CASCADE
);
