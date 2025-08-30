CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

CREATE TYPE task_status_enum AS ENUM ('downloading', 'uploading', 'extracting', 'archiving','queued', 'completed', 'cancelled', 'failed');

CREATE TABLE IF NOT EXISTS tasks (
    task_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    url VARCHAR NOT NULL,
    url_hash UUID GENERATED ALWAYS AS (uuid_generate_v5(uuid_ns_url(), url)) STORED,
    download_id VARCHAR(100),
    upload_id VARCHAR(100),
    initiated_by_user_id VARCHAR(100) REFERENCES users(user_id) NOT NULL,
    size_in_bytes BIGINT,
    name TEXT,
    path TEXT,
    status task_status_enum NOT NULL DEFAULT 'queued',
    is_public BOOLEAN NOT NULL DEFAULT FALSE,
    error_message TEXT,
    created_at_utc TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at_utc TIMESTAMP
);

CREATE INDEX idx_tasks_url_hash ON tasks (url_hash);