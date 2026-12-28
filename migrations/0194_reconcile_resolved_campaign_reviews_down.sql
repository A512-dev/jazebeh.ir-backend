-- Corrected historical records retain their resolved state.
ALTER TABLE campaign_reviews DROP CONSTRAINT ck_campaign_reviews_superseded_approval;
