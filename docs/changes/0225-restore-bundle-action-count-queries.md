# 0225 Restore bundle action upload count queries

Restore the six scalar counts used before ac3c93b0. Duplicate membership uses correlated EXISTS and NOT EXISTS, so small uploads can probe historical membership without constructing the distinct set for the whole bundle. Keep the existing lease, transaction and all six count definitions. The later boolean existence optimization in metrics refresh remains in place.

## Timing comparison

Measured PostgreSQL medians in milliseconds from [0224](0224-query-equivalence-and-savings.md). The restored column is the previously measured original query. The timings are synthetic and exclude upload parsing and writes.

| Historical UIDs | Incoming UIDs | Aggregate (before reversal) | Restored scalar counts | Time saved by reversal |
|---:|---:|---:|---:|---:|
| 1,000 | 10 | 0.412 | 0.417 | -0.005 |
| 10,000 | 10 | 3.597 | 0.084 | 3.513 |
| 100,000 | 10 | 44.475 | 0.089 | 44.386 |
| 1,000 | 1,000 | 0.640 | 1.278 | -0.638 |
| 10,000 | 10,000 | 6.271 | 11.875 | -5.604 |
| 100,000 | 100,000 | 81.458 | 148.765 | -67.307 |

At 100k historical UIDs, the reversal reduces the measured 10-UID query time by 99.8%, with a bulk-query cost increase of 67.307 ms. Restoring the original query removes the small-upload regression. No schema migration is required.

## Verification

The existing upload regression checks repeated matches, validation buckets, empty uploads, stale leases and rollback. Run the upload and action metric integration tests against isolated PostgreSQL.

After reversal, the focused PostgreSQL integration suite ran three times with race detection and passed.
