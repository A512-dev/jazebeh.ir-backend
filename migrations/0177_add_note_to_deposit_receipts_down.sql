-- Migration: 0177_add_note_to_deposit_receipts_down.sql
-- Description: Remove customer notes from deposit receipts.(rollback migration)

BEGIN;

ALTER TABLE deposit_receipts
    DROP COLUMN IF EXISTS note;

COMMIT;
