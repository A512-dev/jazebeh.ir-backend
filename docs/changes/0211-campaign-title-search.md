# 0211 Campaign title substring search

## Query and scope

Campaign listing and pagination counts use the same case-insensitive
substring predicate on `spec->>'title'`. Migration 0200 adds a GIN expression
index with the trigram operator class from migration 0048. It preserves
wildcards, missing titles, and case handling. Exact title uniqueness within
a bundle is still enforced separately. Bundle titles are outside this change.

## Before and after migration 0200

Both versions send the same predicate. For a search for `sale`, the bound
parameter is `%sale%`. The listing selects campaign fields and the pagination
query selects `count(*)`. This example isolates the shared filter.

```sql
SELECT id FROM campaigns WHERE spec->>'title' ILIKE $1;
```

Before 0200 PostgreSQL could narrow the rows with other filters such as
customer ID, then check each candidate title. A leading wildcard prevents
a conventional prefix lookup. The entire change is in the index definition.

```diff
+ CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_campaigns_title_trgm
+     ON campaigns USING gin ((spec->>'title') gin_trgm_ops);
```

After 0200 a selective pattern can produce a bitmap index scan followed
by a heap recheck of the original ILIKE predicate. The index supplies
candidates and PostgreSQL still verifies the match against the actual title.

## Deployment and rollback

Apply `migrations/0200_index_campaign_title.sql` with psql in autocommit mode.
Allow space for the index and additional write work on spec updates. A
concurrent build permits normal writes but can wait on active transactions.
Check the result with

```sql
SELECT indisready, indisvalid FROM pg_index
WHERE indexrelid = 'idx_campaigns_title_trgm'::regclass;
```

Both flags should be true. If interrupted with an invalid index, run
`0200_index_campaign_title_down.sql` outside a transaction before retrying.
The same down file rolls back the optimization without removing pg_trgm.

## Verification

Run `go test -race ./repository -run TestCampaignListingMetadata -count=3`
with YAMATA_CAMPAIGN_LIST_TEST_POSTGRES_DSN pointing to an isolated database
with pg_trgm installed in public. The test checks a mixed-case match across
a word boundary, missing titles, index eligibility with sequential scans
discouraged, and rollback. For realistic timing, leave planner defaults on
and compare EXPLAIN (ANALYZE, BUFFERS) for representative search terms.
Short or common patterns may still favor a sequential scan.

## Measured query timing

Paired synthetic PostgreSQL medians from [0224](0224-query-equivalence-and-savings.md), in milliseconds. See that report for workload and plan limitations.

| Operation | Rows | Before | After | Saved |
|---|---:|---:|---:|---:|
| Title | 1,000 | 0.396 | 0.013 | 0.383 |
| Title | 10,000 | 3.888 | 0.022 | 3.866 |
| Title | 100,000 | 45.760 | 0.109 | 45.651 |
