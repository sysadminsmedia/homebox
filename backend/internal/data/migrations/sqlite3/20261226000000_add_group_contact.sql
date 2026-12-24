-- +goose Up
ALTER TABLE groups ADD COLUMN contact_message text NULL;
ALTER TABLE groups ADD COLUMN contact_details text NULL;
