-- +goose Up
ALTER TABLE groups ADD COLUMN contact_message character varying NULL;
ALTER TABLE groups ADD COLUMN contact_details character varying NULL;
