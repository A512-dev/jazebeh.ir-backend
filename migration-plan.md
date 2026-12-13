# Yamata no Orochi server migration plan

This is the planning and acceptance checklist for moving the existing production
system to a fresh Linux server. The executable, ordered procedure is
[`PRODUCTION_MIGRATION.md`](PRODUCTION_MIGRATION.md); use that runbook for the
actual backup, restore, import, deployment, and cutover commands. The older
stop-the-world, hand-built-container procedure is not the supported path.

For routine releases after the move, use
[`docs/PRODUCTION_DEPLOYMENT.md`](docs/PRODUCTION_DEPLOYMENT.md). For schema
rules and rollback limitations, use [`migrations/README.md`](migrations/README.md).

## 1. Current production baseline

Confirm these facts against the source host before scheduling the move:

- The project normally lives at `/srv/yamata`; production configuration is the
  protected, non-symlinked `.env.beta` file with `APP_ENV=production` and
  `EXTERNAL_SERVICES_MODE=live`.
- `docker-compose.beta.yml` uses Compose project `yamata-no-orochi`, PostgreSQL
  15 for both the application and GlitchTip, Redis 8, OpenResty/Nginx, a frontend
  image, pgAdmin, Prometheus, Grafana, exporters, cAdvisor, certificate
  monitoring, and an Nginx-to-Sentry forwarder.
- Compose named volumes have the `yamata-no-orochi_` prefix. The isolated
  `yamata-campaign-scheduler-beta` container and its
  `yamata-campaign-scheduler-logs-beta` volume are managed by
  `scripts/deploy-campaign-scheduler-beta.sh`, not by a Compose service.
- The public edge publishes ports 80 and 443. The dedicated pgAdmin proxy
  publishes 14433 only on `PGADMIN_LISTEN_BIND_IP`. PostgreSQL, Redis, pgAdmin,
  the API, monitoring services, and the campaign scheduler publish no host port.
- The four Compose subnets must all be free on the destination:
  `172.28.0.0/28`, `172.29.0.0/28`, `172.30.0.0/24`, and `172.31.0.0/28`.
- The source and destination must have the same CPU architecture. The backup
  includes the Compose images and scheduler image so the destination need not
  rebuild them during recovery.
- TLS material under `/etc/letsencrypt` is restored and validated. Restore and
  deployment do not run `acme.sh`, issue certificates, or install renewal jobs.

The external Rust short-link service is a separate Debian 12 deployment for
`jzbe.ir`; it is not contained in the main-server backup. Plan its availability,
PostgreSQL backup, and durable SQLite click-spool backup separately using
[`external-shortlink/docs/standalone-debian-12.md`](external-shortlink/docs/standalone-debian-12.md).

## 2. Worker ownership must survive the migration

`.env.beta` must keep `CAMPAIGN_EXECUTION_ENABLED=false`. The API owns exact
Smart Targeting capacity, Test sampling, execution calculation, tag-Test
performance, click-rate materialization, audience reports, Bundle action files,
refund reconciliation, smart-tag evaluation, and external short-link sync.

Only `yamata-campaign-scheduler-beta` runs campaign execution. It receives
`CAMPAIGN_EXECUTION_ENABLED=true`, disables all API-owned workers and external
short-link sync, publishes no ports, and calls the API at
`http://app-beta:8080`. PayamSMS and Candoo balance monitors run inside the
campaign-execution process when enabled. There is no current
`CAMPAIGN_SCHEDULER_ROLE` setting.

The restore initially starts the API with its database-job schedulers disabled.
After both selective imports, the production deployment wrapper must recreate
the API from `.env.beta` and then recreate the isolated scheduler. Merely
starting or restarting existing containers does not restore the intended worker
configuration or reload changed environment values.

## 3. Data and recovery-point plan

The migration uses three distinct application database inputs:

1. A separately downloaded custom-format dump of the complete main PostgreSQL
   database. Current `backup-yamata-server.sh` deliberately excludes this dump
   and the scheduled-backup history.
2. A PostgreSQL 17 plain, data-only dump containing only `audience_profiles`.
3. A PostgreSQL 17 plain, data-only scheduler-runtime dump containing the exact
   allowlist in `PRODUCTION_MIGRATION.md`, including
   `payam_sms_send_responses` and excluding `sent_rubika_messages`.

Payam status-job `tracking_ids` hold remaining work after each committed batch;
they are not a complete history. The scheduler-runtime dump includes both
`campaign_status_jobs` and `sms_status_results`, which must be restored together
to preserve the cursor and completed results. The main dump's `sent_sms` rows
are needed for complete provider-status reporting; account for the different
dump recovery points before relying on that report.

The main server archive is an online artifact, not an atomic whole-server
snapshot. It includes the Sentry/GlitchTip dump, Redis RDB snapshots, uploads,
application and proxy logs, Grafana, Prometheus, pgAdmin, available scheduler
logs, certificates, the working tree, file-backed secrets, host configuration,
Docker images, and manifests. Frequently changing files can represent different
instants. The main database recovers to the separately selected dump's recovery
point; writes made after that dump are not recovered by this procedure.

Create the large selective dumps and transfer all artifacts before the downtime
window. Protect every artifact as sensitive: the repository archive includes
`.env.beta`, Git-ignored files, certificates, and secrets. Verify transport
checksums and keep encrypted off-server copies.

## 4. Pre-migration checklist

### Source and artifacts

- [ ] Record the source architecture, running containers, image references,
      Compose project, volume names, network subnets, and free disk space.
- [ ] Select and validate the main custom-format dump with `pg_restore --list`.
- [ ] Configure the Windows batch files without putting passwords in command
      arguments; use `PGPASSWORD` in the caller environment or `pgpass.conf`.
- [ ] Create the audience and scheduler-runtime dumps and record their exact
      filenames and recovery times.
- [ ] Run the current root-level `backup-yamata-server.sh`; do not use
      `--leave-stopped`, which is retained but ignored.
- [ ] Verify the outer `.sha256` file after transfer and let the restore script
      verify every internal payload checksum.
- [ ] Arrange separate backups and continuity for the external short-link VM.

### Destination

- [ ] Install Docker Engine, Compose v2, Python 3, `gettext-base`, OpenSSL, and
      `pv`; verify passwordless sudo where the scripts require it.
- [ ] Use a fresh project path and a host without Yamata containers or volumes
      carrying the source Compose prefix.
- [ ] Confirm all four subnets and required ports are available, including the
      selected pgAdmin host-interface address.
- [ ] Provide enough space for the compressed archive, extracted files, loaded
      images, restored volumes, both PostgreSQL databases, and temporary WAL.
- [ ] Lower DNS TTLs in advance, but do not point production DNS at the
      destination yet.
- [ ] Review firewall, SSH, sudo, and system tuning independently. The restore
      restores data and containers; it is not a complete OS-hardening program.

## 5. Execution order

Follow the commands and failure handling in `PRODUCTION_MIGRATION.md` in this
order:

1. Restore the server archive with the explicit production confirmation and the
   absolute path to the main dump.
2. Let the restore recreate the project, volumes, images, certificates, main
   database, and GlitchTip database. It invokes the required-schema repair
   helper and leaves the periodic backup and isolated scheduler stopped.
3. Install the current operational helpers from the restored tree.
4. Enable temporary PostgreSQL checkpoint tuning and stop both application
   writers.
5. Restore `audience_profiles` first, then scheduler runtime data, each in a new
   transient systemd unit. Never run them concurrently.
6. Reset temporary tuning even after a failure. Keep both writers stopped after
   an import or validation failure.
7. Run `scripts/deploy-production-beta.sh --domain jazebeh.ir`. This applies
   pending normal migrations, recreates the API with its workers enabled,
   recreates the campaign-only scheduler, and runs production checks.
8. Start or verify `postgres-backup-beta`, run the read-only relationship
   checks, and test HTTPS through the destination IP with `curl --resolve`.
9. Stop source writes at the planned cutover, point DNS to the destination, and
   repeat public health and functional checks. Keep the source stopped and
   intact throughout the acceptance window.

Do not run `scripts/init-beta-database.sh` or `scripts/deploy-beta.sh` directly
for the initial restore. Do not replace the canonical scripts with manual
`docker cp`, Redis file injection, or per-service startup instructions.

## 6. Migration-state rules

The current schema head is
`0186_add_campaign_review_auto_approval_audit.sql`. The aggregate up manifest has 188 files,
including duplicate ordinals `0024` and `0104`; the complete filename is the
migration identity. There are 184 down files. The application does not use
`golang-migrate`, does not create `schema_migrations`, and does not automatically
run migrations on startup.

- Production's normal migrator tracks the last applied filename in the protected
  repository-root `.migration_tracker_beta`; this is operational state, not
  independent proof of schema contents.
- The restore-only helper applies an idempotent repair subset through `0152`,
  refuses to apply destructive `0119`, verifies schema/data invariants, and never
  moves a valid later tracker backward.
- The subsequent production wrapper applies pending migrations through the
  checked-in head. Review destructive or data-transforming migrations, especially
  `0119` and `0174`, before that step.
- `scripts/migration-manifest.sh` derives development/staging order from
  `migrations/run_all_up.sql` and rejects missing, duplicate, invalid, or omitted
  numbered up files. Development and staging use their own database-backed
  tracker tables and safety guards.
- Never run the full aggregate manifest against an unknown or non-empty
  production database. Never use `run_all_down.sql` as a production rollback.

## 7. Acceptance criteria

The move is not complete until all of the following pass:

- [ ] `scripts/check-yamata-production.sh /srv/yamata` succeeds, including its
      schema, worker ownership, image identity, network isolation, pgAdmin,
      PostgreSQL capacity, secret-hash, and certificate checks.
- [ ] `/api/v1/health` succeeds both through `curl --resolve` before DNS cutover
      and through public DNS afterward.
- [ ] API and scheduler image IDs match; campaign execution is false in the API
      and true in the scheduler, and every API-owned worker is disabled in the
      scheduler.
- [ ] Audience, selection, processed-campaign, attribution, and sequence data
      are present; both documented broken-foreign-key counts are zero.
- [ ] Uploads and generated audience reports are readable, Nginx configuration
      is valid, Redis responds, and persistent scheduler logs are being written.
- [ ] A controlled campaign/scheduler check confirms execution without enabling
      campaign execution in the API.
- [ ] GlitchTip, Grafana, Prometheus, certificate monitoring, and PostgreSQL
      backups operate; external short-link redirection and authenticated sync
      are checked against their separate deployment.
- [ ] Backup restoration has been tested and the accepted recovery point and any
      intentional data gap are recorded.

No universal downtime estimate is safe: transfer and `COPY` time depend on data
volume, disk, and network. Measure a rehearsal rather than relying on the retired
15–30 minute estimate.

## 8. Rollback and decommissioning

Before cutover, the untouched source remains the rollback target. After cutover,
do not simply point DNS backward if the destination accepted writes: stop writers
and perform an explicit, approved data reconciliation or restore first. Keep DNS
TTLs low until acceptance completes.

Keep the source stopped, accessible, and unchanged until the acceptance window
and backup verification finish. Then revoke source-specific access, retain the
required encrypted backups, document the final recovery point, and only then
decommission it. Raise DNS TTLs after stability is confirmed. Certificate renewal
must be configured separately under an authorized account before restored
certificates expire.
