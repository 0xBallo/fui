-- +goose Up
-- Source details of an imported transaction kept after the import: the category hint, so the
-- rules' hint conditions can match it (rule apply / rule test), and the counterparty IBAN, so a
-- later import can pair the movement with a transfer leg by IBAN.
ALTER TABLE transactions ADD COLUMN category_hint TEXT;
ALTER TABLE transactions ADD COLUMN counterparty_iban TEXT;

-- Highest id of a deleted import batch: batch ids are never reused, so an id in a log or an
-- export keeps pointing at one import after "import undo".
CREATE TABLE import_batch_floor (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    last_id INTEGER NOT NULL
) STRICT;

PRAGMA user_version = 21;

-- +goose Down
SELECT 'forward-only migration';
