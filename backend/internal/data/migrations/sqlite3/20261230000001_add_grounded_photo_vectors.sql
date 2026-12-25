-- +goose Up
CREATE TABLE IF NOT EXISTS grounded_photo_vectors (
    group_id text NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id text NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    attachment_id text NOT NULL REFERENCES attachments(id) ON DELETE CASCADE,
    cache_key text NOT NULL,
    vector blob NOT NULL,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (group_id, cache_key)
);
CREATE INDEX IF NOT EXISTS idx_grounded_photo_vectors_group_date ON grounded_photo_vectors(group_id, updated_at);
-- +goose Down
DROP TABLE IF EXISTS grounded_photo_vectors;
