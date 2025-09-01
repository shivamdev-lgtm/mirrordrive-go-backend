CREATE TYPE post_download_tasks AS ENUM ('none', 'archive', 'extract');

ALTER TABLE tasks ADD COLUMN post_download_task post_download_tasks NOT NULL DEFAULT 'none';