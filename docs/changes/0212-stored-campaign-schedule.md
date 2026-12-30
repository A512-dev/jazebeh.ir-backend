# 0212 Stored campaign schedules

## Read and write paths

The default customer and admin sorts previously parsed a JSON timestamp
several times per candidate row. Both now select named repository orders.
Migration 0201 adds a nullable timestamptz to campaigns. A BEFORE trigger
derives it from the JSON spec on insert and on writes to spec or scheduled_at.
This covers SQL imports and older writers. The JSON remains authoritative
and the derived column stays out of Go saves and API responses.

The default sort still puts initiated and in-progress rows last. Within each
group, missing and empty schedules precede upcoming times in ascending order,
past times in descending order, then malformed nonempty values. The remaining
JSON check distinguishes absent schedules from malformed ones. Equal keys
now resolve by ascending ID on both lists. Explicit ascending and descending
orders place nulls last. Range queries use exclusive bounds and skip invalid
times instead of failing a timestamp cast. The current time is evaluated at
query time so a campaign moves into the past without a background update.

## Compatibility on writes

Keep sending `schedule_at` in the campaign spec. [CampaignSpec.Value](../../models/campaign.go)
serializes a non-nil ScheduleAt as JSON. The application still saves the
spec and reads the schedule from it. The write below illustrates both
versions with a minimal replacement spec.

```sql
UPDATE campaigns SET spec = $1::jsonb WHERE id = $2;
-- $1 = {"schedule_at":"2030-01-01T03:30:00+03:30"}
```

Before 0201 the timestamp lived only in JSON. After 0201 the same write
leaves that JSON string intact and the trigger stores the equivalent instant
`2030-01-01 00:00:00+00` in `campaigns.scheduled_at`. A write to the derived
column alone is overwritten from the spec. Clearing the schedule in the spec
clears the column. The backfill and rollback preserve existing JSON.

## Before and after on reads

These fragments show the range predicate and explicit ascending order.
The two range bounds remain exclusive.

```diff
- WHERE (spec->>'schedule_at')::timestamptz > $1
-   AND (spec->>'schedule_at')::timestamptz < $2
+ WHERE campaigns.scheduled_at > $1
+   AND campaigns.scheduled_at < $2

- ORDER BY yamata_try_timestamptz(campaigns.spec->>'schedule_at') ASC NULLS LAST, campaigns.id ASC
+ ORDER BY campaigns.scheduled_at ASC NULLS LAST, campaigns.id ASC
```

The default order has separate keys for upcoming and past schedules.
For example, the upcoming key used to parse a timestamp both to select
the branch and to produce the sort value.

```diff
- CASE WHEN yamata_try_timestamptz(campaigns.spec->>'schedule_at') >= NOW()
-      THEN yamata_try_timestamptz(campaigns.spec->>'schedule_at') END ASC NULLS LAST
+ CASE WHEN campaigns.scheduled_at >= NOW()
+      THEN campaigns.scheduled_at END ASC NULLS LAST
```

The past key uses `< NOW()` and descending order. Both keys now compare
stored values. PostgreSQL still sorts the candidates. Migration 0201 adds
no schedule index.

## Upgrade and reversal

Apply migrations through 0201 before deploying readers. Use the same session
time zone as application writers for legacy timestamps without an offset.
Times with explicit offsets identify the same instant across zones. The
trigger uses the parser installed by 0152. Schema changes commit before the
backfill to release the table lock. The UPDATE invokes the trigger for each
nonempty legacy value with a null projection. Plan for row locks, WAL and
vacuum work on large tables. If interrupted after the trigger commits, rerun
0201 to finish before upgrading the application.

Check for drift with the same timezone settings as the backfill.

```sql
SELECT count(*) FROM campaigns
WHERE scheduled_at IS DISTINCT FROM
      yamata_try_timestamptz(NULLIF(spec->>'schedule_at', ''));
```

Expect zero differences for absolute timestamps. Roll readers back first,
then run 0201_store_campaign_schedule_down.sql. It removes the trigger,
sync function and derived column while retaining the original spec.

## Tests

With YAMATA_CAMPAIGN_LIST_TEST_POSTGRES_DSN set to an isolated database
with pg_trgm, run `go test -race ./repository -run TestCampaignListingMetadata -count=3`.
Coverage includes offset conversion on backfill, insert and edit propagation,
clearing a schedule, malformed values, both explicit orders, default order,
click-rate ties, strict bounds, and rollback. The full up manifest also ran
against a fresh PostgreSQL 18 database.

## Measured query timing

Paired synthetic PostgreSQL medians from [0224](0224-query-equivalence-and-savings.md), in milliseconds. See that report for workload and plan limitations.

| Operation | Rows | Before | After | Saved |
|---|---:|---:|---:|---:|
| Order | 1,000 | 3.382 | 0.136 | 3.246 |
| Order | 10,000 | 44.724 | 1.212 | 43.512 |
| Order | 100,000 | 623.076 | 16.404 | 606.672 |
| Window | 1,000 | 0.729 | 0.070 | 0.659 |
| Window | 10,000 | 7.125 | 0.609 | 6.516 |
| Window | 100,000 | 81.147 | 10.149 | 70.998 |
