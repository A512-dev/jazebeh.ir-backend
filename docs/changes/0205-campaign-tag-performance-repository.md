# 0205 Campaign tag performance repository (batch 2)

Batch 2 of the campaign tag performance plan: the read model and repository for
the campaign-specific tag report. Business flow, DTOs and HTTP endpoints follow
in the next batch.

## New files

- `models/campaign_tag_performance.go` — `CampaignTagPerformanceRow`, the report
  read model. Nullable counts, rates and timestamps stay pointers so an
  unavailable measurement (`nil`) is distinct from a measured zero (`0`).
- `repository/campaign_tag_performance_repository.go` —
  `CampaignTagPerformanceRepository` with two operations:
  - `ListCampaignTagPerformance(ctx, query) (rows, total, error)`
  - `SummarizeCampaignSelection(ctx, bundleID, campaignID) (tagIDs, summary, error)`

No existing repository, model or SQL was changed. `CampaignSelectedTagRepository`
and `TagTestPerformanceRepository` are untouched, so selection, recommendations
and existing bundle reports keep their current queries.

## Report query

The query starts from `campaign_selected_tags` so every saved tag appears,
including inactive tags, tags with no attributions and tags absent from current
bundle scores.

- Tag metadata uses snapshot-first precedence:
  `COALESCE(NULLIF(BTRIM(snapshot title),''), NULLIF(BTRIM(tags.display_title),''), tags.name)`
  and `COALESCE(snapshot capacity, tags.audience_count)`.
- CTR joins `campaign_tag_test_performances` on campaign, bundle, tag and the
  campaign's resolved `phase_type` bind. No fallback to bundle CTR.
- ATR joins `campaign_tag_action_metrics` on bundle, campaign and tag. No
  fallback to bundle or tag ATR.
- Attribution counts come from one campaign-scoped grouped subquery joined on
  `assigned_tag_id`, never a per-tag query.

All user values are bound parameters; sort fields are resolved through a fixed
allowlist and each non-ID sort appends `selected.tag_id ASC` with `NULLS LAST`.
The repository rejects an invalid phase (`ErrInvalidCampaignTagPerformancePhase`)
and an unsupported sort (`ErrInvalidCampaignTagPerformanceSort`).

The count query only joins tables required by active filters. Because every
optional join targets a primary or unique key on the right-hand side, pruning
unused joins never changes row cardinality.

## Selection summary

`SummarizeCampaignSelection` returns every saved tag ID in persisted selection
order and a `CampaignSelectedTagSummary` computed from the same snapshot-first
capacity expression as the rows. It deliberately does not filter on tag
activation or current bundle scores.

## Tests

- `repository/campaign_tag_performance_repository_test.go` (dry-run):
  sort allowlist and rejection, query shape and phase bind, count-query join
  pruning per filter, parameterized search/filters, snapshot-first summary
  query.
- `repository/campaign_tag_performance_repository_integration_test.go`
  (skips unless `YAMATA_CAMPAIGN_TAG_PERFORMANCE_TEST_POSTGRES_DSN` is set):
  same tag with different rates across campaigns, test vs execution phase
  isolation, bundle isolation, zero vs null metrics, inactive historical tag,
  live-title fallback, all filters, allowlisted sorting with nulls last,
  pagination, and the snapshot-first summary.

## Query plan check

On a disposable PostgreSQL 16 schema with 100 selected tags for one campaign
and 100,000 attribution rows, `EXPLAIN (ANALYZE, BUFFERS)` for the page query:

- `campaign_selected_tags` and `campaign_tag_test_performances` use their
  `(campaign_id, tag_id)` indexes;
- `campaign_tag_action_metrics` uses the new composite primary key;
- the attribution subquery uses
  `idx_campaign_audience_tag_bundle_assigned_campaign` as an index-only scan;
- execution time was about 6 ms for the page and about 0.06 ms for the
  unfiltered count query.

The attribution grouping still scans one campaign's attribution rows per
request; this is the expected cost documented in the plan and should be
benchmarked at production scale before release.

## Not yet done

- Business flow, DTOs, customer and admin endpoints, dependency injection.
- Historical ATR backfill command and CTR reconciliation checks.
- Swagger regeneration and the frontend integration guide.
