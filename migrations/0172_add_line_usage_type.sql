-- Migration: 0172_add_line_usage_type.sql
-- Description: Store the line usage category; Candoo lines serve the customer's own users, other providers advertise.

BEGIN;

ALTER TABLE line_numbers
    ADD COLUMN IF NOT EXISTS usage_type VARCHAR(32);

UPDATE line_numbers
SET usage_type = CASE WHEN LOWER(BTRIM(provider)) = 'candoo' THEN 'own_users' ELSE 'advertising' END
WHERE usage_type IS NULL OR BTRIM(usage_type) = '';

ALTER TABLE line_numbers
    ALTER COLUMN usage_type SET DEFAULT 'advertising',
    ALTER COLUMN usage_type SET NOT NULL;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'chk_line_numbers_usage_type'
          AND conrelid = 'line_numbers'::regclass
    ) THEN
        ALTER TABLE line_numbers
            ADD CONSTRAINT chk_line_numbers_usage_type
            CHECK (usage_type IN ('advertising', 'own_users'));
    END IF;
END
$$;

COMMIT;
