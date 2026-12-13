# Smart Targeting Test audience integrity: campaign 1927

These read-only PostgreSQL/psql queries investigate whether campaign `1927` has
exactly `1000` unique audiences for each satisfied selected tag and whether its
audiences are unique within the containing bundle.

A selected tag can be unsatisfied when sampling cannot provide the requested
number of eligible audiences. The application gives satisfied selected tags
exactly `sample_size_per_tag` audiences and unsatisfied selected tags zero. If
the operational requirement is literally 1000 audiences for every selected tag,
an `is_satisfied = false` row is itself a failure even when the count matches
the application's expected zero.

The active sample is resolved through
`campaigns.active_smart_targeting_test_selection_id`. Do not substitute the
latest sampling row: older previews are immutable history, are not bundle
allocations, and may legitimately overlap.

## Run

Set the psql variables before running any query:

```sql
\set campaign_id 1927
\set sample_size_per_tag 1000
```

Alternatively, pass them on each command:

```bash
psql "$DATABASE_URL" \
  -v campaign_id=1927 \
  -v sample_size_per_tag=1000 \
  -f database-investigations/smart-targeting-test-audience-integrity/02_active_sample_per_tag_counts.sql
```

Run the checks in order:

1. `01_campaign_context.sql` must return one row. Confirm `phase = 'test'`, the
   Smart Targeting method, a non-null active selection ID, and
   `configured_for_expected_sample_size = true`. The generation and input-hash
   match columns should also be true. A null active selection means the active
   sample checks cannot run.
2. `02_active_sample_per_tag_counts.sql` should return one row per selected tag,
   each with `passed = true`. It checks both the expected per-tag count and
   uniqueness within that tag.
3. `03_active_sample_duplicate_audiences.sql` should return zero rows. Any row
   identifies an audience assigned more than once in the campaign's active
   sample, with the responsible tags and selection positions.
4. `04_bundle_cross_campaign_audience_reuse.sql` should return zero rows. It
   detects an audience claimed by multiple campaigns in the bundle across
   permanent materialized allocations, active Test reservations, active
   Execution reservations, and committed Execution calculations. Released
   reservations and historical previews are excluded because they are not
   current runtime claims.
5. After scheduler materialization,
   `05_materialized_per_tag_counts.sql` should return `passed = true` for every
   selected tag. This validates `campaign_audience_tag_attributions`, including
   missing tag rows and duplicate audience IDs. Before materialization, zero
   audiences for satisfied tags is not a sampling failure; use query 02 instead.

These queries define the investigation and expected results; they do not record
an executed result for campaign 1927. Capture query output separately as
evidence when the investigation is run against a database.
