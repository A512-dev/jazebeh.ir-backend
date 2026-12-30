# 0221 Batch scheduled campaign enrichment

The bot readiness query retains its approved status, one-hour schedule
window, platform filter and descending creation order. Before, for each
Smart Targeting campaign the enrichment ran two selected-tag counts, an
ordered selected-tag lookup and the latest reservation price metadata lookup.
Test-phase intent validation could load the same selected snapshots again.

The new tag query reads the ordered snapshots for all requested campaigns
and returns current availability for each row. It uses the same active live
tag requirement and all-or-nothing fallback when a bundle has no active
scored tags. The flow verifies bundle ownership and rejects any unavailable
tag or empty selection as before. Test intent validation consumes the same
ordered rows and continues using its existing hash and frozen selection rules.

The price query uses the exact original numeric campaign ID, source,
operation, deletion filter and newest transaction ordering.

```sql
SELECT DISTINCT ON ((metadata->>'campaign_id')::bigint)
    (metadata->>'campaign_id')::bigint AS campaign_id, metadata
FROM transactions
WHERE deleted_at IS NULL
  AND metadata->>'source'='campaign_update'
  AND metadata->>'operation'='reserve_budget'
  AND (metadata->>'campaign_id')::bigint=ANY($1::bigint[])
ORDER BY (metadata->>'campaign_id')::bigint,id DESC;
```

The production query also uses the guarded index predicate from 0203.
It does not add completed/freeze restrictions, which would change selection.
Outside an existing transaction a numeric cast failure falls back to the
original individual lookup behavior. Missing or invalid pricing metadata
uses the latest base price, cached by platform for this listing only.

For 100 valid Smart Targeting execution campaigns, the 400 extra queries
become two batch statements plus at most one fallback lookup per platform.
Existing platform settings lookups and other test-phase policy validation
remain. This is a query-count reduction, not a measured endpoint latency.
The tests compare original and batched SQL results, including inactive
tags, score fallback, numeric metadata strings, deletion and order. The
flow test verifies 100 ready campaigns, query-call counts, zero price,
fallback caching and invalid-tag rejection.

## Projected database communication savings

Assume valid Smart Targeting execution campaigns with available price metadata and a 1 ms serial database round-trip. Other query costs and optional platform fallbacks are excluded.

| Ready campaigns | Extra queries before | Extra queries after | Estimated round-trip time saved |
|---:|---:|---:|---:|
| 10 | 40 | 2 | 38 ms |
| 100 | 400 | 2 | 398 ms |
| 1,000 | 4,000 | 2 | 3,998 ms |
| 10,000 | 40,000 | 2 | 39,998 ms |
