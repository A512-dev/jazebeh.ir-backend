# 0202 Query performance review

## Local observations

The local `data/queries.jsonl` file contained 4,024 successful entries from
December 19–26, 2026. The table ranks operations by cumulative logged duration.
The logger omitted fast successes below 10 ms. Counts and timings describe
only logged calls. Overlapping operations can accumulate time concurrently.

| Operation | Entries | Total seconds | Maximum ms |
| --- | ---: | ---: | ---: |
| TagTestPerformance.DiscoverPending | 604 | 120.446 | 84,332 |
| CampaignAudienceReportJob.ReferencedOutputPaths | 8 | 85.992 | 77,155 |
| CampaignTargetingCapacity.ClaimPending | 320 | 40.780 | 8,052 |
| CampaignTargetingExecutionCalculation.ClaimPending | 297 | 39.749 | 8,057 |
| CampaignExecution.RecoverStaleCampaignRuns | 1,842 | 34.262 | 42 |
| CampaignTargetingTestSampling.ClaimPending | 287 | 32.147 | 6,531 |
| CampaignAudienceReportJob.ExpiredOutputPaths | 376 | 23.550 | 7,169 |

The older root-level `queries.jsonl` contained 783 entries on December 15–16.
Discovery peaked at 71 ms there. The two largest December 26 outliers ended
at 14:38:20 Tehran time. Several unrelated claims finished together around
14:35 and 14:45. Repository timings include connection acquisition, lock waits,
application pauses and transaction overhead. These logs cannot identify the
cause. On recurrence correlate timestamps with host suspension, database I/O,
PostgreSQL wait events and pool wait counters. Inspect a representative
`EXPLAIN (ANALYZE, BUFFERS)` for the completed report path lookup on an
isolated copy before adding an index. The cleanup job needs all referenced paths.

## Changes and evidence

Idle stale recovery uses an existence probe before opening a transaction. The original heartbeat and delivery checks remain inside the transaction. A positive probe adds one round trip.

Discovery no longer uses redundant DISTINCT. On PostgreSQL 18 with 20,000 synthetic campaigns and three attributions each, the old plan used a 2,331 kB sort. Five trials per version produced median execution times of 56.827 ms before and 53.469 ms after. Both inserted 20,000 reports. These figures do not predict live latency.

No schema migration is required.

## Verification

Run `make ci-test-unit` and `go test -race ./config ./internal/querylog ./repository .`.
The PostgreSQL tests use a disposable database with
`YAMATA_QUERY_TEST_POSTGRES_DSN`, `YAMATA_CLICK_RATE_TEST_POSTGRES_DSN` and
`YAMATA_RECEIPT_LINK_TEST_POSTGRES_DSN`. They exercise recovery, late discovery,
click imports, rollback and receipt links.
