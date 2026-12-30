# 0204 Campaign-tag action metrics (batch 1)

Batch 1 of the campaign tag performance plan: the new campaign-scoped,
tag-scoped ATR persistence. Reporting, business flow, HTTP endpoints, backfill
and documentation follow in later batches.

## Schema

`migrations/0198_create_campaign_tag_action_metrics.sql` creates
`campaign_tag_action_metrics`, keyed by `(bundle_id, campaign_id, tag_id)` with
`action_count`, `eligible_delivered_count` and a stored generated
`campaign_atr`. The composite primary key is the only new index; no index is
built on any existing table, and the migration performs no historical
aggregation. The down migration drops only the new table.

`campaign_id` uses `ON DELETE CASCADE`, as specified in the plan, so deleting a
campaign removes its campaign-tag rows. The existing
`bundle_action_campaign_metrics` table has no such cascade and is unchanged.

Both aggregate manifests and `migrations/README.md` register the pair. The
production path (`scripts/init-beta-database.sh`) applies pending migrations by
filename, so no deployment script change is required; the required-migrations
repair helper is intentionally limited to `0152` and is untouched.

## Refresh integration

`repository/bundle_action_repository.go` gains two helpers and one call site
each inside the existing bundle-locked `refreshBundleActionMetrics`
transaction:

- `deleteCampaignTagActionMetrics` runs after the existing campaign and tag
  cleanup and before the no-active-files early return, so deleting or replacing
  the last processed action file removes stale campaign-tag rows.
- `insertCampaignTagActionMetrics` runs after the existing campaign and tag
  inserts and aggregates the already materialized `bundle_action_eligible`
  temporary table by `campaign_id, tag_id`. The expensive delivery join still
  runs once per refresh, and no existing aggregation SQL was rewritten.

The refresh therefore issues two additional statements (9 instead of 7). A
failure of the new insert rolls back the whole refresh, so migration `0198`
must be applied before deploying the updated worker.

`models/campaign_tag_action_metric.go` maps the table. `CampaignATR` is
read-only for GORM because it is a generated column.

## Verified behaviour

The migration and the new aggregation were executed against a disposable
PostgreSQL 16 instance:

- The up migration applies and the down migration drops the table cleanly.
- The aggregation produces independent rows per campaign and tag; a tag shared
  by two campaigns keeps separate counts and rates.
- A tag with eligible deliveries and no matching action stores
  `campaign_atr = 0`, while a zero denominator stores `NULL`.
- The count constraint rejects `action_count > eligible_delivered_count`.
- Deleting a campaign removes its campaign-tag rows.

`repository/bundle_action_repository_campaign_tag_metrics_integration_test.go`
covers the refresh itself against a real database. It applies the shipped
`0198` migration into a disposable schema and asserts that a shared tag keeps
independent campaign rates, that a zero-action tag measures `0`, that bundles
stay isolated, that deleting the last processed file removes the campaign-tag
rows, and that a failing campaign-tag statement rolls the whole refresh back
without publishing a partial snapshot. The tests skip unless
`YAMATA_BUNDLE_ACTION_TEST_POSTGRES_DSN` is set.

`go build ./...`, `go vet ./repository/... ./models/...` and `gofmt` are clean.

## Migration numbering

The migration was renumbered from `0194` to `0196` after the production branch
added `0194_reconcile_resolved_campaign_reviews` and
`0195_unique_completed_campaign_budget_freeze`. The subsequent rebase moved
it to `0198` after the invoice migrations occupied `0196` and `0197`. The
associated backfill now uses `0199`.

## Not yet done

- Report repository, business flow, DTOs, customer and admin endpoints.
- Historical ATR backfill command.
- Swagger regeneration and the frontend integration guide.
