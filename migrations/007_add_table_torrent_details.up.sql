CREATE TABLE IF NOT EXISTS torrent_details (
    info_hash VARCHAR(40) NOT NULL PRIMARY KEY,
    name TEXT NOT NULL,
    files JSONB NOT NULL,
    created_at_utc TIMESTAMP NOT NULL DEFAULT NOW()
);