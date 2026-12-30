# 0220 Index numeric campaign transaction IDs safely

Financial queries compare the value of metadata.campaign_id as bigint. A
plain numeric expression index would reject a malformed value during index
maintenance, even if a different transaction type can currently store it.
Migration 0203 uses an immutable strict parser that returns NULL for invalid
or out-of-range values. The index excludes missing keys and deleted rows.

The repository retains the original cast and adds an indexable predicate.

```diff
+ AND metadata->>'campaign_id' IS NOT NULL
+ AND (yamata_transaction_campaign_id(metadata->>'campaign_id') = $1
+      OR yamata_transaction_campaign_id(metadata->>'campaign_id') IS NULL)
  AND (metadata->>'campaign_id')::bigint = $1
```

The NULL arm keeps malformed IDs eligible for the existing cast rather
than silently ignoring them. Valid numeric strings, including padding and
leading zeros, retain their numeric matching behavior. The original source,
operation, customer, type, status and deletion filters remain. Error timing
on malformed metadata can still depend on the PostgreSQL plan, as before.

On the synthetic 100k transaction table with one malformed unrelated ID,
a single guarded lookup for an old ID took 0.050 ms versus 36.174 ms in the
original plan. The new plan used two bitmap index probes and two heap blocks.
These are single observations, unlike the earlier five-run audit medians.

Apply 0203 before deploying the repository. Run outside a transaction.
To roll back, first revert the application and then drop the index and
parser with the down migration. The index imposes no new uniqueness
constraint on transactions.

## Measured query timing

Paired synthetic PostgreSQL medians from [0224](0224-query-equivalence-and-savings.md), in milliseconds. See that report for workload and plan limitations.

| Operation | Rows | Before | After | Saved |
|---|---:|---:|---:|---:|
| Transaction | 1,000 | 0.295 | 0.015 | 0.280 |
| Transaction | 10,000 | 2.930 | 0.016 | 2.914 |
| Transaction | 100,000 | 39.599 | 0.017 | 39.582 |
