CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

CREATE TYPE task_type_enum AS ENUM ('downloading', 'uploading', 'extracting', 'archiving','queued', 'completed', 'cancelled', 'failed' 'other');

CREATE TABLE tasks (
    task_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    url VARCHAR NOT NULL,
    download_id VARCHAR(100),
    upload_id VARCHAR(100),
    initiated_by_user_id VARCHAR(100) REFERENCES users(user_id) NOT NULL,
    size_in_bytes BIGINT,
    name TEXT,
    path TEXT,
    task_type task_type_enum NOT NULL DEFAULT 'queued',
    is_public BOOLEAN NOT NULL DEFAULT FALSE,
    error_message TEXT,
    created_at_utc TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at_utc TIMESTAMP
);