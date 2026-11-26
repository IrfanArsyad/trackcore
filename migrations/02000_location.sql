-- +goose Up
-- Module: location (TC-22). Persistent reverse-geocoding cache shared by all
-- tenants: keys are provider|language|coordinates rounded to the cache
-- precision (≈11 m) and carry no tenant, device or time information.
CREATE TABLE geocode_cache (
  key         text PRIMARY KEY CHECK (length(key) BETWEEN 1 AND 200),
  address     text NOT NULL CHECK (length(address) BETWEEN 1 AND 512),
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL
);
CREATE INDEX geocode_cache_expires_idx ON geocode_cache (expires_at);

-- +goose Down
DROP TABLE IF EXISTS geocode_cache;
