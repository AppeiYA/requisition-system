-- Requested items can be created in the same microsecond (for example, several
-- free-filled lines submitted together, or rows imported in one transaction).
-- created_at alone is therefore not a reliable creation order tie-breaker, and
-- ordering by the random public ID scatters rows. A dedicated sequence records
-- insertion order so the review queue is stable and matches creation order.
ALTER TABLE requested_items
    ADD COLUMN IF NOT EXISTS creation_sequence BIGSERIAL;

CREATE INDEX IF NOT EXISTS idx_requested_items_unreviewed_creation_order
    ON requested_items (created_at ASC, creation_sequence ASC)
    WHERE review_status = 'unreviewed';
