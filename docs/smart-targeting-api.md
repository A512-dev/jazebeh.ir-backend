# Smart Targeting API

All endpoints require customer JWT authentication and enforce campaign or
Bundle ownership. Routes use the `/api/v1` prefix and return the common
`APIResponse` envelope.

## Endpoint summary

| Method and path | Purpose |
|---|---|
| `GET /bundles/{id}/smart-targeting/tags` | Browse a Bundle’s selectable tags before a campaign exists, optionally with campaign selection state. |
| `GET /campaigns/{uuid}/smart-targeting/tags` | Browse tags plus the campaign’s complete selection state. |
| `GET /campaigns/{uuid}/smart-targeting/selection` | Read the ordered persisted selection. |
| `PUT /campaigns/{uuid}/smart-targeting/selection` | Atomically replace the complete ordered selection. |
| `POST /campaigns/{uuid}/smart-targeting/selection/auto` | Select from the complete filtered/sorted result. |
| `POST /campaigns/{uuid}/smart-targeting/capacity-calculations` | Start or reuse an asynchronous exact-capacity generation. |
| `GET /campaigns/{uuid}/smart-targeting/capacity-calculations` | Read the current/latest generation state. |
| `GET /campaigns/{uuid}/smart-targeting/capacity-calculations/{calculation_id}` | Read one historical generation. |
| `POST /campaigns/{uuid}/smart-targeting/test-sampling-preview` | Start a new immutable asynchronous Test-phase sampling generation. |
| `GET /campaigns/{uuid}/smart-targeting/test-sampling-preview` | Read the current/latest sampling job state. |
| `GET /campaigns/{uuid}/smart-targeting/test-sampling-preview/{calculation_id}` | Read one historical sampling job. |
| `POST /campaigns/{uuid}/smart-targeting/execution-audience-calculations` | Start or reuse an asynchronous, non-reserving Execution audience calculation. |
| `GET /campaigns/{uuid}/smart-targeting/execution-audience-calculations` | Read the current Execution calculation state. |
| `GET /campaigns/{uuid}/smart-targeting/execution-audience-calculations/{calculation_id}` | Read one historical Execution calculation. |

The path column above omits the shared `/api/v1` prefix for readability.

## Tag browsing and selection

Both tag-list endpoints accept:

- `search`: case-insensitive tag name/display-title search, maximum 200
  characters;
- `sort_by`: `tag_capacity`, `bundle_persona_fit_score`,
  `test_phase_avg_ctr`, or `overall_avg_ctr`;
- `sort_direction`: `asc` or `desc`;
- `page`: positive page number, default 1;
- `page_size`: 1–100, default 20; `limit` is a compatibility alias and is
  ignored when `page_size` is supplied.

The Bundle-scoped list additionally accepts:

- `selected_campaign_uuid`: optional UUID of a campaign that belongs to the
  authenticated customer and to the same Bundle. Supplying it adds that
  campaign’s saved selection and scheduler attribution to the response but does
  not filter the table by itself;
- `used_in_campaign`: optional `true`/`false` filter; `true` returns only tags
  saved in the `selected_campaign_uuid` selection. Omitted or `false` lists
  every available tag. Only `true` and `false` are accepted
  (case-insensitive); other values fail with `INVALID_USED_IN_CAMPAIGN`.

Filtering requires campaign context: `used_in_campaign=true` without a campaign
UUID fails with `MISSING_SELECTED_CAMPAIGN_UUID`, and a campaign belonging to
another Bundle fails with `CAMPAIGN_BUNDLE_MISMATCH`; both are HTTP 400.
Unknown or non-owned campaigns keep the existing campaign lookup behavior.
`used_in_campaign` and `capacity` are applied before pagination, so
`pagination.total` counts the filtered rows.

`bundle_persona_fit_score` requires a completed Bundle evaluation.
`test_phase_avg_ctr` reads the last materialized Bundle/tag Test result and is
null until at least one attributed delivery exists. Sorting by that field uses
the materialized value, with unavailable rows last.

The effective tag source is resolved per Bundle:

- if the Bundle has at least one current score whose tag is active, the completed
  score snapshot supplies the fit score and explanation fields, while tag name,
  display title, persona, and capacity are read from the live `tags` row;
- otherwise, active live `tags` rows are used and evaluation fields are null.

Tag metadata is therefore always current: renaming a tag or changing its
audience count is visible immediately without waiting for a new evaluation.
Sources are never partially merged, so a tag created after the evaluation does
not appear while any scored tag remains active. If all scored tags become
inactive, the endpoint falls back to the full active catalog, including newer
tags, and reports `evaluation_available: false`. An unevaluated Bundle defaults to tag ID
ascending. An evaluated Bundle defaults to fit score descending with tag ID as
the stable tie-breaker.

The campaign-scoped list returns `selected_tag_ids` for the entire selection,
not just the current page, plus `selected_tag_count` and
`selected_raw_capacity`. The ID array retains the customer’s selection order
independently of the table’s current search, sort, and pagination. The Bundle
endpoint returns the same three fields whenever `selected_campaign_uuid` is
supplied; without campaign context it returns an empty selection summary.

Each tag row also exposes materialized aggregate fields:

- `total_test_selected_count`, `total_test_sent_count`,
  `total_test_delivered_count`, and `total_test_click_count`;
- `test_phase_avg_ctr`, calculated as total clicks divided by total deliveries.

Rows also report selection and attribution state:

- `used_in_bundle` is true only when the scheduler materialized an audience
  attribution for that Bundle/tag in a running, interrupted, executed, or
  expired campaign; Test and Execution phases both count. Saved selection alone
  does not set it;
- `selected` and `used_in_campaign` are true when the tag is saved in the
  campaign supplying the current list context, and are false when that context
  is absent. The pair is intentionally redundant so both names stay meaningful
  for clients and for the `used_in_campaign` filter;
- `attributed_audience_count` counts persisted scheduler attributions for the
  context campaign, Bundle, and tag across Test and Execution records, so it is
  zero for a selected tag the scheduler has not reached yet and zero without
  campaign context. It is not limited to a phase or campaign status.

The campaign-scoped endpoint additionally exposes `selected_count`,
`sent_count`, `delivered_count`, `click_count`, and `test_campaign_ctr`. These
fields are null until that Campaign's report is prepared. CTR is null—not
zero—when its delivery denominator is zero.

Replace a selection with:

```json
{
  "tag_ids": [42, 7, 19]
}
```

The array must contain 1–10,000 unique, non-zero IDs available from the
Bundle’s effective source. Order is significant. Replacement is permitted only
while the campaign is editable, uses `smart_targeting`, and belongs to the
authenticated customer. Validation and replacement occur atomically.

Automatic selection accepts:

```json
{
  "count": 100,
  "search": "optional filter",
  "sort_by": "tag_capacity",
  "sort_direction": "desc"
}
```

It selects from the entire filtered order, not a visible page, and replaces the
complete selection. If fewer rows match than requested, all matching rows are
selected. `count` must be between 1 and 10,000.

`selected_raw_capacity` sums the current `tags.audience_count` for selected tags
available in the tag table, excluding inactive and otherwise unavailable tags.
It covers the entire available selection regardless of search, capacity filter,
or pagination; `selected_tag_count` still counts all persisted selections.
Null capacities contribute zero. It does not deduplicate
audiences shared across tags and is not the exact usable capacity.

## Exact capacity calculations

Start a generation with an empty body to use the campaign’s persisted
`audience_grades`, or override the campaign’s score-class selection while it is
editable:

```json
{
  "score_classes": ["A", "B"]
}
```

Allowed classes are A, B, and C, case-insensitive on this endpoint. Duplicates
or unknown classes are rejected. An empty effective class selection means all
three classes.

The start endpoint responds with HTTP 202. Calculations are asynchronous and
must be executed by a process with
`SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED=true`. Duplicate starts for the
same inputs reuse or report the active generation rather than creating
parallel work.

Polling responses expose:

- `status`: `not_calculated`, `calculating`, `calculated`, `failed`, `stale`, or
  `expired` as applicable;
- `is_current` and `recalculation_required`;
- selected classes/tag count and timestamps;
- `raw_audience_count`;
- `eligible_unique_audience_count_before_approved_campaign_deduction`;
- `approved_campaign_audience_deduction`;
- `usable_unique_audience_count`;
- sanitized error code/message for failed work.

Count fields are present only for a current calculated generation, so missing
is distinct from a real zero. A calculation is current only while its selected
tags, score classes, platform eligibility, Test Bundle-exclusion mode,
algorithm/input fingerprint, Bundle allocation fingerprint, and expiry still
match. SMS generations use the sender line's `smart_targeting_color_selection`:
`black` selects black audiences; `white-then-pink` selects white and pink.
Missing line configuration defaults to white/pink. This setting is independent
of the SMS provider and does not change standard SMS targeting. Smart Targeting Test
generations also exclude the Bundle audience-exclusion list. Generations
normally expire after 24 hours; a scheduled campaign extends expiry to at
least 24 hours after its scheduled time.

Test finalization uses the preview's tag, score, and color decisions. Before
creating a reservation it checks the global denylist, Bundle exclusions and
competing claims. A conflict requires a fresh preview. Standard tag-based and
Excel/UID targeting also apply the global denylist.
When loading a reserved audience for delivery, the scheduler checks the global
denylist again and skips blocked profiles without replacing them. Persisted
allocations and delivery history remain readable.

Changing selected tags, score classes, or line color selection makes previous results stale. Approved and
not-yet-materialized campaign allocations are deducted to close the
approval-to-scheduler reservation gap. Campaign cost/finalization, approval,
and Execution preparation require a current exact capacity and can return a
pending/recalculation conflict. Test sampling itself does not.

A compatibility path can retain a complete, already reserved Test selection
for a finalized Candoo campaign when its current line selection is black. Its
historical records do not distinguish a pre-policy selection from a later
selection made before a line's color setting changed.

## Campaign fields

Campaign create/update accepts:

```json
{
  "audience_targeting_method": "smart_targeting",
  "bundle_id": 12,
  "phase": "test",
  "selected_tag_ids": [42, 7, 19],
  "sample_size_per_tag": 100,
  "audience_grades": ["A", "B"]
}
```

`audience_targeting_method` values are:

- `standard`: existing level/category/tag filters;
- `smart_targeting`: Bundle-scoped selected tag IDs and exact capacity;
- `excel`: uploaded target audience file.

For create, `selected_tag_ids` is persisted atomically with the campaign. On
update, omission preserves the selection while an explicitly supplied array
replaces it. Only Smart Targeting accepts selected tag IDs.

## Test-phase sampling

A Smart Targeting campaign with `phase: "test"` requires a positive
`sample_size_per_tag`; there is no default. `budget` and a caller-supplied
audience count do not override the derived Test count.

Sampling can be requested before any exact-capacity generation exists. The
POST endpoint responds with HTTP 202 after durably submitting a new generation.
A process with `SMART_TARGETING_TEST_SAMPLING_SCHEDULER_ENABLED=true` executes
sampling asynchronously. A later request supersedes an in-flight prior request
and becomes the only generation eligible to publish the active selection.

Poll the collection GET for the current/latest job or the ID-scoped GET for a
specific historical job. Status is `not_calculated`, `calculating`,
`calculated`, `failed`, or `stale`. Completed result fields are returned only
when `is_current` is true; stale output is deliberately hidden and
`recalculation_required` is true.

Clients must treat GET as read-only: it never queues sampling work. After a
selection or other sampling input changes, and whenever GET reports
`not_calculated`, `stale`, `failed`, or `recalculation_required: true`, submit
one POST to request/retry the generation, then poll only while the returned
job is `calculating`. Repeated POSTs for unchanged input reuse the active job
or a current completed result; clients should nevertheless avoid using polling
as the trigger for POST retries.

The worker processes selected tag IDs in persisted order:

1. choose exactly `sample_size_per_tag` currently eligible audiences for the
   tag; no audience ordering is promised;
2. if the full sample is unavailable, mark the tag unsatisfied and consume no
   partial sample;
3. exclude audiences assigned to each earlier satisfied tag, so first
   successful attribution wins;
4. calculate `effective_audience_count = satisfied_tag_count ×
   sample_size_per_tag` and the campaign cost.

A current calculated response contains the complete sampling order, ordered
satisfied and unsatisfied results, each tag’s display name and available count,
sample size, effective count, and cost.

Every sampling request is an immutable, linearly ordered generation. A
completed generation persists its exact ordered audience IDs and their selected
tag attribution in a private sampling snapshot, as well as the public
satisfied-tag summary, input fingerprint, preview timestamp, and derived
compatibility value `num_audience`. The API never exposes those audience IDs.
Only the newest requested generation may become the campaign's active sample;
an older worker cannot replace it after a newer request. The input fingerprint
covers the campaign, Bundle, ordered selection, sample size, score classes,
and delivery color eligibility. Each completed job also stores its own
Bundle-allocation fingerprint. Editing sampling inputs or changing Bundle
allocation state makes the preview stale; starting an exact-capacity generation
by itself does not.

Finalization requires a current preview with at least one satisfied tag; Test
pricing and finalization do not require a separate exact-capacity generation.
Under the Bundle lock it activates a
releasable reservation for the exact persisted snapshot. At scheduler time,
that reservation is materialized into the normal Bundle audience allocation
ledger and the scheduler sends those stored audiences in the saved order; it
does not sample again or substitute candidates. Rejecting, cancelling, or
expiring a campaign releases an unmaterialized reservation while retaining the
immutable sampling history. Missing/unsafe persisted profiles fail safely and
are never replaced with fresh candidates.

Preview excludes audiences already materialized by earlier Bundle campaigns,
active Test-sample reservations, and audiences in the Bundle exclusion list.
An active reservation prevents another campaign from consuming a finalized
sample before runtime, without making abandoned preview history permanent.

## Execution-phase ordering

For `phase: "execution"`, `sample_size_per_tag` has no effect. Requested
audience count must not exceed the current exact usable capacity. Start an
Execution audience calculation, then poll its collection or ID-specific
endpoint. A process with
`SMART_TARGETING_EXECUTION_CALCULATION_SCHEDULER_ENABLED=true` performs the
expensive non-reserving scan. Finalization must use a `ready` calculation whose
`is_current` is true and `recalculation_required` is false; it does not run the
scan synchronously. The calculation selects by `normalized_score DESC`, null
scores last, with audience ID as the stable tie-breaker.

The short final transaction rechecks the calculation's allocation fingerprint,
Bundle exclusions, phone/tag/color eligibility, active reservations, and
permanent allocations, then persists an immutable header plus the exact
ordered, attributed members with the waiting-for-approval/funds transition.

At scheduler time that reservation is materialized into the normal Bundle
allocation ledger and used for best-effort sending; unreachable recipients are
skipped and are never replaced with newly selected audiences. Rejecting,
cancelling, or expiring an unmaterialized campaign releases it. The Bot API
explicitly sends compatibility version `0` only for campaigns approved before
the migration. Missing, unsupported, stale, partial, or corrupt modern
reservations fail closed and never use legacy scheduler-time selection.

For Test and Execution, preparation writes immutable
campaign/audience/assigned-tag rows to
`campaign_audience_tag_attributions`. A durable scheduler configured with
`TAG_TEST_PERFORMANCE_SCHEDULER_ENABLED=true` observes new clicks and delivery
updates, then recomputes each affected Test or Execution Campaign from its
complete history. The setting name is retained for backward compatibility.
Its polling interval is configured with
`TAG_TEST_PERFORMANCE_SCHEDULER_INTERVAL`. Multi-tag audiences contribute only
to their persisted `assigned_tag_id`; repeated clicks and repeated provider
status rows do not inflate audience-level counts. Test CTR is scoped to the
Bundle's Test Campaigns. Overall CTR is scoped to the same Bundle across both
eligible phases; both divide clicking audiences by delivered audiences and
remain null when the delivery denominator is zero.

Both tag tables default to descending persona-fit score for evaluated bundles
and ascending tag ID otherwise. Explicit metric sorts place nulls last and break
ties by descending persona-fit score, then ascending tag ID. Auto-selection accepts
the same capacity and minimum-score/CTR filters as the bundle table and can
restrict candidates to the existing campaign selection with `used_in_campaign`.
Selecting
tags snapshots the current display title, capacity, persona-fit score, Test CTR,
and overall CTR for historical reports.
