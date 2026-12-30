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
