-- +goose Up
-- Databases last run on v0.9.2 or older had no attachments.primary column when
-- 20250405050521_merge_docs_and_attachments copied it. SQLite reads an unknown
-- double-quoted name as a string, so the text 'primary' ended up in this bool
-- column and every item with such an attachment fails to load. Those releases had
-- no primary flag at all, so false (the column default) is the correct value.
UPDATE attachments SET "primary" = false WHERE "primary" = 'primary';

-- +goose Down
-- Nothing to undo: the text was never a valid value.
