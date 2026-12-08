# Campaign listing query performance and click-rate ordering

## Problem and behavior

`ListCampaigns` repeated finalization-transaction reads for each price component,
including campaigns whose missing metadata was already known. It also repeated
shared fallback price/settings lookups and loaded unused customer relationships.
The page metadata query returned all historical reservations. Both click-rate
sort options passed an unsupported `clause.Expr` to GORM's `Order`, silently
omitting the requested primary ordering.

## Changes

- Load only the latest non-deleted, completed `freeze` / `campaign_update` /
  `reserve_budget` metadata per campaign. One lateral `ORDER BY id DESC LIMIT 1`
  lookup per requested campaign runs inside a single database query, with a
  narrow metadata projection and a typed array parameter.
- Reuse the page metadata for all three pricing components, including missing
  and invalid results. Individual metadata readers use the same selection rule.
- Cache fallback base prices by platform, line records by value, segment factors
  by platform/level3, and settings by ID for one sequential list response.
  Missing records are cached; errors still fail the response. A new request
  gets a new cache, so changed prices and settings remain visible.
- Use a dedicated display query that preloads the Bundle title and avoids
  customer/account/agency preloads. Other repository consumers keep their
  existing relationships.
- Fix ascending/descending click-rate ordering, preserve NULL placement and
  schedule secondary ordering, and add an ID tie breaker to named list sorts.
- Add migration `0175_optimize_campaign_listing.sql` with concurrent indexes for
  finalization metadata and customer-scoped click-rate/update-time ordering.
  Update both migration manifests and the migration guide.
- Correct three mechanical working-tree compilation errors encountered during
  validation (a campaign pointer argument, an error variable, and selected-tag
  slice pointer assignment). Existing unrelated edits remain in place.

Click count/rate formulas, exact pagination totals, search semantics, and the
schedule ordering policy are retained. The finalization rule deliberately
standardizes all display price components on completed freezes rather than
potentially taking them from different transaction states.

## Validation

- `make ci-test-unit` passed with race detection. Local socket access was needed
  for the suite's `httptest` servers.
- Regression tests cover 100-row query reuse, frozen-price precedence, missing
  metadata/records, request-local freshness, overlapping segment keys and
  platforms, error propagation, narrow preloads, and generated sort SQL.
- The isolated PostgreSQL integration test passed for latest metadata selection
  across historical/failed/debit/deleted records, numeric/string campaign IDs,
  ascending/descending order with NULLs and ties, all three concurrent indexes,
  the metadata index's availability to the planner, and migration rollback.
- `go test -race ./repository`, `go build ./...`,
  `go vet ./business_flow ./repository`, and `git diff --check` passed.
- Both migration manifests were checked against disk: all 177 up files and all
  174 down files are listed exactly once.

The PostgreSQL test uses `YAMATA_CAMPAIGN_LIST_TEST_POSTGRES_DSN`, creates its own
schema, and removes it afterward. It must point at an isolated test database.
The local validation used a disposable PostgreSQL cluster under `/tmp`.

## Rollout and limits

Apply migration 0175 through the normal pending-migration workflow, outside an
outer transaction. Its rollback drops only the added indexes. The code can run
before those indexes exist, but the indexes are needed to bound metadata lookup
cost efficiently at production scale.

A 100-row fixture sharing lookup keys now performs one metadata query and one
lookup for each fallback category. This is query-count evidence, not a measured
production latency improvement. Exact counting, leading-wildcard searches, and
the dynamic schedule expressions can still be expensive for large histories;
representative production query plans should guide further schema or API changes.

The required Graphify refresh could not run: the local CLI is missing and
`make graphify-setup` cannot download its dependency through the sandbox's network
proxy. Source inspection and tests were used instead.
