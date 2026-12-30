# 0213 Bundle action upload counts

**Reverted.** See [0225](0225-restore-bundle-action-count-queries.md) for timings and the restored query.

## How the query works

StoreUIDsAndResult used six scalar subqueries to count the same file.
The update now assigns six columns from one aggregate. A left join matches
each uploaded UID against distinct UIDs from other processed files in the
same bundle. Without DISTINCT, a UID in three prior files could multiply
the current row and inflate every count. The current file has a unique
constraint on file ID and UID.

COUNT(previous.uid) counts matched rows. Subtracting it from COUNT(*)
gives the new UID count. Filtered counts separately track outside-bundle,
unassigned-tag, missing-delivery and eligible rows. A duplicate can belong
to any of these categories. With no GROUP BY the aggregate still produces
one row of zero counts for an empty upload.

## Before and after the file update

Previously each status had its own scalar subquery. For example, the
eligible count used the following assignment inside the file update.

```sql
eligible_action_uid_count = (
    SELECT COUNT(*) FROM bundle_action_file_uids
    WHERE bundle_action_file_id = f.id AND validation_status = 'eligible'
)
```

Three more subqueries repeated that lookup for other statuses. Two further
counts checked the same prior membership using EXISTS and NOT EXISTS.
The replacement SELECT below returns all six values in assignment order.
Here `f` is the row of `bundle_action_files` being updated.

```sql
SELECT COUNT(*) - COUNT(previous.uid), COUNT(previous.uid),
       COUNT(*) FILTER (WHERE u.validation_status = 'outside_bundle'),
       COUNT(*) FILTER (WHERE u.validation_status = 'unassigned_tag'),
       COUNT(*) FILTER (WHERE u.validation_status = 'missing_delivery'),
       COUNT(*) FILTER (WHERE u.validation_status = 'eligible')
FROM bundle_action_file_uids u
LEFT JOIN (
    SELECT DISTINCT other_u.uid
    FROM bundle_action_file_uids other_u
    JOIN bundle_action_files other_f ON other_f.id = other_u.bundle_action_file_id
    WHERE other_f.bundle_id = f.bundle_id AND other_f.status = 'processed'
      AND other_f.id <> f.id
) previous ON previous.uid = u.uid
WHERE u.bundle_action_file_id = f.id
```

The current file now feeds one aggregate. The database still reads prior
files to build the distinct membership set. Both versions use a single
UPDATE and the same lease guard.

## Consistency and operations

The original row lock, started_at lease, transaction, UID resolution and
final update predicate remain in place. File parsing still supplies totals,
invalid rows and within-file duplicates. This change requires no migration
or worker configuration. Reverting the application restores the previous
query without changing stored results.

The join can use memory or spill when the bundle has extensive history.
Check temporary blocks and rows read with EXPLAIN (ANALYZE, BUFFERS) in a
disposable transaction for both large uploads and small incremental files.

## Verification

Set YAMATA_BUNDLE_ACTION_TEST_POSTGRES_DSN to an isolated database and run
`go test -race ./repository -run 'Test(StoreUIDsAndResult|RefreshBundleActionMetrics|CampaignTagActionMetricsBackfill)' -count=3`.
The upload test checks all ten counters, repeated prior matches, other
bundles, failed files, a stale lease, rollback after duplicate insertion,
a 1,001-UID upload across two batches and replacement with an empty file.
