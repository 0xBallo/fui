-- +goose Up
-- A loan's future installments are projected by a recurrence the loan owns (loan_id), so they
-- can be edited and skipped like any other recurring transaction; deleting the loan deletes it.
-- installment_fee_minor is the fixed collection fee the bank adds to every installment: it
-- reduces neither principal nor interest.
ALTER TABLE recurrences ADD COLUMN loan_id INTEGER REFERENCES loans (id) ON DELETE CASCADE;
ALTER TABLE loans ADD COLUMN installment_fee_minor INTEGER NOT NULL DEFAULT 0
    CHECK (installment_fee_minor >= 0);

CREATE INDEX idx_recurrences_loan ON recurrences (loan_id);

PRAGMA user_version = 22;

-- +goose Down
SELECT 'forward-only migration';
