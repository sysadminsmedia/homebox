-- +goose Up
-- Nightly builds applied this as 20260513000000, so the column may already exist.
ALTER TABLE entities ADD COLUMN IF NOT EXISTS notify_warranty_expiration boolean NOT NULL DEFAULT false;
