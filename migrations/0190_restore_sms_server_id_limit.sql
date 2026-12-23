BEGIN;
DO $$ BEGIN IF EXISTS (SELECT 1 FROM sent_sms WHERE length(server_id) > 64) THEN RAISE EXCEPTION 'cannot restore SMS server_id limit while IDs exceed 64 characters'; END IF; END $$;
ALTER TABLE sent_sms ALTER COLUMN server_id TYPE VARCHAR(64);
COMMIT;
