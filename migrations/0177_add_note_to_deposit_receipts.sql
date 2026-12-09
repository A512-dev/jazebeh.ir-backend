-- Migration: 0177_add_note_to_deposit_receipts.sql
-- Description: Add optional customer notes to deposit receipts.

BEGIN;

ALTER TABLE deposit_receipts
    ADD COLUMN IF NOT EXISTS note TEXT NOT NULL DEFAULT '';

COMMIT;
