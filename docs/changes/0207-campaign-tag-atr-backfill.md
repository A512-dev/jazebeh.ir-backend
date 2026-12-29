# 0207 Campaign-tag ATR backfill

Migration 0199 populates historical campaign-tag ATR for bundles with processed
action files. It uses the existing eligibility rules and bundle lock, and
restricts new metric rows to Smart Targeting campaigns. It runs in a single
transaction, which can extend deployment time for large bundles. The action
refresh applies the same targeting restriction. The migration is repeatable
and preserves existing campaign, tag and bundle aggregation queries.

Historical ATR uses delivery status available at migration time. The existing
CTR scheduler discovers attributable Smart Targeting campaigns and handles
pending or retryable reports. PostgreSQL fixture tests cover the migration
running twice and the Smart Targeting restriction.
