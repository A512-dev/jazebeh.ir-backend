# 0210 ATR query optimization

The action-file refresh now materializes counts grouped by campaign, tag and
phase. Campaign, tag, campaign-tag and bundle ATR queries sum the counts from
that temporary table. Generated rate columns, smart-targeting filtering,
transaction boundaries and bundle-row locking retain their existing behavior.
Empty populations and execution-only tags retain zero counts and null rates.
No migration is required.

## Query comparison

PostgreSQL 18.7, local development and isolated test databases, December 29,
2026. Each version ran six times in alternating order. The table shows the
median of five measured runs after discarding the initial warm-up. Timings
are sums of five SQL statement wall times (temporary table creation and four
metric inserts) measured by psql. Destination tables were temporary copies
with generated columns and indexes copied from the original schema. The
comparison used a fixed timestamp and checked all four output tables in
both directions using `EXCEPT ALL` after every optimized run. All 192
comparisons returned zero differing rows.

| Dataset | Eligible rows | Before (ms) | After (ms) | Time reduction |
| --- | ---: | ---: | ---: | ---: |
| Development bundle 549 | 4,918 | 83.217 | 73.478 | 11.7% |
| Development bundle 553 | 190 | 6.411 | 6.557 | -2.3% |
| Integration fixture bundle 551 | 6 | 3.279 | 2.963 | 9.6% |
| Integration fixture bundle 552 | 1 | 2.094 | 2.124 | -1.4% |
| Empty eligibility fixture | 0 | 1.728 | 1.777 | -2.8% |
| Synthetic eligibility | 10,000 | 10.085 | 7.250 | 28.1% |
| Synthetic eligibility | 100,000 | 60.943 | 21.788 | 64.2% |
| Synthetic eligibility | 1,000,000 | 580.368 | 163.468 | 71.8% |

Development and fixture measurements include the actual eligibility CTE.
Synthetic rows model 20 campaigns and 100 tags with mixed phases, action
flags and targeting methods. Synthetic measurements start from prebuilt
eligible rows to isolate aggregation costs. They include creation of the
old recipient-grain or new grouped-grain temporary table. The five timed
statements exclude setup, deletes, locks, connection acquisition and commit.
Development data was read into session-local tables and transactions rolled
back. No existing development rows were changed.

An additional aggregation-only comparison on the same development rows
showed 3.926 to 1.937 ms for bundle 549 (50.7% reduction) and 1.230 to
1.146 ms for bundle 553 (6.8% reduction), with zero differences in 48
additional comparisons. The full-query improvement depends on how much of
the refresh is spent discovering eligible deliveries. The small regressions
are below 0.15 ms. Bundle lock duration under concurrent access has not been
measured and remains in TODO.md.

## Verification

Integration tests cover shared tags, bundle isolation, smart-targeting-only
backfill, file deletion, rollback, execution-only tag rates and active files
with no eligible deliveries.

All six focused PostgreSQL integration tests passed on the disposable
instance. `go test ./repository -count=1`, `git diff --check` and
`make graphify-update` also passed. Other opt-in integration suites were
not enabled in the full repository package run.

## Follow-up on the latest development demo

The newest demo bundle, `Demo | Trail Store` (553), was created on December
29, 2026. Its three executed smart-targeting SMS campaigns contain 225
attributions and one processed action file with 12 eligible action UIDs.

| Campaign | Phase | Attributed | Eligible deliveries | Actions | ATR |
| --- | --- | ---: | ---: | ---: | ---: |
| 25 | test | 75 | 60 | 3 | 5.00% |
| 26 | execution | 75 | 65 | 4 | 6.15% |
| 27 | execution | 75 | 65 | 5 | 7.69% |
| Bundle 553 | All | 225 | 190 | 12 | 6.32% |

A dedicated rerun alternated both query versions 21 times, discarding the
first pair. The median full eligibility and aggregation sequence was
6.355 ms before and 6.373 ms after (0.018 ms increase, 0.3%). Median
eligibility and temporary table creation alone took 5.286 ms before and
5.236 ms after. At this scale the overall runtime is effectively unchanged.
All 84 bidirectional output comparisons matched. Comparing the optimized
results with the stored development snapshot, excluding refresh timestamps,
also returned zero differences for all four metric tables. The comparison
used temporary tables and rolled back the transaction.
