CREATE TABLE IF NOT EXISTS target_ssh_fingerprints (
    target_id TEXT PRIMARY KEY REFERENCES targets(id) ON DELETE CASCADE,
    fingerprint TEXT NOT NULL CHECK (length(trim(fingerprint)) > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
