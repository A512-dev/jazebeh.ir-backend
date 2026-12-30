# 0219 Index customer-scoped bundle lists

ListBundles counts the customer matches and retrieves a page.

```sql
SELECT count(*) FROM bundles WHERE customer_id=$1;
SELECT * FROM bundles WHERE customer_id=$1
ORDER BY updated_at DESC,id DESC LIMIT $2 OFFSET $3;
```

The predicates, exact count, ordering and pagination are unchanged.
Migration 0202 adds the composite B-tree (customer_id, updated_at DESC,
id DESC), so PostgreSQL can locate the customer's rows in page order.
The 100k synthetic bundle trial measured 4.445 ms before and 0.012 ms
after for the page, and 4.452 ms before and 0.280 ms after for the count.
The page trial excludes relationship preloads.

Apply the up migration outside a transaction. The index adds storage and
write maintenance. Check indisvalid after a concurrent build. Rollback
drops the index concurrently and has no effect on existing bundle data.

## Measured query timing

Paired synthetic PostgreSQL medians from [0224](0224-query-equivalence-and-savings.md), in milliseconds. See that report for workload and plan limitations.

| Operation | Rows | Before | After | Saved |
|---|---:|---:|---:|---:|
| Page | 1,000 | 0.051 | 0.015 | 0.036 |
| Page | 10,000 | 0.501 | 0.014 | 0.487 |
| Page | 100,000 | 4.488 | 0.011 | 4.477 |
| Total | 1,000 | 0.048 | 0.013 | 0.035 |
| Total | 10,000 | 0.473 | 0.030 | 0.443 |
| Total | 100,000 | 4.584 | 0.261 | 4.323 |
