ALTER TABLE tasks ADD COLUMN url_hash UUID GENERATED ALWAYS AS (uuid_generate_v5(uuid_ns_url(), url)) STORED;

CREATE INDEX idx_tasks_url_hash ON tasks (url_hash);