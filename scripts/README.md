# Production operation scripts

The complete ordered procedure is in
[`PRODUCTION_MIGRATION.md`](../PRODUCTION_MIGRATION.md).

| Script | Purpose |
|---|---|
| `deploy-beta.sh` | Deploy the Compose API stack; stops writers for migrations and allows the API 120 seconds to shut down |
| `ensure-openresty-base-image.sh` | Ensures the local, pinned OpenResty base-image alias used by Nginx builds; pulls upstream only when absent |
| `deploy-production-beta.sh` | Canonical release command; deploys API then recreates isolated campaign workers |
| `deploy-campaign-scheduler-beta.sh` | Recreates the private campaign worker from the API environment, verifying API scheduler ownership and disabling API-owned background jobs on the worker |
| `apply-yamata-required-migrations.sh` | Verifies required schema by default; `--repair` explicitly reapplies the restore/repair subset through 0152 |
| `restore-yamata-audience-profiles.sh` | Atomically restores an `audience_profiles`-only PostgreSQL 17 plain dump |
| `audience-profile-csv-import/run-yamata-audience-profiles-csv-import.sh` | Starts the validated, atomic large-CSV audience-profile upsert in a transient systemd unit |
| `audience-profile-csv-import/monitor-yamata-audience-profiles-csv-import.sh` | Shows the import backend, COPY progress, blockers, and table-maintenance status |
| `audience-profile-csv-import/run-yamata-audience-profiles-batched.fish` | Starts a resumable, sequential 100,000-row atomic audience upsert without stopping application services |
| `restore-yamata-scheduler-runtime-data.sh` | Atomically restores the exact scheduler table set, normalized selection members, audience/tag attribution, audience-spec sources, and sequence counters |
| `run-yamata-data-restore.sh` | Starts either large restore in the background with systemd/journal progress |
| `tune-yamata-restore.sh` | Enables/resets temporary PostgreSQL checkpoint tuning |
| `check-yamata-certificates.sh` | Validates existing certificate/key files; never issues or renews |
| `check-yamata-production.sh` | Read-only topology, scheduler ownership, environment, network, schema, secret-hash, and certificate checks |
| `install-yamata-operations.sh` | Installs restore/check helpers in `/usr/local/sbin` |
| `backup-yamata-audience-profiles.bat` | Creates the Windows PostgreSQL 17 audience-only plain dump |
| `backup-yamata-scheduler-runtime-data.bat` | Creates the Windows PostgreSQL 17 scheduler-table plain dump |
| `rebuild_audience_spec_cache.py` | Rebuilds the short-lived v4 audience-spec Redis cache from validated exports |
| `verify_audience_spec_tag_activity.py` | Verifies cached tag IDs and capacities against JSON and PostgreSQL |
| `extract_pg_dump_copy.py` | Internal allowlist filter used by both selective restore scripts |

Data and repair utilities:

| Script | Purpose |
|---|---|
| `check_campaign_audience_uid_counts.py` | Compares campaign JSONL UID counts with PostgreSQL |
| `push_campaign_stats.py` | Recalculates and pushes persisted campaign delivery statistics |
| `recover_sms_campaign_statistics.py` | Read-only-DB recovery for PayamSMS statuses and statistics for the fixed campaigns 935, 944, 945, 943, 937, 933, and 942; preview by default |
| `export_sms_campaign_provider_statuses.py` | Read-only provider-status export; keep the default inclusion of sent SMS rows because Payam job IDs are reduced as batches complete |
| `report_sms_campaign_statistics.py` | Read-only provider-status statistics using the same message selection as the export |
| `push_campaign_fake_stats.py` | Pushes explicit all-failed statistics with a required message-part count |
| `push_campaign_audience_uids.py` | Resolves and pushes aligned UID/short-code pairs |
| `export_uid_campaign_participation.py` | Creates private, spreadsheet-safe TorobPay participation CSVs |
| `resend_torobpay_sms.py` | Dry-run-by-default, idempotent TorobPay SMS correction/resend tool |
| `resume_sms_campaign.py` | Resumes the unsent tail of one interrupted/running SMS campaign; dry-run by default and writes Go-compatible status jobs |
| `resend_sms_http_400_batches.py` | Dry-run-by-default, read-only-DB recovery sender for exact SMS provider batches which were rejected with HTTP 400 |
| `count_characters.py` | Mirrors campaign SMS character and part calculations |
| `cert_monitor.py` | Checks configured certificates and alerts without logging credentials |
| `nginx_sentry_forwarder.py` | Redacts and forwards bounded Nginx error events to Sentry |

Install the standalone Python dependencies in an isolated environment:

```bash
python3 -m venv .venv
.venv/bin/python -m pip install -r scripts/requirements.txt
```

The audience-cache tools can instead use the smaller
`scripts/requirements-audience-spec.txt` dependency set.

Deployment scripts parse `.env.beta` as strict dotenv data through
`load_dotenv.py`; they never execute it as shell code. Use one `KEY=VALUE` per
line, quote values containing spaces, and do not use shell expansion, command
substitution, or unresolved placeholders copied from `env.template`.

Key rules:

- Keep `CAMPAIGN_EXECUTION_ENABLED=false` in `.env.beta` and the API container.
- Keep Smart Targeting capacity, Test sampling, execution calculation, tag-Test,
  click-rate, audience-report, bundle-action-file, refund, and smart-tag
  scheduling enabled in the API container; the isolated campaign scheduler
  overrides every one to `false`.
- Keep `CLICK_RATE_SCHEDULER_ENABLED=true` on the API. The deployment scripts
  reject an explicitly disabled setting, the isolated worker overrides it to
  `false`, and the production check verifies both containers. Historical click
  counts remain partial until backfill completes; see the
  [click-rate flow](../business_flow/SHORT_LINKS_AND_CLICK_RATE_README.md).
- Keep `CAMPAIGN_DELIVERY_RATE_MONITOR_ENABLED=true` and
  `CAMPAIGN_CLICK_INTEGRITY_MONITOR_ENABLED=true` on the API. They are independent
  of campaign execution. The isolated worker explicitly disables both, and the
  production deployment and checker enforce this single-owner split.
- Stop all click writers before migration `0173` captures its backfill cutoff.
  The API shutdown window permits its in-memory click buffer to flush; a forced
  shutdown can still lose buffered events.
- Keep external short-link sync enabled only in the API container; the isolated
  campaign scheduler always overrides `EXTERNAL_SHORTLINK_ENABLED=false`.
- Run `deploy-production-beta.sh` after every image or environment change.
- Stop `yamata-app-beta` and `yamata-campaign-scheduler-beta` during selective imports.
- Restore audience profiles before scheduler runtime data.
- Never run two imports concurrently.
- For a large audience CSV upsert, stop `yamata-app-beta` and
  `yamata-campaign-scheduler-beta`, take a verified backup, and start the
  detached operation with:

  ```bash
  sudo ./scripts/audience-profile-csv-import/run-yamata-audience-profiles-csv-import.sh \
    /srv/yamata/audience_profiles.csv /srv/yamata \
    yamata-audience-csv-import --confirm-maintenance-window
  ```

  Follow it with `sudo journalctl -u yamata-audience-csv-import -f -o cat`.
  The prefix and suffix SQL files are streamed by the importer through one
  `psql` session so the 14GB host CSV never needs to be copied into the
  PostgreSQL container. The API and campaign scheduler must remain stopped
  until the import finishes; the merge deliberately blocks profile writes and
  `SELECT ... FOR UPDATE` operations on `audience_profiles`.
  See the complete archive, backup, monitoring, failure, and verification
  procedure in
  [`docs/JAZEBEH_AUDIENCE_CSV_IMPORT_RUNBOOK.md`](../docs/JAZEBEH_AUDIENCE_CSV_IMPORT_RUNBOOK.md).
- To replace the complete statistics snapshot and upsert supplied tags and
  tag references, keep both writers stopped and run:

  ```bash
  sudo ./scripts/reference-data-csv-import/run-yamata-reference-data-csv-import.sh \
    /srv/yamata/src_layer_all_stats.csv /srv/yamata/src_reference.csv \
    /srv/yamata/tags.csv /srv/yamata --confirm-maintenance-window
  ```

  The operation validates CSV headers and tag/reference identities before one
  atomic merge. `src_layer_all_stats` is replaced in full because its schema
  has no stable key; `tags` and `src_reference` are upserted by `id`, and rows
  absent from those two CSVs are preserved. The default requires both writers
  to be stopped. `--allow-online-import` is an explicit override for a
  production-load run; it can block writers and fails if it cannot acquire its
  table locks within five seconds.
- Do not use `init-beta-database.sh` for the initial restored production database.
- Use `apply-yamata-required-migrations.sh --repair` only for the documented
  restore/repair workflow with both application writers stopped. Routine
  deployments use its read-only `--verify-only` mode.
- Supply passwords and API credentials through the documented environment variables
  or interactive hidden prompts. Secret-bearing command-line options are intentionally
  unsupported because process arguments may be visible to other users.
- PostgreSQL plain dumps are treated as untrusted input: restores emit only allowlisted
  `COPY public.<table> (...) FROM stdin` sections and execute no dump-provided SQL.

PersiaFava status reporting and export use extended message IDs. Resend and resume reject PersiaFava records until safe replay is supported. The PayamSMS recovery script rejects other providers.
