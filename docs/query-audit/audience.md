# Where the audience queries run

For a new Smart Targeting execution campaign, the **worker selects the people**,
**finalization commits the reservation**, and **dispatch reads those same people**.
The campaign send timestamp determines when dispatch can start. Moving that
timestamp does not run the capacity query.

## Query map in execution order

| Stage | Caller and SQL | What happens |
|---|---|---|
| Standard capacity | [Campaign flow](../../business_flow/campaign_flow.go#L2241), [cache](../../business_flow/audience_spec.go#L325), [ListActive](../../repository/audience_spec_repository.go#L48) | On a cache miss, rank src_layer_all_stats by category and calculation time. Go sums matching categories and tags. Excel uses a [separate file count](../../business_flow/campaign_flow.go#L5430). |
| Smart capacity | [Start](../../business_flow/smart_targeting_capacity_flow.go#L292), [poll](../../app/scheduler/smart_targeting_capacity_scheduler.go#L91), [claim](../../repository/campaign_targeting_capacity_repository.go#L207), [worker](../../business_flow/smart_targeting_capacity_flow.go#L958), [count SQL](../../repository/smart_targeting_audience_repository.go#L124) | Claim a calculation, hold a shared bundle lock, count raw and eligible profiles, subtract approved demand, floor at zero, persist the result and allocation fingerprint. |
| Test audience | [Poll](../../app/scheduler/smart_targeting_test_sampling_scheduler.go#L87), [claim](../../repository/campaign_targeting_test_sampling_repository.go#L168), [sampling loop](../../business_flow/smart_targeting_sampling_flow.go#L349), [per-tag SQL](../../repository/smart_targeting_audience_repository.go#L611) | Compute bounds once, then select per tag while excluding earlier picks. The test phase [reserves the preview](../../repository/campaign_targeting_test_sample_selection_repository.go#L200) at finalization, including ID-ordered locks and availability checks. |
| Execution proposal | [Start](../../business_flow/smart_targeting_execution_calculation_flow.go#L103), [poll](../../app/scheduler/smart_targeting_execution_calculation_scheduler.go#L88), [claim](../../repository/campaign_targeting_execution_calculation_repository.go#L157), [ranking SQL](../../repository/smart_targeting_audience_repository.go#L377) | Lease pending work using FOR UPDATE SKIP LOCKED. The [worker](../../business_flow/smart_targeting_execution_calculation_flow.go#L562) selects the requested number by descending score and ascending ID. It assigns the first matching tag, checks for stale inputs, and [persists members](../../repository/campaign_targeting_execution_calculation_repository.go#L173) in batches of 1,000. A 100k proposal needs 100 such batches. |
| Execution reservation | [Finalize](../../business_flow/campaign_flow.go#L780), [validate](../../business_flow/campaign_flow.go#L989), [allocation queries](../../repository/campaign_execution_repository.go#L252), [commit](../../repository/campaign_targeting_execution_calculation_repository.go#L278) | Under the bundle lock, recheck inputs and the allocation fingerprint. Change the ready calculation to committed in the budget transaction. Other campaigns exclude its members. The [older copied-row path](../../repository/campaign_targeting_execution_reservation_repository.go#L142) is a different mechanism. |
| Scheduled dispatch | [SMS poll](../../app/scheduler/sms_campaign_scheduler.go#L197), [ready campaigns](../../business_flow/campaign_bot_flow.go#L93), [range filter](../../repository/campaign_repository.go#L700) | Select approved campaigns for the platform with scheduled_at strictly between one hour ago and now, ordered by creation time. This queries campaigns, not profiles. |
| Use reserved members | [SMS selection](../../app/scheduler/sms_campaign_scheduler.go#L1032), [dispatch](../../app/scheduler/smart_targeting_capacity_candidates.go#L161), [snapshot SQL](../../repository/campaign_targeting_execution_reservation_repository.go#L357), [permanent selection](../../repository/bundle_audience_selection_repository.go#L72) | Lock and load the committed members in selection order, validate them, create the bundle selection, load contact data and save attribution. An existing selection is reused. The [standard candidate query](../../repository/audience_profile_repository.go#L136) instead orders by descending profile ID. |

The capacity and execution queries use array overlap on tags, phone validity,
color and blocking rules. They exclude previous bundle members, active test
and execution reservations, committed execution members, and explicit bundle
exclusions. Some paths retain the current campaign's own reservation.
The reported raw count already applies the contact, color and blocking checks.
An eligible count can exceed usable capacity because approved demand may still
need a deduction.

## Measurements at 20 million profiles

[Seed SQL](audience.sql) creates 20 million narrow synthetic rows with two
tags each, valid contact fields, one color, deterministic scores, a primary
key and a tag GIN index. [The runner](audience.py) takes the population CTEs
from the repository. One committed calculation owns 100,000 profiles from
the common tag. Other exclusion tables are empty. No color restriction was
requested. The common tag matches 2 million profiles and leaves 1.9 million
eligible. The rare tag matches 20,000 and loses none. Neither is a measured
production distribution.

| Statement | Median | Interpretation |
|---|---:|---|
| Claim four pending calculations | 0.187 ms | 100k simplified queue rows, 1,000 pending, no competing worker |
| Count rare tag | 83.410 ms | 20k eligible |
| Count common tag | 2,278.248 ms | 1.9M eligible, all score classes |
| Class A using configured thresholds | 2,564.046 ms | Fixed 0.33 and 0.66 boundaries |
| Class A using percentile fallback | 3,572.249 ms | Computes boundaries from the scored cohort |
| Rank and return 100k profiles | 2,641.238 ms | Current projection |
| Rank IDs then join back | 4,485.282 ms | Same 100k ordered rows, slower despite avoiding temporary writes |
| Lock and read 100k members | 23.864 ms | Uncontended temporary member table, excludes Go decoding and network |

Configured and percentile thresholds can pick different people. They are
existing policy branches, not interchangeable speed optimizations. Keep
the requested score semantics. The time under the shared bundle lock also
includes the deduction queries and result write. These medians cover separate
statements, so adding them does not predict an HTTP or scheduler duration.

## Changes to evaluate against the current path

- **Ready campaign lookup.** The [bot loop](../../business_flow/campaign_bot_flow.go#L124)
  calls [Validate](../../repository/campaign_selected_tag_repository.go#L443)
  twice at the SQL level, [ListSelected](../../repository/campaign_selected_tag_repository.go#L406)
  once and [price metadata](../../business_flow/campaign_bot_flow.go#L268)
  once per valid smart campaign. For 100 such campaigns that is at least
  400 extra queries before optional fallback work. Batch the checks by
  campaign and bundle, keep the same available-tag predicate, return tags
  in selection order, and fetch latest price metadata in bulk with the
  same source and operation. Test an approved-only schedule index against
  the actual one-hour window. The explicit sort benchmark does not cover it.
- **Reservation reload.** Dispatch calls ActiveReservedForCampaign at
  [line 161](../../app/scheduler/smart_targeting_capacity_candidates.go#L161).
  [Materialize](../../repository/campaign_targeting_execution_reservation_repository.go#L513)
  calls it again before returning for a modern snapshot. Reuse the validated
  snapshot inside that transaction for modern calculations. This could
  remove a second load of 100k members. Preserve the legacy transition,
  retry behavior, locks and membership checks.
- **Capacity and contention.** The current shared lock spans counting.
  Compare time waiting for the bundle lock with query time. An optimistic
  count would require revalidation of every eligibility input under lock,
  including profile and block changes. The bundle fingerprint alone does
  not establish that equivalence. Retain the lock until verified.
- **Membership writes.** Compare the existing 100 batches with COPY into
  a transaction-local stage followed by an ordered insert. Keep uniqueness,
  assignment, lease checks and rollback atomic. No write speedup was measured.

## Two additional before-and-after trials

The [execution calculation worker](../../business_flow/smart_targeting_execution_calculation_flow.go#L578)
only consumes ID, tags and score. This separate paired trial reduced median
execution time from 2,591.934 to 2,477.038 ms and peak temporary writes
from 18,205 to 13,497 blocks. It returned identical ordered ID, tag and
score tuples. Keep the wide projection for callers that need contact details.
The modest timing difference needs confirmation on production-shaped data.

```diff
- SELECT id, uid, phone_number, tags, normalized_score
+ SELECT id, tags, normalized_score
  FROM candidate_population
  ORDER BY normalized_score DESC NULLS LAST, id ASC LIMIT 100000
```

The [allocation fingerprint](../../repository/campaign_execution_repository.go#L292)
currently counts committed members per calculation, including when validating
a proposal under the bundle lock. The isolated modern branch took 24.250 ms
for one calculation with 100k members. Reading the requested count from a
simplified header took 0.005 ms. This is a lower bound for a possible change.
A requested count can conceal missing members. Only use a stored **verified**
count if complete membership is enforced and checked for historical data.
Keep the legacy branch and invalidate stale proposals as today.

```diff
- SELECT c.campaign_id, c.id, count(m.id)
- FROM campaign_targeting_execution_calculations c
- JOIN campaign_targeting_execution_calculation_members m ON m.calculation_id=c.id
- WHERE c.bundle_id=$1 AND c.status='committed' GROUP BY c.campaign_id,c.id
+ SELECT campaign_id, id, requested_audience_count
+ FROM campaign_targeting_execution_calculations
+ WHERE bundle_id=$1 AND status='committed'
```

## Reproduction

Use an empty disposable PostgreSQL 18 database migrated through 0201 with
PGDATABASE and connection settings pointing to it. Run from the repository root.

```sh
psql -X -f docs/query-audit/audience.sql
python3 docs/query-audit/audience.py
python3 docs/query-audit/audience.py --worker
```

The seed persists in the disposable database. Each runner session creates
temporary queue and membership tables. Timings use EXPLAIN ANALYZE with node
timing off, one warm-up, three measured executions, 16 MB work memory, JIT
off and no parallel gathering. Ranked variants compare all output positions
and selected fields. The fixtures omit real profile width, production cache
pressure, queue contention, concurrent changes and network transfer.
