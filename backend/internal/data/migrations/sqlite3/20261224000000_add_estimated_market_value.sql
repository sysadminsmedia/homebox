-- +goose Up
ALTER TABLE entities ADD COLUMN estimated_market_value real NULL;
ALTER TABLE entities ADD COLUMN estimated_market_value_date datetime NULL;
ALTER TABLE entities ADD COLUMN estimated_market_value_justification text NULL;
