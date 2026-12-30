# 0224 Query equivalence and savings by commit

The largest measured saving per 100,000-recipient send was 3.641 seconds for SMS acknowledgements. The main regression was a 10-UID incremental upload against 100,000 previous UIDs. It added 44.386 ms. At that history size, two small uploads outweigh one large upload's 67.307 ms saving. Check the actual upload mix before treating the aggregate as a net win.

The action aggregation was subsequently reverted. Its historical trial results remain below for comparison. See [0225](0225-restore-bundle-action-count-queries.md).

## Paired database results

Run `psql -Xq -f docs/query-audit/paired.sql` on an isolated PostgreSQL database migrated through 0203. The [script](../query-audit/paired.sql) uses synthetic temporary tables, checks results, then reports [median milliseconds](../query-audit/paired.csv) from five timed runs per variant after a warm-up. Old runs first, JIT and parallel workers are disabled. The timings measure server execution only. Index construction, write overhead, preloads and HTTP latency are excluded. Differences of a few microseconds and the small fingerprint gain can be noise.

Each cell shows old → new in ms. N denotes rows in the relevant table, historical UIDs for uploads or committed members for the fingerprint. The last column is old minus new at 100k.

| Commit and operation | N = 1k | N = 10k | N = 100k | Saved ms |
|---|---:|---:|---:|---:|
| 27be8d40 selective title count | 0.396 → 0.013 | 3.888 → 0.022 | 45.760 → 0.109 | 45.651 |
| 2c28b473 schedule ascending, first 25 | 3.382 → 0.136 | 44.724 → 1.212 | 623.076 → 16.404 | 606.672 |
| 2c28b473 last-hour window | 0.729 → 0.070 | 7.125 → 0.609 | 81.147 → 10.149 | 70.998 |
| ac3c93b0 N incoming UIDs | 1.278 → 0.640 | 11.875 → 6.271 | 148.765 → 81.458 | 67.307 |
| ac3c93b0 10 incoming UIDs | 0.417 → 0.412 | 0.084 → 3.597 | 0.089 → 44.475 | -44.386 |
| e8ad91f8 customer presence | 0.012 → 0.005 | 0.033 → 0.005 | 0.346 → 0.005 | 0.341 |
| 5ce019f6 customer bundle page | 0.051 → 0.015 | 0.501 → 0.014 | 4.488 → 0.011 | 4.477 |
| 5ce019f6 exact bundle total | 0.048 → 0.013 | 0.473 → 0.030 | 4.584 → 0.261 | 4.323 |
| 19bdff57 latest transaction | 0.295 → 0.015 | 2.930 → 0.016 | 39.599 → 0.017 | 39.582 |
| b3eae060 committed member count | 0.202 → 0.197 | 1.609 → 1.544 | 16.185 → 15.485 | 0.700 |

## What the checks establish

- **Title and schedule.** The same substring matched 0.1% of titles. Common and very short terms can still scan. The window returned identical ordered IDs with exclusive bounds and valid absolute timestamps. The explicit sort returned identical IDs. The listing integration test covers JSON writes, backfill, offsets, clearing, ties and rollback. Invalid times now drop out of ranges where a direct cast could fail. Equal default keys now use ID order. Offset-free legacy values depend on the migration timezone. The sort trial measures explicit ascending order only.
- **Action files.** Both six-counter expressions matched with 50% historical overlap. The integration test also covers repeated historical matches, status buckets, empty input, lease loss and rollback. Building all distinct historical UIDs explains the small-file penalty. The older EXISTS probes could stop early. No upload policy changed during this review.
- **Presence and bundles.** A customer matches 1% of rows. EXISTS stops at a match. Misses may still scan. Integration tests exercise joins, exclusions and transaction visibility. The customer page retains its ID tie-breaker, including duplicate update times. The expected total is N/100. The two bundle operations together save 8.800 ms at 100k.
- **Transactions.** The target is ID 100 with one transaction per campaign. Both reads return the same metadata. Numeric strings, invalid values and index use have dedicated integration coverage. The original cast remains. Malformed data can still raise errors depending on the plan. A recent matching record can make the old descending scan much cheaper.
- **Fingerprint.** The changed grouped join was tested with 100 candidate headers in the bundle and one populated calculation. The inner join and non-null member ID make both counts equal. The repository test also checks missing members, excluded campaigns and the legacy union. Budget zero guaranteed savings here.

## Campaign flow and hypothetical workloads

| Commit | Smaller workload | Larger workload | Evidence |
|---|---|---|---|
| b6b1fba9 SMS | 1k distinct IDs, 61.101 → 22.336 ms | 100k, 5,431.671 → 1,790.787 ms | [Earlier production-method trial](0217-batch-sms-provider-updates.md). Ten identical serial sends would save about 36.4 seconds. |
| fca70d18 dispatch | 10k members avoid 10k repeat reads | 100k avoid 100k repeat reads | [One isolated 100k read](0218-reuse-committed-execution-reservation.md) cost 23.864 ms. A linear 10k estimate is 2.4 ms. Legacy savings are zero. |
| 9c4b94fa ready campaigns | 10 Smart Targeting execution campaigns, 40 → 2 calls | 100 campaigns, 400 → 2 calls | Valid metadata and tags. At 1 ms round-trip cost the avoided waits are 38 and 398 ms before changes in SQL cost. Each distinct fallback platform adds one batch-side call. |

The SMS integration test verified 100k writes, optional fields, campaign scope and ordered duplicate handling. Batch timestamps are shared. Duplicates retain sequential execution. Standalone transaction completion remains a [high-priority issue](0216-sms-transaction-correctness-todo.md).

Ready discovery still selects approved campaigns in the time window. Repository and flow tests cover tag order, inactive tags, score fallback, latest pricing, zero prices and rejection. Reads happen earlier and fallback prices are shared within a listing. Concurrent edits or multiple simultaneous failures can change the observed values or first error. Test-phase policy and platform settings can still issue separate queries.

[Audience selection and reservation](../query-audit/audience.md) still precede dispatch. Review of the scheduler and Materialize confirmed that a modern locked snapshot previously reloaded members and returned without a transition. Legacy headers still materialize. Scheduler tests passed, but this was not an end-to-end concurrent dispatch replay. The 20 million profile capacity trial measures a different population from the 100k selected recipients. None of these commits removes that capacity scan.

3562f2c2 (audit), 1be631b6 (TODO) and 33b01e4f (lock investigation) change no runtime queries and save zero directly. Do not sum transaction lookup savings with batched discovery for the same eliminated calls.

## Validation limits

All migrations applied on a fresh isolated database. Across repository, business_flow and app/scheduler, 705 top-level tests passed with race detection and database fixtures enabled. The live Bale provider test lacked credentials. TestTagTestPerformanceRepositoryIntegration was isolated and failed on a fresh schema with missing Tag A performance. It passed on another fresh schema with only the two fixture calculation versions changed from 2 to 3 via a temporary Go overlay. The tracked fixture remains unchanged. This pre-existing failure prevents a completely green unmodified suite.
