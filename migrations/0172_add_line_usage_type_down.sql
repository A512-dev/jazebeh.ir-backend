BEGIN;

ALTER TABLE line_numbers DROP CONSTRAINT IF EXISTS chk_line_numbers_usage_type;
ALTER TABLE line_numbers DROP COLUMN IF EXISTS usage_type;

COMMIT;
