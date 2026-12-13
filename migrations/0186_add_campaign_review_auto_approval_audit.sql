-- Add the audit action before deploying code that approves campaigns through
-- the automatic review path.
ALTER TYPE audit_action_enum ADD VALUE IF NOT EXISTS 'campaign_review_auto_approved';
