-- +goose Up
ALTER TABLE public_route_targets ADD COLUMN destination_policy_json TEXT NOT NULL DEFAULT '';
ALTER TABLE public_access_providers ADD COLUMN destination_policy_json TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE public_access_providers DROP COLUMN destination_policy_json;
ALTER TABLE public_route_targets DROP COLUMN destination_policy_json;
