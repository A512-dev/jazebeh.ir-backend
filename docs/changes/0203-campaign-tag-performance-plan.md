# 0203 Campaign tag performance plan

The existing tag report displays bundle averages for tags selected in a
campaign. The planned report will return campaign-specific counts and rates
for every saved tag. This note records the design only.

## Additive queries

- **CTR** — Add a dedicated report query starting from `campaign_selected_tags`.
  Left join `campaign_tag_test_performances` by campaign, bundle, tag and the
  campaign's actual phase. Expose `test_campaign_ctr` as `campaign_ctr` for both
  test and execution campaigns. Preserve the existing scheduler, materialization
  SQL and tag-list queries.
- **ATR** — Add `campaign_tag_action_metrics` keyed by bundle, campaign and tag.
  Within the existing locked refresh transaction, delete this bundle's rows
  before the no-active-files branch. When files are active, insert counts
  grouped by campaign and tag from `bundle_action_eligible`. Keep all existing
  SQL intact. Backfill historical bundles separately. The shared aggregation
  optimization is deferred in [TODO.md](../../TODO.md).

## API and verification

Use `GET /api/v1/campaigns/{uuid}/smart-targeting/tag-performance` and the
admin equivalent under `/api/v1/admin/campaigns/{id}/smart-targeting/tag-performance`.
Report clients should use the campaign rates and matching counts. Keep bundle
APIs unchanged. Return null for unavailable rates and zero for measured zero.

Test a shared tag with different rates across test and execution campaigns,
saved tags without deliveries, last-file deletion and repeat backfills.
Verify that all existing report results remain unchanged.
