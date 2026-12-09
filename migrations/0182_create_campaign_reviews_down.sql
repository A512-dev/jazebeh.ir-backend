-- Migration: 0182_create_campaign_reviews_down.sql
-- Description: Drop persisted campaign reviews.
--
-- This permanently discards every review outcome, explanation, error, and input
-- snapshot. Stop campaign finalization writers before rolling back; a later
-- review run can regenerate the rows for campaigns that are reviewed again.

BEGIN;

DROP TABLE IF EXISTS campaign_reviews;

COMMIT;
