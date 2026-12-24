-- +goose Up
ALTER TABLE entities ADD COLUMN estimated_market_value double precision NULL;
ALTER TABLE entities ADD COLUMN estimated_market_value_date timestamptz NULL;
ALTER TABLE entities ADD COLUMN estimated_market_value_justification character varying NULL;
