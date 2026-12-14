-- +goose Up
-- Base URL of the links encoded in QR labels, per collection. NULL falls back
-- to HBOX_LABEL_MAKER_QR_BASE_URL and then to the request's base URL.
ALTER TABLE "groups" ADD COLUMN "label_base_url" character varying(255) NULL;

-- +goose Down
ALTER TABLE "groups" DROP COLUMN "label_base_url";
