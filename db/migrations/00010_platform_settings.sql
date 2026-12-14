-- +goose Up
-- Platforma sozlamalari (SuperAdmin tahrirlaydi): masalan, obuna to'lovi uchun bog'lanish.
CREATE TABLE platform_settings (
    key        text PRIMARY KEY CHECK (key ~ '^[a-z_]{2,40}$'),
    value      text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS platform_settings;
