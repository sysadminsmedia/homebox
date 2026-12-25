-- +goose Up
ALTER TABLE exports ADD COLUMN collection_slot uuid;

CREATE UNIQUE INDEX exports_collection_slot_key ON exports (collection_slot);
