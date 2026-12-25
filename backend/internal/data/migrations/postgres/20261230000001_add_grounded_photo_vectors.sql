-- +goose Up
CREATE TABLE IF NOT EXISTS grounded_photo_vectors (
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    attachment_id uuid NOT NULL REFERENCES attachments(id) ON DELETE CASCADE,
    cache_key text NOT NULL,
    vector bytea NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, cache_key)
);
CREATE INDEX IF NOT EXISTS idx_grounded_photo_vectors_group_date ON grounded_photo_vectors(group_id, updated_at);
-- +goose Down
DROP TABLE IF EXISTS grounded_photo_vectors;
