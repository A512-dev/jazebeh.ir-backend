# 0214 Campaign and bundle existence checks

## Database work

Campaign.Exists and Bundle.Exists now wrap the same filtered GORM queries
in SELECT EXISTS. PostgreSQL can finish when it finds a qualifying row.
Campaign.TitleExistsInBundle retains case-sensitive equality, bundle scope
and the current campaign exclusion. The bundle-action refresh checks for a
processed file before clearing and rebuilding metrics. Its no-file branch
still clears stale rows and writes the inactive summary.

The shared helper builds a fresh outer statement on the same connection
and transaction. The inner SELECT 1 retains model scopes, joins, predicates
and bound parameters. Failed queries return an error to the caller.
Exact counts continue to drive pagination, reporting and validation totals.
No schema changes or public API changes are required.

## Before and after the boolean checks

For example, the bundle refresh binds the bundle ID and the processed
status. Previously Go compared the returned count with zero. Now PostgreSQL
returns a boolean and can stop on the first match.

```diff
- SELECT count(*) FROM bundle_action_files
- WHERE bundle_id = $1 AND status = $2;
+ SELECT EXISTS (
+     SELECT 1 FROM bundle_action_files
+     WHERE bundle_id = $1 AND status = $2
+ );
```

The same change applies to filtered campaign and bundle lookups. Exact
title checks keep the edit exclusion inside the subquery so the campaign
being edited cannot match itself.

```diff
- SELECT count(*) FROM campaigns
- WHERE bundle_id = $1 AND spec->>'title' = $2 AND id <> $3;
+ SELECT EXISTS (
+     SELECT 1 FROM campaigns
+     WHERE bundle_id = $1 AND spec->>'title' = $2 AND id <> $3
+ );
```

## Observability and rollback

Filtered boolean checks now log Campaign.Exists and Bundle.Exists instead
of appearing as Count calls. Title checks keep their existing log label.
Empty results may still require examining every candidate. Compare plans
for broad matches and misses separately. Roll back by reverting this commit,
without any data conversion.

## Verification

Point YAMATA_BUNDLE_ACTION_TEST_POSTGRES_DSN at a disposable PostgreSQL
database and run
`go test -race ./repository -run 'Test(CampaignAndBundleExists|RefreshBundleActionMetrics)' -count=3`.
The tests compare positive and negative joined filters with exact counts,
exercise cross-bundle titles, case sensitivity, exclusion during edits,
uncommitted changes, rollback and cancellation. The refresh tests cover
processed files, the final file disappearing and failed metric publication.

## Measured query timing

Paired synthetic PostgreSQL medians from [0224](0224-query-equivalence-and-savings.md), in milliseconds. See that report for workload and plan limitations.

| Operation | Rows | Before | After | Saved |
|---|---:|---:|---:|---:|
| Presence | 1,000 | 0.012 | 0.005 | 0.007 |
| Presence | 10,000 | 0.033 | 0.005 | 0.028 |
| Presence | 100,000 | 0.346 | 0.005 | 0.341 |
