CREATE TABLE IF NOT EXISTS connections (
    id                 TEXT PRIMARY KEY,
    name               TEXT NOT NULL UNIQUE,
    host               TEXT NOT NULL,
    port               INTEGER NOT NULL DEFAULT 3306,
    username           TEXT NOT NULL,
    tls_mode           TEXT NOT NULL DEFAULT 'false',
    ca_cert_path       TEXT,
    client_cert_path   TEXT,
    client_key_path    TEXT,
    default_db         TEXT,
    last_mysql_version TEXT,
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS backup_history (
    id                      TEXT PRIMARY KEY,
    connection_id           TEXT,
    connection_name         TEXT NOT NULL,
    databases_json          TEXT NOT NULL,
    format                  TEXT NOT NULL CHECK (format IN ('sql', 'sql.gz', 'mvault')),
    file_path               TEXT NOT NULL,
    file_size_bytes         INTEGER NOT NULL DEFAULT 0,
    uncompressed_size_bytes INTEGER NOT NULL DEFAULT 0,
    uncompressed_sha256     TEXT,
    payload_sha256          TEXT,
    encrypted               INTEGER NOT NULL DEFAULT 0,
    status                  TEXT NOT NULL CHECK (status IN ('running', 'success', 'failed', 'cancelled')),
    error_message           TEXT,
    started_at              TEXT NOT NULL,
    finished_at             TEXT,
    duration_ms             INTEGER,
    verified_at             TEXT,
    verification_status     TEXT,
    FOREIGN KEY (connection_id) REFERENCES connections(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS schedules (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL UNIQUE,
    connection_id   TEXT NOT NULL,
    databases_json  TEXT NOT NULL,
    format          TEXT NOT NULL CHECK (format IN ('sql', 'sql.gz', 'mvault')),
    destination_dir TEXT NOT NULL,
    cron_expr       TEXT NOT NULL,
    encrypt         INTEGER NOT NULL DEFAULT 0,
    retention_count INTEGER NOT NULL DEFAULT 0,
    enabled         INTEGER NOT NULL DEFAULT 1,
    last_run_at     TEXT,
    next_run_at     TEXT,
    created_at      TEXT NOT NULL,
    FOREIGN KEY (connection_id) REFERENCES connections(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS app_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);