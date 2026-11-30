DROP INDEX IF EXISTS idx_requested_items_unreviewed_creation_order;

ALTER TABLE requested_items
    DROP COLUMN IF EXISTS creation_sequence;
