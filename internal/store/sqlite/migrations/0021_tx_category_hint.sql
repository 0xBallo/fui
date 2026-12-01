-- +goose Up
-- The source category hint of an imported transaction, kept so the rules' hint conditions can
-- match it after the import (rule apply / rule test), not only while importing.
ALTER TABLE transactions ADD COLUMN category_hint TEXT;

PRAGMA user_version = 21;

-- +goose Down
SELECT 'forward-only migration';
