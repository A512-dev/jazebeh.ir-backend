# 0215 PostgreSQL query performance audit

Start with the [audience calculation, reservation and dispatch map](../query-audit/audience.md)
for the 20-million-profile test, 100,000-member reservations and the source
locations for the three background queues. The separate SMS test below
measures acknowledgement writes for a 100,000-message campaign.

The clearest read improvement is the customer bundle list. On 100,000
synthetic bundles its page and count together took 8.90 ms. An index matching
the customer and ordering brought the sum of those medians to 0.29 ms.
The most promising write improvement is batching SMS acknowledgements.
The most workload-dependent change is how uploads check previous UIDs.

[Open the searchable inventory](../query-audit/index.html) locally in a
browser. Expand a method for its source location, query expression, possible
callers and a suggested check. The scale tab contains all 29 workloads.
The [measurements](../query-audit/scale.csv), [SQL trials](../query-audit/scale.sql)
and [SMS experiment](../query-audit/sms.go) accompany the report. These
are experiments on disposable tables. No application change or migration
is part of this audit.

## What each proposed change would do

These comparisons describe candidates. The SQL experiments created temporary
indexes only. The table names refer to the current production schema.

| Path | Current behavior | Proposed behavior and constraint |
|---|---|---|
| SMS transaction | The deferred handler checks an earlier error and ignores commit errors | For standalone calls return the transaction helper's error, including commit failures. Propagate loop errors and leave caller-owned transactions to the caller. |
| Campaign transaction search | Filter JSON campaign ID cast to bigint plus source and operation, newest ID first | Keep the predicate and add a matching numeric expression index with ID descending on undeleted rows after checking legacy values. |
| Bundle list and total | Filter by customer and sort the matches | Use one customer, update time and ID index for the page and the count. The count still visits all matches. |
| SMS acknowledgements | One UPDATE per tracking ID | Bind arrays of tracking IDs and response fields, join once per batch, preserve field presence and scope. |
| Bundle title | Apply ILIKE to candidate bundle titles | Use a trigram GIN index to find candidates and recheck ILIKE. |
| Upload duplicates | Deduplicate all prior UIDs and join | For small uploads probe one matching prior UID per input with a lateral LIMIT 1. Keep the join for large uploads. |
| Agency transactions | Compare a bigint cast against an integer expression index | Use the same safe expression on both sides after domain validation. The benchmark added a bigint index. |
| Schedule order | Evaluate time buckets for default sort or sort explicit timestamps | Test separate ordered groups for default sorting. The measured timestamp index serves only explicit ascending order. |
| Boolean wrappers | Count every match then compare with zero | SELECT EXISTS can stop at the first qualifying row. Keep pagination totals exact. |
| Audience ranking | Sort wide profiles before limiting | Project only worker fields. The IDs-first join was slower. See the [paired trials](../query-audit/audience.md). |

The metadata lookup occurs in the [bot price reader](../../business_flow/campaign_bot_flow.go#L268)
as well as the admin flow. For example, the following predicate searches
for a specific campaign's budget reservation. The proposed index can
restrict the candidate IDs before inspecting source and operation. It
does not change which transaction qualifies.

```sql
SELECT * FROM transactions
WHERE (metadata->>'campaign_id')::bigint = $1 AND deleted_at IS NULL
  AND metadata->>'source' = 'campaign_update'
  AND metadata->>'operation' = 'reserve_budget'
ORDER BY id DESC LIMIT 1;

-- Candidate used in the disposable benchmark
CREATE INDEX ON transactions (((metadata->>'campaign_id')::bigint), id DESC)
WHERE deleted_at IS NULL;
```

## How to read the numbers

The table gives median PostgreSQL execution time in milliseconds. Each size
uses N rows per base table. The last column is a separate trial at 100k.
A dash indicates no alternative was measured.

| Read or predicate | 1k | 10k | 100k | 100k with candidate index |
|---|---:|---:|---:|---:|
| Customer bundle page | 0.055 | 0.431 | 4.445 | 0.012 |
| Customer bundle count | 0.049 | 0.424 | 4.452 | 0.280 |
| Bundle title joined to campaigns | 0.337 | 3.438 | 34.480 | 0.489 |
| Campaign transaction by numeric JSON ID | 0.304 | 2.987 | 40.932 | 0.009 |
| Agency customer ID predicate | 0.161 | 1.517 | 20.348 | 0.340 |
| Explicit schedule ascending | 0.129 | 1.234 | 17.004 | 0.012 |
| Default admin schedule | 0.508 | 5.070 | 54.681 | — |
| Common campaign title | 0.459 | 4.374 | 47.467 | — |
| Selective campaign title | 0.413 | 4.002 | 1.403 | — |
| Company name substring | 0.340 | 3.382 | 36.368 | — |
| Active customers | 0.009 | 0.009 | 0.009 | 0.010 |

### Bundle and campaign reads

1. [ListBundles](../../business_flow/bundle_flow.go#L274) counts and then
   loads a page ordered by updated_at and id. The migrated bundles table
   had only its primary key. Trial a B-tree on
   `(customer_id, updated_at DESC, id DESC)` first. The page touched 25 local
   blocks versus 834. Counting still visits every match. Include the separate
   customer preload when profiling the full endpoint. For deep pages, a
   cursor on both order keys avoids discarding the offset, but changes the
   page-number contract.
2. [Campaign filters](../../repository/campaign_repository.go#L636) search
   bundle titles through a join. A GIN trigram index on bundles.title helped
   the selective example. Confirm how often this filter is used before
   paying the write cost. The existing campaign title index shows why
   selectivity matters. The common term matched 99.9% of rows. The rare
   term matched 0.1%. Its timing decreased at 100k, so linear extrapolation
   would be misleading. The company-name experiment covers a single column.
   The full admin OR across first name, last name and company needs its own
   plan before adding three trigram indexes.
3. [Campaign ordering](../../repository/campaign_repository.go#L548) has two
   different workloads. An index on `(scheduled_at, id)` can serve the tested
   explicit ascending order. Descending with NULLS LAST and ascending id
   has different keys. The default order also evaluates current time and
   status. A plain timestamp index cannot supply that order. Test fetching
   ordered IDs first and joining the page to the wide JSON projection.
   If the CASE sort remains dominant, test separate ordered groups for
   missing, future, past and invalid times. Preserve active-status grouping,
   ties and page boundaries. The customer newest trial only measures the
   primary order. The repository adds schedule tie breakers.
4. The extra active-customer index produced no measurable benefit at these
   sizes. Keep the existing access path unless a less active population
   changes the plan.

### Transaction reads

[Admin campaign metadata](../../business_flow/campaign_admin_flow.go#L529)
passes a numeric campaign ID, source and operation. The
[repository](../../repository/transaction_repository.go#L621) casts the JSON
value to bigint. The test requested an old ID in a table where every row
had the requested source and operation. This stresses a backward search for
an early match. At 100k the candidate index reduced 2,713 local block visits
to four. Recent IDs and selective sources can be much cheaper already.

The existing latest-finalization index requires a narrower predicate,
including completed freezes. Only use that path when those conditions
match the business rule. Otherwise compare a numeric expression index
with a typed campaign reference. Check malformed IDs, leading zeros and
overflow before adding a cast index. An invalid existing value can break
the build and future invalid writes can fail. The trial uses only valid IDs.

[Agency discount aggregation](../../repository/transaction_repository.go#L722)
casts metadata customer IDs to bigint. The migrated expression index uses
integer. The trial isolated the bigint predicate, excluding the source,
grouping and joins. Check the actual ID domain and plans before aligning
both expressions. Avoid maintaining two near-identical indexes without
evidence. The wallet history trial likewise omits the metadata disjunction
and exact total. Profile both queries for heavy wallets before changing them.

### SMS processing and other writes

[SMS acknowledgement updates](../../repository/sent_sms_repository.go#L125)
run inside a loop from [two scheduler paths](../../app/scheduler/sms_campaign_scheduler.go#L786).
On a table of 100k messages, the client-side medians below use five runs
after warm-up for small batches and three runs for the full campaign. Both variants used one open transaction, excluded begin
and rollback, and alternated order.

| Updates | Repository loop | UPDATE FROM unnest, up to 1,000 per statement |
|---:|---:|---:|
| 10 | 0.681 | 0.450 |
| 100 | 5.814 | 1.992 |
| 1,000 | 62.232 | 21.027 |
| 100,000 | 5,468.473 | 1,632.614 |

For 100k acknowledgements, the loop sent 100k UPDATE statements. The
prototype sent 100. This covers database acknowledgement work in a single
transaction. It excludes recipient selection, provider latency, sending,
delivery polling and commit. Production scheduler batch sizes may differ.

The prototype checked server ID, error code and description for every
row after every run. It covered unique tracking IDs within one processed
campaign. Production batching also needs optional fields, missing campaign
scope, duplicate IDs with successive partial changes, timestamps and failure
rollback. Preserve the difference between clearing a field and leaving it
untouched. Group compatible rows or pass explicit presence flags.

**Correctness issue found during inspection.** In standalone calls the
deferred transaction handler reads the local err from getDBForWrite.
The loop returns a separate e on failure, so the handler can attempt commit
after an error. It also cannot propagate commit errors through the unnamed
return value. A PostgreSQL statement error commonly aborts the transaction,
but a client-side failure can occur before a statement reaches PostgreSQL.
Test both cases before batching. Scheduler callers supplying an existing
transaction manage its completion separately.

Bale, Rubika and Splus already build CASE expressions across a batch.
Compare a joined input table as batches grow. Preserve each channel's
tracking-ID and latest-row rules. The SMS timing does not transfer to them.

### Uploads and report generation

[StoreUIDsAndResult](../../repository/bundle_action_repository.go#L319)
resolves recipients, then counts validation statuses and duplicates.
The following test isolates previous-file membership and one status count.
N is prior UIDs in one processed file. The fixture also contains two current
files of 10 and N rows. The alternative probes the existing bundle/UID
index and stops at one processed match.

| New UIDs | Candidate | 1k prior | 10k prior | 100k prior |
|---|---|---:|---:|---:|
| 10 | Current distinct join | 0.396 | 3.755 | 45.995 |
| 10 | Indexed lateral probe | 0.043 | 0.042 | 0.048 |
| N | Current distinct join | 0.655 | 6.466 | 78.790 |
| N | Indexed lateral probe | 2.373 | 26.687 | 288.126 |

At 100k new UIDs, probes visited 501,918 local blocks against 3,837 for
the join. Keep the bulk join. Trial probes for small files only after
testing intermediate sizes, multiple previous files, overlap, and bundle
ID consistency between UID rows and parent files. Two sizes do not
establish a safe switching threshold.

The separate delivery-resolution trace reached 25.979 ms for a test
series covering up to 1,001 affected rows. [Metrics refresh](../../repository/bundle_action_repository.go#L476)
materialized the eligible population in a median 3.204 ms over six small
fixture calls. Test four-channel fanout separately. Migration 0132 already
indexes processed campaign, phone and tracking ID. Compare correlated
probes with one join to delivered recipients scoped to the bundle. Keep
immutable attribution and deduplicate recipients across channels.

[Audience report export](../../business_flow/campaign_audience_report_job_flow.go#L497)
uses campaign and UID pagination. The page loop also queries live state by
campaign and bundle. Measure calls per page at high campaign diversity.
Compare a single keyed input relation per page. Retain the job lease,
customer check and campaign-specific UID pairing.

### Other paths to profile

- [Smart targeting](../../repository/smart_targeting_audience_repository.go#L330)
  has separate population counts, percentile fallback and ranked selection.
  Candidate traces returned only one to four rows. Count eligible inputs,
  exclusion hits and sort spills on common and overlapping tags. Reuse
  score bounds only for identical selection inputs. A small LIMIT can
  still require sorting a large eligible population.
- [Short-link allocation](../../repository/short_link_repository.go#L546)
  had a 0.198 ms median and 150.336 ms maximum. The click batch lock had
  a 0.035 ms median and 100.373 ms maximum. Tests deliberately induce
  contention. Measure transaction hold time and pool wait before tuning
  SQL. Preserve allocator collision checks and cursor atomicity.
- The concurrent PersiaFava sequence trace took a median 13.322 ms over
  27 successful calls. Connection setup and scheduling are included.
  Compare a warmed pool with the same concurrency before changing it.
- Exact counts remain necessary for totals. Several boolean wrappers still
  call Count, including [customers](../../repository/customer_repository.go#L299),
  [transactions](../../repository/transaction_repository.go#L552) and
  [sent SMS](../../repository/sent_sms_repository.go#L117). Check actual
  traffic first. The campaign hit trial measured 0.354 ms for a count
  versus 0.005 ms for EXISTS on 1,000 matches. A miss can still scan every
  candidate. The same ratio cannot be assumed for other tables.

## Scope, evidence and reproduction

A Go syntax and type scan of backend revision e8ad91f8 found **603 execution
sites** across 80 files, comprising 561 in repository, 29 in business flows
and 13 in schedulers. It counted GORM terminal operations, SQL driver calls
and COPY steps. Raw query construction followed by Scan counts once.
A site can generate many SQL variants or share a helper. Preloads, hooks,
database triggers, generated statements, migration scripts, external tools
and Redis commands are outside the site count. Typed receiver and method
matches suggested callers for 461 sites. Interface dispatch, generic
repositories and callbacks can obscure or add matches. No caller match
does not establish dead code. Query shapes and checks in the inventory
are heuristic, with source fragments for review.

An opt-in test overlay recorded GORM elapsed time, rows, error state and
the first repository frame. 611 successful and 47 error traces mapped
to exact file and line pairs. One transaction wrapper trace did not match
a terminal operation. 111 sites had successful samples, 20 only errors
and 472 had no matching trace. Errors include expected misses and rollback
tests. The trace combines the suite and a focused rerun with the version
correction below. It excludes direct driver timing. Client elapsed time
may include pool waits, preloads, dry-run construction and scanning.
Rows measure results or affected rows, not table size. No latency is
assigned to unobserved sites. The inventory is a point-in-time snapshot.

The maintained race-enabled unit suite passed. With all repository
PostgreSQL test DSNs configured, 132 top-level tests passed and
TestTagTestPerformanceRepositoryIntegration failed. Its fixture seeds
version 2 while the worker expects 3. A temporary Go overlay changing
the two report versions to 3 made the test pass. The [fixture](../../repository/tag_test_performance_repository_integration_test.go#L328)
requests version 2. The [worker](../../repository/tag_test_performance_repository.go#L278)
releases a mismatched lease and returns without writing metrics, so the
first assertion cannot find Tag A. The same failure occurred at 407dd75d
before the query changes. The checked-in test still needs the correction. No application database was used.

Run the following from the repository root with PGHOST, PGPORT, PGDATABASE
and AUDIT_TEST_POSTGRES_DSN pointing to an isolated PostgreSQL 18 database
migrated through 0201, including pg_trgm.

```sh
psql -Xq -f docs/query-audit/scale.sql > /tmp/query-scale.csv
go run docs/query-audit/sms.go
```

The SQL uses temporary copies with migrated indexes and relaxed non-key
nullability. It disables JIT and parallel gathering, analyzes each size,
warms each query once and records five EXPLAIN ANALYZE runs with node
timing disabled. Local blocks include repeated hits and reads. Each
customer has roughly 1% of rows. Campaigns have one status and unique
times. Payloads are narrow and data is synthetic. Setup, planning, network
transfer, durable writes and concurrent workloads are excluded from SQL
timings. Use production query frequency, total execution time and actual
plans on representative data to prioritize rollout. No production p95 or
per-request latency can be inferred from these trials.
