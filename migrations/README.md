# Database migrations

This directory contains the ordered PostgreSQL schema history for Yamata no
Orochi. The current schema head is:

```text
0180_add_invoice_item_total.sql
0181_create_transaction_invoice_pdfs.sql
0182_create_blocked_audiences.sql
0183_create_campaign_monitoring.sql
0184_create_campaign_reviews.sql
0185_extend_campaign_review_audit.sql
0186_add_campaign_review_auto_approval_audit.sql
0187_raise_transaction_invoice_number_floor.sql
0188_create_customer_line_numbers.sql
0188_external_short_link_click_dead_letters.sql
0189_add_persiafava_sms_provider.sql
0190_restore_sms_server_id_limit.sql
0191_create_line_number_revisions.sql
0192_index_receipt_payment_links.sql
0193_persist_receipt_transaction_links.sql
0194_reconcile_resolved_campaign_reviews.sql
0195_unique_completed_campaign_budget_freeze.sql
0196_retire_cached_transaction_invoice_pdfs.sql
0197_mark_applied_transaction_invoice_floor.sql
0198_create_campaign_tag_action_metrics.sql
0199_backfill_campaign_tag_action_metrics.sql
0200_index_campaign_title.sql
0201_store_campaign_schedule.sql
0202_index_bundle_customer_listing.sql
0203_index_transaction_campaign_id.sql
```

There are 206 numbered up files and 202 numbered down files. Both aggregate
manifests currently include every matching file exactly once.

## Naming and ordering

Most changes use a matching pair:

```text
NNNN_description.sql
NNNN_description_down.sql
```

The history has three duplicate ordinals, so the complete filename—not only the
number—is the migration identity:

- `0024_create_sheba_number_on_customers`
- `0024_create_system_company_and_wallet`
- `0104_create_sent_rubika_messages`
- `0104_create_splus_status_results`
- `0188_create_customer_line_numbers`
- `0188_external_short_link_click_dead_letters`

New changes should use the next unused ordinal (`0204` after the current head),
include a down file whenever rollback is safe, and update both aggregate
manifests. Do not edit a migration that may already have been deployed; add a
corrective migration so every environment retains the same append-only history.

## Aggregate manifests

[`run_all_up.sql`](run_all_up.sql) includes all 206 up files.
[`run_all_down.sql`](run_all_down.sql) includes all 202 available down files
once. Its order is the reverse filename order except for the existing
`0034`/`0035` swap; treat the checked-in manifest order as canonical and review
dependencies before changing it.

Both manifests set psql’s `ON_ERROR_STOP` internally. Supplying
`-v ON_ERROR_STOP=1` on the command line is still recommended for individual
files and makes the intended fail-fast behavior explicit.

Run manifest commands from the repository root because `\i` paths are written
as `migrations/NNNN_description.sql`.

Do not wrap the complete up or down manifest in one outer transaction.
Migration `0126` uses `CREATE/DROP INDEX CONCURRENTLY`, which PostgreSQL forbids
inside a transaction block. Individual migrations that need atomicity declare
their own `BEGIN`/`COMMIT`.

## Choose the correct execution path

### Empty or disposable database

Use the aggregate up manifest to build a new empty schema:

```bash
psql -X \
  -h "$DB_HOST" \
  -p "$DB_PORT" \
  -U "$DB_USER" \
  -d "$DB_NAME" \
  -v ON_ERROR_STOP=1 \
  -f migrations/run_all_up.sql
```

The aggregate is not a database-aware “apply pending” engine. Many historical
migrations are intentionally non-idempotent, and there is no schema migration
table. Do not rerun it against an unknown or partially migrated production
database.

`make migrate` checks PostgreSQL connectivity and invokes the same manifest.
It is appropriate for a known empty/disposable database; the manifest’s
internal `ON_ERROR_STOP` supplies fail-fast behavior.

### Existing production deployment

The production release path is
[`scripts/deploy-production-beta.sh`](../scripts/deploy-production-beta.sh).
It stops both application writers, invokes
[`scripts/init-beta-database.sh`](../scripts/init-beta-database.sh) to apply only
pending migrations, runs a read-only required-schema verification, restarts the
API and isolated scheduler, and runs topology/schema checks.

`init-beta-database.sh` tracks the last successfully applied filename in the
repository-root `.migration_tracker_beta`. That file is operational state, not
a database table and not independent proof of the database schema. The script
sorts complete filenames, which correctly handles the duplicate ordinals.

When branches add migrations before an existing tracker position, filename ordering
cannot prove those migrations ran. In particular, deployments that applied either
`0188` branch before this merge must verify both `customer_line_numbers` and
`external_short_link_click_dead_letters` independently. If either is missing,
follow the individual-migration procedure below before deploying the merged code;
do not move the tracker backwards or replay the full manifest.

Do not delete or fabricate `.migration_tracker_beta`. If it is missing on a
non-empty database, the initializer refuses to replay the history against that
ambiguous state. Restore the tracker from operational records or follow the
restored-database workflow instead.

### Restored production database

Follow [`../PRODUCTION_MIGRATION.md`](../PRODUCTION_MIGRATION.md). During that
workflow, use
[`scripts/apply-yamata-required-migrations.sh`](../scripts/apply-yamata-required-migrations.sh)
with `--repair` only at the documented point with both `yamata-app-beta` and
`yamata-campaign-scheduler-beta` stopped.

The required-migrations helper is deliberately not a general migration engine.
Its default `--verify-only` mode performs catalog checks without modifying the
database. Explicit `--repair` mode requires the Bundle schema from `0111`,
refuses to auto-apply destructive `0119`, applies an idempotent subset needed
through `0152`, validates critical schema and data invariants, and then advances
`.migration_tracker_beta` to at least `0152`. It preserves a valid tracker
already pointing to a later available migration, so the helper cannot move
general migration state backward.

## Applying one migration

Before applying an individual file, verify every predecessor and any data
preconditions in the target database. Stop all application processes that can
write affected tables.

```bash
psql -X \
  -h "$DB_HOST" \
  -p "$DB_PORT" \
  -U "$DB_USER" \
  -d "$DB_NAME" \
  -v ON_ERROR_STOP=1 \
  -f migrations/0128_smart_targeting_phase_preparation.sql
```

Never infer state solely from “table exists”: later migrations can replace
columns, constraints, indexes, and data representations while retaining the
same table.

## Recent rollout notes

### 0203 numeric campaign transaction lookup

Run outside a transaction before deploying the repository changes. The SQL
function accepts malformed metadata as a NULL index key. See [change note](../docs/changes/0220-campaign-transaction-index.md).

### 0202 customer bundle list index

Run outside a transaction. See [change note](../docs/changes/0219-bundle-customer-list-index.md).

### 0201 stored campaign schedule

Run the complete file before upgrading readers. Allow for backfill writes
and use the application time zone for offset-free legacy timestamps.
Roll readers back before dropping the column. See [schedule migration](../docs/changes/0212-stored-campaign-schedule.md).

### 0200 campaign title search

Run outside a transaction after migration 0048. Check index validity after
any interrupted concurrent build. See [rollout and verification](../docs/changes/0211-campaign-title-search.md).

### `0198`: campaign-tag action metrics

Creates `campaign_tag_action_metrics`, keyed by bundle, campaign and tag, with a
stored generated `campaign_atr`. It is populated by the existing action-file
refresh transaction and is read by the campaign tag performance report. Apply
this migration before deploying the updated action-file worker: the refresh now
deletes and reinserts this table inside the same bundle-locked transaction, so
a missing table would fail the refresh. No index is added to any existing
table, and no historical aggregation runs during the migration. Historical
values are populated by migration 0199. The down migration drops only the
new table.

### `0183`: campaign delivery and click-integrity monitoring

Creates uniquely keyed evaluation records and complete per-click discrepancy records for the two daily monitors. Apply this migration before deploying the application; rollback removes all monitoring evaluation and diagnostic history.

### `0182`: globally blocked campaign audiences

Creates the global `blocked_audiences` denylist without changing existing campaigns or their persisted audience allocations. The `audience_id` primary key provides the unique B-tree index used by Standard, Excel, and Smart Targeting eligibility anti-joins. Apply this migration before deploying the backend that references the table. The down migration drops the denylist and its configured audience IDs.

### `0177`: deposit receipt notes

Adds a non-null text note with an empty-string default for existing receipts
and future inserts that omit it. Apply this migration before deploying the
updated application. For rollback, restore the old application before dropping
the column; the down migration permanently discards all stored notes.

### `0176`: exclude empty click recipients

Removes empty-string UIDs from materialized recipients and subtracts one from
only the affected campaigns (floored at zero). Generated click rates update with
the corrected counts. The repair is atomic and idempotent, takes the shared click
materialization advisory lock, and retains raw clicks and the backfill cursor.
Deploy with the new empty-UID filters in both materialization paths. There is no
down migration because restoring invalid counts would reintroduce the bug.

### `0175`: campaign listing indexes

Adds concurrent indexes for latest completed finalization metadata per campaign
and customer-scoped click-rate and update-time ordering. Run outside a transaction.
The down migration removes only these indexes. API optimizations work before the
indexes are installed, but production query performance should be checked after
rollout with representative filters and page sizes.

### `0173`: campaign click-rate materialization

Adds `campaigns.click_count` and the generated `campaigns.click_rate`, a
durable `click_rate_scheduler_state` cursor, a distinct recipient table, and
an event UUID for idempotent local flushes. Existing click history is not
backfilled by the migration: the scheduler folds it in incrementally. The
generated rate updates automatically when either the count or statistics changes.

### `0172`: line-number usage category

Adds `line_numbers.usage_type`, backfilling Candoo rows as `own_users` and all
other rows as `advertising`, then enforcing those two values. New rows default
to `advertising`; application-level creation chooses `own_users` for Candoo
when no usage type is supplied. The down migration drops the column and
permanently discards the configured category.

### `0174`: unique campaign titles per Bundle

Renames campaigns that share the same exact `spec.title` inside one Bundle by
appending a per-Bundle sequence suffix (`Title (1)`, `Title (2)`, ...). Campaigns
without a Bundle and blank titles are left untouched. The suffix keeps the final
title within the API's 255-character limit.

The migration assigns the first unused sequence suffix per Bundle, including
names assigned earlier in the migration (for example, two campaigns titled `A`
next to an existing `A (1)` become `A (2)` and `A (3)`). It then adds the partial
unique index `uk_campaigns_bundle_title` on `(bundle_id, (spec->>'title'))` for
non-blank titles, so future duplicates are rejected by the database. Campaigns
without a Bundle and blank titles are excluded from both the rename and the
index.

The migration has no down migration: the original titles are not retained, so
review the affected rows before applying and back up the `campaigns` table.
Dropping the index alone would not restore the previous titles.

Because duplicates are now rejected by the database, application paths that
copy a title into the same Bundle must generate a distinct one. `CloneCampaign`
appends a random five-character suffix and retries a title collision.

### `0171`: Smart Targeting line colors

The transactional migration backfills Candoo lines as `black` and other lines
as `white-then-pink`, then enforces the two values and a white/pink default.
Stop line-number writers while applying it. The down migration drops the field
and permanently discards its configured values; record them before rollback.

### `0119`: destructive identifier conversion

`0119_convert_bundle_tag_evaluation_ids_to_bigserial.sql` truncates all
smart-tag evaluation runs, events, attempts, batches, and scores before
replacing UUID identifiers with `BIGSERIAL`. The data cannot be translated by
the migration. Back up and explicitly approve that loss before applying it.
The production required-migrations helper verifies `0119` but will not apply it.

### `0126`: concurrent audience indexes

`0126_optimize_campaign_audience_selection.sql` drops two write-amplifying GIN
indexes and builds the high-volume audience eligibility index with
`CONCURRENTLY`. It must run outside a transaction block. Monitor the concurrent
index build and available disk; a failed build can leave an invalid index that
must be inspected before retrying.

### `0131`: PostgreSQL extensions

This migration creates `pg_stat_statements` and `pgstattuple`, which can require
superuser privileges. Creating `pg_stat_statements` is separate from enabling
its server-wide preload and restarting PostgreSQL to query its statistics. For
local setup and recovery instructions, see [Local development](../docs/DEVELOPMENT.md#postgresql-extensions-and-query-statistics).

### `0127`: normalized Bundle allocations

Run `0127_normalize_bundle_audience_allocations.sql` in a maintenance window.
It backfills the normalized member ledger from legacy cumulative arrays and
derives each selection count from the completed ledger. Non-monotonic snapshots,
pre-existing normalized rows, and deleted legacy audience profiles are retained;
an audience is attributed to its earliest persisted snapshot unless an existing
ledger row already owns it.

Duplicate processed-campaign and Bale tracking checkpoints are retained for
delivery/status history. The newest row is elected once as `is_current`, and
partial unique indexes prevent new duplicates. Repository and scheduler paths
operate on the elected rows. Reapplying the migration preserves that election,
which is required because the production helper deliberately reapplies required
migrations.

The down migration reconstructs legacy cumulative arrays and drops the
normalized member ledger. It cannot retain the normalized send-order/audit
representation, so treat rollback as data-transforming and test it with a
backup.

### `0128`: ordered Smart Targeting preparation

`0128_smart_targeting_phase_preparation.sql`:

- adds `sample_size_per_tag` and persisted Test-preview intent to `campaigns`;
- backfills zero-based `selection_order` for every existing
  `campaign_selected_tags` row using row ID order;
- backfills zero-based send order for every normalized Bundle selection member;
- adds uniqueness/non-negative constraints for both orders;
- creates immutable campaign/audience/assigned-tag attribution storage.

The backfill updates both selection tables and creates non-concurrent unique
indexes inside a transaction. Stop writers and schedule a maintenance window
proportional to table size. Check for duplicate order or inconsistent legacy
rows before deployment.

The `0128` down migration drops attribution history, Test-preview state,
per-tag sample size, and both explicit ordering columns. It is structurally
reversible but data-destructive.

## Rollback

Roll back only after stopping writers and confirming that no later migration
still depends on the target change. Apply down files from the head backward:

```bash
psql -X \
  -h "$DB_HOST" \
  -p "$DB_PORT" \
  -U "$DB_USER" \
  -d "$DB_NAME" \
  -v ON_ERROR_STOP=1 \
  -f migrations/0128_smart_targeting_phase_preparation_down.sql
```

`run_all_down.sql` attempts to remove the entire application schema. It is a
destructive teardown tool for disposable databases, not a production rollback
strategy. Take and verify a backup first.

Migration `0050_remove_short_links_indexes.sql` has no checked-in rollback.
Restoring those removed indexes requires a deliberate corrective migration or
manual schema repair based on the preceding schema.

Down files can lose data even when they execute successfully. Review the SQL,
application compatibility, restore point, and rollback acceptance criteria for
every production change.

## Migration history by area

| Range | Main changes |
|---|---|
| `0001`–`0013` | Account types, customers, OTP/session/auth foundations, audit logs, UUIDs, UTC timestamps, and validation changes |
| `0014`–`0020` | Initial SMS campaigns, wallet/accounting, agency commission, payment audit actions, and tax wallet |
| `0021`–`0033` | Agency referrals/discounts, balance snapshots, system identities, transaction types/indexes, admins, line numbers, sessions, and bots |
| `0034`–`0054` | Audience profiles/tags, processed/sent SMS, tickets, short links/clicks/scenarios, crypto payments, job categories, and short-link denormalization |
| `0055`–`0076` | Status jobs/results, campaign statistics, pricing, cancellation, audience cache, multimedia, platform settings, Bale/Soroush Plus delivery, and the generic `campaigns` rename |
| `0077`–`0097` | Legacy FK/table cleanup, deposits/invoices, admin audit actions, base/page prices, ACL requests, permissions, expiry, exports, and refund/invoice audit coverage |
| `0098`–`0106` | Platform-neutral status jobs, tracking IDs, Bale/Soroush Plus/Rubika status data, Rubika sends, campaign test-send auditing, and wallet-charge previews |
| `0107`–`0116` | Bundles, campaign phases, Bundle audience selections, audience scores/statistics, normalized scoring, hidden campaigns, and Bundle audit actions |
| `0117`–`0128` | Smart-tag evaluation, platform-scoped jobs, bigint evaluation IDs, ordered campaign tag selections, explicit targeting methods, exact-capacity generations, processed Bundle linkage, source hierarchy, high-volume audience indexes, normalized append-only Bundle allocations/send order, Test-preview intent, and per-audience tag attribution |
| `0129` | Immediate PayamSMS batch response bodies, response headers, HTTP status, retry counts, and terminal errors for campaign diagnostics |
| `0130` | Durable asynchronous Smart Targeting Test sampling calculations and aggregate per-tag results |
| `0131` | PostgreSQL query observability, redundant audience-index removal, and large-table autovacuum/statistics tuning |
| `0132` | Durable, scheduler-driven Smart Targeting Test Campaign tag CTR reports and materialized Bundle/tag summaries |
| `0133` | Independent Smart Targeting Test sampling allocation fingerprints, decoupling preview jobs from exact-capacity generations |
| `0134` | Bundle-scoped audience exclusions for Smart Targeting Test eligibility |
| `0135` | Durable external short-link publication and synchronization state |
| `0136` | Versioned exact-capacity eligibility with platform colors and Test Bundle exclusions |
| `0137` | Auditable SMS-provider selection and send-attempt persistence |
| `0138` | Smart Targeting Execution tag attribution metrics and delivered-based tag CTR summaries |
| `0139` | Canonical public short-link metadata and explicit campaign test-click exclusion from reporting |
| `0140` | Immutable Smart Targeting Test sample snapshots and releasable pre-execution audience reservations |
| `0141` | Provider-aware Smart Targeting capacity eligibility snapshots |
| `0142`–`0148` | Execution reservation persistence and hardening, Bundle claim guards, interrupted-capacity indexing, and idempotent external short-link allocation |
| `0149` | Bundle-scoped advisory claim locks, replacing per-audience locks to prevent bulk reservation lock-table exhaustion and lock-order deadlocks |
| `0157` | Bundle-scoped overall Smart Targeting tag CTR summaries |
| `0159` | Durable admin short-link CSV upload jobs and retry state |
| `0158` | Cascading Bundle cleanup for overall Smart Targeting tag CTR summaries |
| `0161` | Opaque action-level metadata stored with Bundle action-file uploads |
| `0162` | Deterministic newest-uploaded-first Bundle action-file pagination |
| `0163` | Atomic short-link UID allocation |
| `0164` | Campaign audience click-report audit actions |
| `0165` | Bundle action-metric refresh indexes |
| `0166` | Durable asynchronous campaign audience-report jobs |
| `0167` | Lease-scoped report staging and terminal-job purge indexing |
| `0168` | Per-customer campaign audience-report submission limit index |
| `0174` | Unique campaign titles per Bundle |
| `0175` | Campaign listing and finalization metadata indexes |
| `0176` | Remove materialized empty click recipients and correct counts |
| `0177` | Customer notes on deposit receipts |
| `0182` | Global blocked-audience exclusions for every campaign targeting method |

## Current schema areas

At head, the schema supports:

- customer, admin, and bot identities, sessions, audit logs, permissions, and
  maker-checker ACL requests;
- Bundles and multi-platform campaigns with Test/Execution phases, explicit
  targeting methods, audience selections, scores, and per-platform
  sent-message/status data;
- Bundle smart-tag runs/events/attempts/batches/scores, ordered campaign tag
  snapshots, asynchronous exact-capacity generations, independently
  fingerprinted Test-preview jobs and intent, normalized Bundle audience
  members/send order, and immutable
  audience/tag attribution;
- wallets, immutable transactions, balance snapshots, fiat payments, deposit
  receipts, invoices, crypto payments, taxes, and agency discounts;
- audience profiles, global campaign-audience blocking, tags, source
  hierarchy/statistics, segment factors, page/base prices, platform settings,
  line numbers, short links/clicks,
  multimedia, and tickets.

## Adding a migration

1. Choose the next unused four-digit ordinal.
2. Add the up file and a safe down file when possible.
3. State destructive/data-transforming behavior and operational preconditions
   in SQL comments and this README.
4. Use schema-qualified names where ambiguity is possible.
5. Make a deliberate choice between transactional DDL and concurrent index
   operations; do not mix `CONCURRENTLY` into a transaction.
6. Add the up include to the end of `run_all_up.sql`.
7. Add the down include to the beginning of `run_all_down.sql`, adjusted for
   dependencies when a strict lexical reversal is unsafe.
8. Verify each manifest contains every corresponding file exactly once.
9. Test the up migration and rollback on a disposable copy with
   `ON_ERROR_STOP=1`, including realistic data volume and failure recovery.
10. Run affected application tests and update schema/API/operations docs.

### `0179`: detach invoice audit action

Adds `admin_detach_invoice_from_transaction` to the audit action enum. Apply before deploying the corresponding backend. The down migration is a no-op.

### `0181`: transaction invoice PDF metadata

Tracks staged, ready, and cleanup-pending private PDF files by invoice row and
printable revision. The partial unique index permits one live record per
invoice revision, while cleanup candidates are indexed by status and update
time. The down migration drops the metadata table and does not remove files
from the shared upload volume; remove persisted files separately before
rolling this migration back.

### `0184`: campaign reviews

Stores exactly one review per campaign (`uk_campaign_reviews_campaign_id`), so
repeated finalization attempts cannot start a second evaluation. The row keeps
only the latest outcome of each stage with its score, explanation, and sanitized
error, plus a frozen `input_snapshot`/`input_hash` pair
that a later automatic approval must re-verify. It deliberately stores no
attempt history, no model prompt, and no raw provider body. Progress is
constrained to `processing`, `manual_review`, `approved`, and `superseded`, and
each stage decision is constrained to `pass`, `suspicious`, or `unconfigured`
so a provider outage can never be read as a suspicion verdict. The down
migration drops the table and discards every stored review; reviews are derived
data that a later review run can regenerate.

### `0185`: campaign review audit storage

Adds nullable final-result, score, criteria and approval-progress fields without
converting legacy scores. Adds separate preview attempts and a deduplicated
notification ledger. Preview attempts have independent preparation, review and
delivery states, and a unique customer/idempotency-key constraint. Notification
uniqueness is scoped to campaign, notification kind and normalized recipient.
Rolling back drops these new tables and fields while preserving the original
review rows and legacy probability scores.

### `0186`: campaign review automatic approval audit

Adds the `campaign_review_auto_approved` value to `audit_action_enum` before the
approver writes it. The down migration is intentionally a no-op because
PostgreSQL cannot safely remove enum values in place.

### `0187`: transaction invoice number floor

Adds 1000 to every stored transaction-invoice number, including soft-deleted
invoices, without changing invoice IDs. It then raises the sequence to at least
999 and to the highest shifted number, so the next automatic number is at least
1000 and cannot collide with stored invoices. The down migration is a no-op
because renumbered invoices may already have been issued externally.

### `0188`: customer line-number assignments

Creates `customer_line_numbers` to scope line-number visibility and campaign
sender validation to each customer. The unique `(customer_id, line_number_id)`
constraint and primary key back the customer list and sender lookup. The
migration backfills every existing customer/line pair, including inactive lines,
up to fixed customer and line-number ID cutoffs with `ON CONFLICT DO NOTHING`.
Rows created after those cutoffs are therefore not auto-assigned and require an
explicit assignment. The down migration drops the table and every assignment.

### `0188` external short-link click dead letters

Retains rejected events during click import. The down migration drops the dead-letter table.

### `0196` transaction invoice PDF cache refresh

Retires cached PDFs after invoice renumbering in 0187. The cleanup worker reclaims the old files and downloads regenerate them from the current invoice. Down migration leaves retired cache entries eligible for cleanup.

### 0187 recovery and migration 0197

The original 0187 adds 1,000 to every invoice number each time it runs.
Its down migration leaves issued numbers intact. Never replay 0187 on a
converted database, including after a rollback. A tracker already past 0187
requires only the pending migrations.

When 0187 is pending, the production initializer holds the invoice allocation
lock and stops if the sequence has already reached 999. This can indicate a
commit followed by a failed tracker write, or a busy installation still
awaiting conversion. Keep writers stopped and verify deployment logs and
pre-migration backups. If conversion is confirmed, restore the tracker to the
last verified applied filename. If the database is confirmed to be immediately
before 0187, apply the original file once using the individual migration
procedure and record its successful application before resuming deployment.
If the evidence is inconclusive, leave the migration pending.

0197 sets the sequence minimum to 999 and its restart default to 1000.
It preserves the current position and issued numbers. It cannot prevent
an explicit rerun of the historical SQL. The aggregate manifest is for empty
databases only.
