-- Migration: 0174_make_bundle_campaign_titles_unique.sql
-- Description: Disambiguate campaign titles that repeat inside the same Bundle
-- by appending a per-Bundle sequence suffix ("Title (1)", "Title (2)", ...).
--
-- Only campaigns attached to a Bundle with a non-blank spec.title are touched.
-- Titles are compared exactly (case-sensitive), matching the campaign list
-- filter in repository/campaign_repository.go. A partial unique index then
-- prevents new duplicate titles inside the same Bundle.
--
-- This migration is data-transforming and irreversible: original titles are
-- not retained. Stop application writers before applying it. Application paths
-- that copy a title into the same Bundle (for example CloneCampaign) must
-- generate a distinct title once the unique index exists.

BEGIN;

DO $$
DECLARE
    item RECORD;
    sequence_number bigint;
    candidate text;
BEGIN
    -- The cursor fixes the set of original duplicates before any updates.
    -- Each lookup sees earlier updates, including names from other groups
    -- whose long titles truncate to the same prefix.
    FOR item IN
        SELECT c.id, c.bundle_id, c.spec->>'title' AS title
        FROM campaigns c
        JOIN (
            SELECT bundle_id, spec->>'title' AS title
            FROM campaigns
            WHERE bundle_id IS NOT NULL
              AND NULLIF(BTRIM(spec->>'title'), '') IS NOT NULL
            GROUP BY bundle_id, spec->>'title'
            HAVING COUNT(*) > 1
        ) duplicates ON duplicates.bundle_id = c.bundle_id
                    AND duplicates.title = c.spec->>'title'
        ORDER BY c.bundle_id, c.id
    LOOP
        sequence_number := 0;
        LOOP
            sequence_number := sequence_number + 1;
            candidate := LEFT(item.title, 255 - LENGTH(' (' || sequence_number || ')'))
                         || ' (' || sequence_number || ')';
            EXIT WHEN NOT EXISTS (
                SELECT 1 FROM campaigns c
                WHERE c.bundle_id = item.bundle_id AND c.spec->>'title' = candidate
            );
        END LOOP;
        UPDATE campaigns SET spec = jsonb_set(spec, '{title}', to_jsonb(candidate), true)
        WHERE id = item.id;
    END LOOP;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS uk_campaigns_bundle_title
    ON campaigns (bundle_id, (spec->>'title'))
    WHERE bundle_id IS NOT NULL
      AND NULLIF(BTRIM(spec->>'title'), '') IS NOT NULL;

COMMIT;
