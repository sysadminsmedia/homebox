-- +goose Up
CREATE TABLE IF NOT EXISTS entity_embeddings (
    entity_id    uuid        NOT NULL PRIMARY KEY REFERENCES entities(id) ON DELETE CASCADE,
    group_id     uuid        NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    provider     text        NOT NULL,
    model        text        NOT NULL,
    dimensions   integer     NOT NULL,
    content_hash text        NOT NULL,
    vector       bytea       NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_entity_embeddings_group_id ON entity_embeddings(group_id);

-- +goose Down
DROP TABLE IF EXISTS entity_embeddings;
