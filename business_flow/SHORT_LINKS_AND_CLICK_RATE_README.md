# Short links, click collection, and click-rate materialization

## Scope and implementation status

This guide describes the local short-link flow, the separate external short-link service, synchronization, click-rate backfill, and operational risks. It reflects the code in this checkout, including changes that may not yet be deployed. The expected production topology is one Yamata application instance and a separate external short-link service. See [`external-shortlink/README.md`](../external-shortlink/README.md) for that service's deployment and spool operations.

```text
Yamata short-link mapping ──publish──> external service mapping/cache
          │                                   │
 local visit                            external visit
          │                                   │
 resolve in Yamata DB                 external DB or SQLite spool
          │                                   │
 in-memory buffer                     fetch ordered page
          │                                   │
 flush transaction                    import transaction + cursor
          └─────────────┬─────────────────────┘
                        ▼
         short_link_clicks + unique campaign/UID pairs
                        │
                campaigns.click_count
                        │
     statistics.aggregatedTotalSent ──> generated click_rate

Historical short_link_clicks ──bounded backfill──> same unique pairs and counts
```

## Link creation, publication, and visits

Yamata creates short-link mappings with a UID (the short-link code), destination, and campaign and recipient metadata. The allocator and publication paths are in [`bot_short_link_flow.go`](bot_short_link_flow.go), [`admin_short_link_flow.go`](admin_short_link_flow.go), [`external_short_link_publication.go`](external_short_link_publication.go), and [`short_link_repository.go`](../repository/short_link_repository.go). When external publication is in use, the synchronous publication path uploads persisted mappings before treating publication as acknowledged; a background worker retries pending mappings. The external service stores mappings and serves redirects independently.

For a local visit, [`ShortLinkVisitFlow.Visit`](short_link_visit_flow.go) looks up the UID in the Yamata database, constructs a click, tries to enqueue it, and returns the destination even when the buffer rejects the event. **Redirect availability still depends on resolving the mapping:** a failed database lookup or unknown UID cannot produce a destination. The buffer only removes the click write from the request path.

The external service handles its own visits. Its database write can fall back to a durable SQLite WAL spool, whose replay inserts events idempotently; if the spool is unavailable or full, it can also lose clicks. Follow the service's own metrics and logs. Its automated-request handling can record a click while withholding the destination; this differs from the local visit flow. Both downstream metrics apply the production bot/test filter.

## What the count and rate mean

For a campaign, `click_count` is the number of distinct **short-link UIDs** with qualifying recorded clicks. A UID contributes once per campaign, across repeat clicks, batches, and local/external sources. It is not a unique phone-number or person count: a person with multiple codes can contribute more than once. NULL and empty-string UIDs do not contribute, matching campaign click exports. Migration 0176 removes previously materialized empty UIDs and subtracts their contribution from campaign counts. Test clicks and traffic matching the shared automated-traffic rules are excluded. Those rules include user-agent and IP heuristics and therefore can classify some real requests as automated or miss some bots; see [`nonAutomatedClickTrafficSQL`](../repository/campaign_repository.go).

Migration [`0173`](../migrations/0173_create_campaign_click_rate_materialization.sql) creates `campaigns.click_count`, the stored generated `campaigns.click_rate`, and `campaign_click_rate_recipients` with a `(campaign_id, uid)` primary key. The rate is `click_count / statistics.aggregatedTotalSent` when the denominator is positive, otherwise NULL. It is a ratio, not a percentage; the number is not capped at 1. Statistics updates recalculate the generated value automatically, without a click-history scan. Missing or zero denominators are not evidence of zero clicks.

Campaign read and ordering paths use the materialized columns. Customer click shares use lifetime materialized campaign counts, so they are not a period-bounded count. Other click-detail or export paths can still query `short_link_clicks` and may have different performance characteristics.

## Live local buffer and failure behavior

[`internal/clickbuffer/buffer.go`](../internal/clickbuffer/buffer.go) currently uses a 256 MiB estimated reservation, batches of at most 1,000 events, a 10-second periodic interval, a 15-second database timeout per batch, and a 30-second final shutdown flush with retries. Reaching a full batch wakes the worker early. The limit is accounting for buffered data and estimated copies, not a hard cap on Go heap or process RSS. JSON encoding and request allocations also consume memory.

Each accepted event receives a stable UUID. The flush inserts clicks and materializes their unique campaign/UID pairs in one PostgreSQL transaction. A successful commit removes the batch from memory; a failed or ambiguous commit leaves it available for retry with the same UUID. The UUID index and recipient primary key prevent duplicate event insertion and duplicate count increments. A database advisory transaction lock serializes live materialization with historical backfill and external imports. Lock waits are subject to caller deadlines.

At capacity, on malformed input, or after the buffer closes, new local clicks are dropped and the visit still returns the resolved destination. Failed batches stay at the head and are retried; a persistent invalid record or database error can block subsequent buffered events. A crash, forced kill, or host failure loses any accepted but uncommitted in-memory events, without necessarily producing a loss log. An extended outage or sustained arrival rate above flush throughput can cause loss for longer than the normal 10-second interval.

On graceful shutdown, the HTTP server is stopped, historical backfill is stopped, and the buffer is closed and given its final flush before other worker shutdown callbacks. Remaining events are logged and counted as unflushed. In-flight requests after an HTTP shutdown timeout can arrive at a closed buffer and be dropped. Docker's production beta service has a two-minute stop grace period; SIGKILL and an exceeded deployment deadline bypass cleanup.

## Historical backfill and consistency

During migration 0173, `backfill_target_id` is set to the current maximum historical `short_link_clicks.id`. **This cutoff is safe only when all click writers have been stopped and their transactions have finished before migration.** A sequence ID is assigned before commit, so taking the maximum while writers are active can permanently omit a later-committing lower ID. Follow the deployment procedure and verify the writer-stop assumption; do not run the migration against active writers.

The click-rate scheduler reads the fixed target and cursor, then scans successive ID ranges. Each batch inserts previously unseen qualifying campaign/UID pairs, increments counts for the inserted pairs, and advances the cursor in one transaction. A crash or error rolls the transaction back; restart retries from the durable cursor. The cursor is protected by a row lock and a comparison, and the transaction-scoped advisory lock prevents overlapping materialization batches. After reaching the fixed target, the scheduler does not discover arbitrary new clicks by ID: local buffer flushes and external import transactions materialize their own rows. Any new writer that inserts directly into `short_link_clicks` without using those paths must also materialize its rows, or its clicks will be missing from the count.

Live clicks can be included while backfill remains incomplete. Until `yamata_click_rate_backfill_complete` is 1, API counts, rates, customer shares, and rate ordering are partial. The production beta defaults of 5,000 ID positions per batch and 100 batches per one-minute run allow at most 500,000 positions per scheduled run before work and contention; gaps count toward that range and real throughput can be lower. At 100 million consecutive positions, the scheduling cap alone is roughly 200 minutes. Do not equate the cursor distance with a count of rows.

## External synchronization and recovery

When enabled, the mapping scheduler publishes pending Yamata mappings to the external service and marks them published after upload. The click scheduler fetches strictly ordered pages after its durable production cursor. [`ImportPage`](../repository/external_short_link_sync_repository.go) validates page entries and their production mappings, inserts clicks idempotently by `(source, external_click_id)`, materializes the associated campaign/UID pairs, and advances the cursor in a single transaction. Only after that commit does it acknowledge the cumulative ID to the external service. A failed import keeps the cursor unchanged and does not acknowledge the page; a failed acknowledgement after commit is retried, including when the next fetch is empty.

The external source's [`fetch_clicks`](../external-shortlink/src/database.rs) takes a PostgreSQL `SHARE` table lock before reading a page. This waits for active inserts before the page snapshot and temporarily delays new inserts, preventing a committed higher sequence ID from making a lower, still-uncommitted ID disappear behind the cursor. The external redirect service's timed write and spool fallback reduce the redirect impact of that contention, but the latency and spool load must be measured. **The source fix must be deployed to the external service separately**; deploying Yamata alone does not activate it. It cannot restore events already skipped and purged before the fix.

The external service has its own persistent database, SQLite spool, acknowledgement and retention behavior. Do not manually advance a cursor or acknowledge an unimported page merely to clear a backlog: that can make events unavailable for recovery. Investigate logs and repair the source/mapping/data mismatch first, then let the same page retry. Preserve backups and inspect both systems before any manual reconciliation.

## Configuration and monitoring

Application defaults in [`config/production.go`](../config/production.go) enable the click-rate scheduler with a two-minute interval, 5,000 positions per batch, 100 batches per run, and a 30-second batch timeout. [`docker-compose.beta.yml`](../docker-compose.beta.yml) overrides the interval default to one minute. Designate one scheduler owner; staging disables it on its additional campaign worker. External synchronization defaults to **disabled**. When enabled, defaults are one minute for mapping sync, five minutes for click sync, 500 mappings per batch, 1,000 clicks per page, and 1,000 pages per run. It also needs the configured external origin and credentials. Confirm effective environment values rather than relying solely on source defaults.

The [click-rate dashboard](../docker/grafana/dashboards/click-rate.json) and [Prometheus rules](../docker/prometheus/rules/click-rate.yml) cover buffer size, oldest event, drops by reason, flush failures, backfill progress, latency, and recipient-table storage. `yamata_click_buffer_dropped_total` counts known local enqueue losses; `yamata_click_buffer_dropped_by_reason_total` breaks them down. `yamata_click_buffer_shutdown_unflushed_total` and the shutdown log report known events remaining after final flush; a process can exit before Prometheus scrapes the counter. Abrupt process loss cannot be measured exactly from an in-memory buffer. Watch process/container memory and restart/OOM events as well as buffer metrics.

External metrics include the last successful mapping upload and click fetch, imported cursor, and age of the newest click in the most recently imported page. The latter is a sampled page-age measurement, not an authoritative live queue depth or proof that the source has no backlog. Monitor external PostgreSQL, spool age/capacity, sync errors, and acknowledgement failures too. Prometheus rules alone do not ensure notifications: verify that an alert receiver is configured and tested in the deployed monitoring stack. WAL and filesystem panels depend on the corresponding exporter metrics being available.

## Known issues and tradeoffs

1. **High — invalid statistics can block migration or writes.** Migration 0173 casts `statistics->>'aggregatedTotalSent'` to `double precision`. Non-numeric or out-of-range values can fail its table rewrite and later campaign updates. Since materialization updates campaign rows, an affected campaign may also block a batch. Validate and correct historical data before migration and ensure future statistics writers supply a valid denominator. This is not fixed by asynchronous processing.
2. **High — a bad external event can block synchronization.** The external schema permits a 32-character phone number while production `short_link_clicks.phone_number` allows 20; a longer value can fail the entire import page. Missing production mappings, destination or source-ID mismatches, and other invalid rows can have the same head-of-line effect. The transaction rolls back and the source is not acknowledged, preserving data but preventing later pages from progressing. Investigate the failing page and repair the underlying data or mapping before retrying.
3. **Medium — local loss can exceed the normal flush window.** An extended outage, a stuck batch, insufficient throughput, or capacity exhaustion leads to dropped new events; a restart loses all uncommitted buffered events. The 128 MiB reservation is approximate, so it does not prevent an out-of-memory kill. Metrics record known drops but cannot reconstruct lost events; there is no durable incident record for each local dropped click.
4. **Medium — production-scale performance is not established.** Every qualifying unique campaign/UID adds a row and primary-key entry; all click events still create history and index writes. Backfill, live flushes, and external imports serialize on an advisory lock, while the external page lock temporarily blocks its own inserts. At 100M+ clicks, storage, WAL, vacuum, memory, catch-up time, request latency, and contention depend on workload and have not been established by the small integration fixtures. Benchmark with representative data and observe actual metrics. The generated-column rewrite and non-concurrent index builds in migration 0173 can hold locks and consume substantial time and space; schedule downtime and monitor the migration.
5. **Medium — alert delivery and freshness need operational verification.** The dashboard and Prometheus rules provide signals, but notification delivery is not established by these files. Backfill values are partial until completion, the external cursor can lag, and local buffer loss on abrupt process death is not observable exactly. Confirm notifications and inspect both services before declaring counts current.

## Useful checks

- Confirm the migration has completed with all pre-migration click writers stopped; then check backfill target, cursor, and completion in Grafana.
- Check the local buffer drop rate, oldest-event age, flush errors, app logs, memory, and shutdown logs. Preserve logs before restarting an unhealthy process.
- Verify the external service has been deployed with the page-read barrier; check mapping publication, source spool health, fetch/import/acknowledgement logs, and the production cursor.
- Test using isolated PostgreSQL instances: `go test ./internal/clickbuffer ./repository ./app/scheduler ./business_flow ./config`; the repository integration tests require `YAMATA_CLICK_RATE_TEST_POSTGRES_DSN`. External Rust tests run with `cargo test` in `external-shortlink`; ignored PostgreSQL tests require `EXTERNAL_SHORTLINK_TEST_DATABASE_URL` and `--ignored`. Never point integration tests at production.
