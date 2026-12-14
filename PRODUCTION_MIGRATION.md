# Production migration runbook

This is the canonical procedure for moving the existing production stack to a
fresh server. Use the current working tree's scripts and archive format. For the
planning checklist and rollback boundaries, see
[`migration-plan.md`](migration-plan.md); for normal releases, see
[`docs/PRODUCTION_DEPLOYMENT.md`](docs/PRODUCTION_DEPLOYMENT.md).

Production keeps `CAMPAIGN_EXECUTION_ENABLED=false` in `.env.beta` and in the API.
The API owns Smart Targeting capacity/Test/execution calculations, tag-Test
performance, click-rate materialization, audience reports, Bundle action files,
refund reconciliation, smart-tag evaluation, and external short-link sync.
Campaign execution runs only in `yamata-campaign-scheduler-beta`, with all those
API-owned workers disabled. PayamSMS and Candoo balance monitors belong to the
campaign-execution process when enabled. The API exclusively owns the independent
daily campaign delivery-rate and click-integrity monitors; the isolated worker
explicitly disables both. There is no `CAMPAIGN_SCHEDULER_ROLE` setting.

## 1. Prepare the destination

Use the same CPU architecture as the source. Install Docker Engine, Docker
Compose v2, systemd, and the restore utilities:

```bash
sudo apt-get update
sudo apt-get install -y gettext-base openssl pv python3
docker info
docker compose version
```

The destination must not already contain Yamata containers, the target project
directory, or volumes carrying the source Compose project prefix. Ports 80/443
must be available. The pgAdmin proxy additionally needs port 14433 on the exact
host-interface IPv4 address configured as `PGADMIN_LISTEN_BIND_IP`; it must not
bind to `0.0.0.0` or a loopback address.

All four checked-in Docker subnets must be available:

```text
172.28.0.0/28  pgAdmin proxy edge
172.29.0.0/28  pgAdmin to PostgreSQL
172.30.0.0/24  application and private services
172.31.0.0/28  pgAdmin proxy to pgAdmin
```

Keep enough free space for the compressed backup, its extracted copy, loaded
Docker images, restored volumes, both PostgreSQL databases, and PostgreSQL WAL.
Size this from the actual source; no fixed universal downtime or disk estimate is
reliable.

Before cutover, reduce DNS TTLs. Do not point DNS to the destination yet. Review
OS, SSH, firewall, and sudo hardening separately; the restore script does not
replace host provisioning.

The external Rust short-link deployment for `jzbe.ir` is on a separate Debian 12
VM and is not included in this server archive. Migrate or maintain it separately
using `external-shortlink/docs/standalone-debian-12.md`, including its PostgreSQL
data and durable SQLite click spool.

## 2. Create the two external PostgreSQL 17 dumps

On the Windows PostgreSQL 17 source, review the connection settings in and run:

```text
scripts\backup-yamata-audience-profiles.bat
scripts\backup-yamata-scheduler-runtime-data.bat
```

Authentication must come from `PGPASSWORD` in the caller environment or from
`pgpass.conf`; do not put passwords in command arguments or the batch files.
Both outputs are plain, data-only dumps created with `--strict-names`,
`--no-owner`, and `--no-privileges`.

The first dump contains only `audience_profiles`. The second contains exactly
this 17-table allowlist:

```text
audience_selections
bundle_audience_selections
bundle_audience_selection_members
campaign_audience_tag_attributions
bale_status_results
rubika_status_results
campaign_status_jobs
processed_campaigns
payam_sms_send_responses
sent_bale_messages
sent_sms
sent_splus_messages
sms_status_results
splus_status_results
sequence_counters
src_layer_all_stats
src_reference
```

`audience_profiles` and `sent_rubika_messages` are intentionally excluded from
the scheduler dump. Transfer both dumps to the destination. The restore helpers
remove PostgreSQL 17's `transaction_timeout` statement before loading into
PostgreSQL 15, allow only the exact table/column `COPY` sections, and never
execute other dump-provided SQL.

Create and transfer these large dumps before production downtime begins. Record
their filenames and recovery times.

## 3. Select the main dump and create the online source backup

Select a valid custom-format main PostgreSQL dump and download it separately.
Current backups deliberately exclude the main database and scheduled-backup
history. This selected dump defines the main database's recovery point: writes
made after it are not recovered by this procedure.

Copy the current backup script and its helpers to the source project, then run:

```bash
cd /srv/yamata
chmod +x backup-yamata-server.sh
./backup-yamata-server.sh \
  --project-dir /srv/yamata \
  --output-dir "$HOME"
```

This does not stop, restart, or otherwise interrupt production. It requests
background Redis snapshots with `BGSAVE SCHEDULE` (never synchronous `SAVE`),
creates an online Sentry/GlitchTip database dump, and archives the remaining
non-main-database Docker volumes. The archive includes:

- uploads, application/proxy/frontend logs, Grafana, Prometheus, pgAdmin data,
  pgAdmin proxy logs, and available isolated-scheduler logs;
- `/etc/letsencrypt`, the complete project working tree (including `.env.beta`
  and Git-ignored files), and configured file-backed secrets/certificates;
- Docker images, source manifests, `/etc/hosts`, and the source Docker daemon
  configuration when present.

The archive is an online server artifact without the main PostgreSQL database.
It is not an atomically frozen whole-server image: frequently changing volumes
such as Prometheus data and logs are not globally atomic. Do not use
`--leave-stopped`; it is retained only for compatibility and is ignored.

Transfer these files to the destination, preserving `scripts/` relative to the
restore script:

```text
yamata-backup-YYYYMMDDTHHMMSSZ.tar.gz
yamata-backup-YYYYMMDDTHHMMSSZ.tar.gz.sha256
restore-yamata-backup.sh
scripts/guard-environment.sh
```

Also transfer the separately selected main dump and both plain selective dumps.
Verify the outer archive after transfer:

```bash
cd "$HOME"
sha256sum -c yamata-backup-YYYYMMDDTHHMMSSZ.tar.gz.sha256
```

Keep the source running while the archive is copied, restored, and validated.
Stop source writes only at the planned final cutover, after explicitly accepting
the main dump's recovery point. Treat all archives and dumps as sensitive and
protect them in transit and at rest.

## 4. Restore the server backup

Use a new absolute project path and explicit production authorization:

```bash
chmod +x restore-yamata-backup.sh
APP_ENV=production EXTERNAL_SERVICES_MODE=live ./restore-yamata-backup.sh \
  "$HOME/yamata-backup-YYYYMMDDTHHMMSSZ.tar.gz" \
  --main-db-backup /absolute/path/to/yamata-main.dump \
  --confirm-production-restore \
  /srv/yamata
```

The restore verifies internal checksums and dump readability, discovers the
original Compose prefix, loads the saved images, restores actual prefixed
volumes (including pgAdmin), restores `/etc/hosts` when present, and validates
certificates without issuing or renewing them. The source Docker daemon
configuration is preserved for manual review, not automatically applied.

It restores the main and GlitchTip databases and runs
`scripts/apply-yamata-required-migrations.sh --repair`. That helper requires the
Bundle schema from `0111` and destructive `0119` to be present already, applies
only its idempotent repair subset through `0152`, validates critical invariants,
and advances `.migration_tracker_beta` to at least `0152` without moving a valid
later tracker backward. This is not the complete migration head.

The restored API starts with campaign execution and selected database-job
schedulers disabled for the import phase. The periodic PostgreSQL backup and
isolated campaign scheduler remain stopped until the selective imports finish.
Empty optional log/metrics/upload archives may warn; missing or unusable
repository, certificate, Redis, image, or database material is fatal.

Install the current operational helpers from the restored tree:

```bash
cd /srv/yamata
chmod +x scripts/*.sh
./scripts/install-yamata-operations.sh
```

Do not run `scripts/init-beta-database.sh` or `scripts/deploy-beta.sh` during
this initial restore.

## 5. Restore the two large table dumps

Check Docker disk space, enable temporary checkpoint tuning, and stop every
application writer:

```bash
sudo df -h "$(sudo docker info --format '{{.DockerRootDir}}')"
sudo /usr/local/sbin/tune-yamata-restore enable
sudo docker stop yamata-campaign-scheduler-beta 2>/dev/null || true
sudo docker stop yamata-app-beta
```

Restore audience profiles first, using a unique transient unit name:

```bash
sudo /usr/local/sbin/run-yamata-data-restore \
  audience \
  /absolute/path/audience_profiles.dump \
  /srv/yamata \
  yamata-audience-restore-v1
```

Only after it succeeds, restore scheduler data:

```bash
sudo /usr/local/sbin/run-yamata-data-restore \
  scheduler \
  /absolute/path/scheduler_runtime.dump \
  /srv/yamata \
  yamata-scheduler-runtime-restore-v1
```

Monitor either unit:

```bash
sudo journalctl -u UNIT_NAME -f -o cat
sudo journalctl -u UNIT_NAME -o cat --no-pager | grep 'progress=' | tail -1
sudo systemctl show UNIT_NAME \
  -p ActiveState -p SubState -p Result -p ExecMainStatus
```

Completion means `ActiveState=inactive`, `Result=success`, and
`ExecMainStatus=0`. `Result=success` while `ActiveState=active` only means no
failure has occurred yet. `SET`, `COPY n`, and row-count lines are normal.

The API and scheduler must remain stopped so no concurrent writer can invalidate
emptiness checks or sequence resets. Never run the two imports concurrently.
Both imports are atomic; on failure, fix the cause and rerun under a new unit
name. A failed transient unit cannot be reused.

The audience restore requires an empty `audience_profiles` table. The scheduler
restore preserves it, restores `audience_selections`, atomically replaces
`sequence_counters`, resets serial sequences, validates current-row and
attribution invariants, and requires every other target table to be empty. Plain
SQL `COPY` is single-threaded; additional CPU cores do not parallelize one
import.

Payam status jobs use `tracking_ids` as a remaining-work cursor. Restore
`campaign_status_jobs` and `sms_status_results` from the same scheduler dump;
do not reconstruct completed IDs from the cursor alone. Provider-status exports
should retain the default sent-SMS fallback. Compare the scheduler dump and
main-database recovery points before treating the report as complete.

Reset temporary tuning after success or failure:

```bash
sudo /usr/local/sbin/tune-yamata-restore reset
```

After a failure, leave both writers stopped while diagnosing the first error.
After success, also leave them stopped until the production wrapper in the next
step recreates them with the correct runtime environment.

## 6. Apply the current head and validate the destination

Before deployment, review pending migration notes in `migrations/README.md`.
The current head is `0186_add_campaign_review_auto_approval_audit.sql`. Migrations `0182` and
`0183` add global blocked audiences and campaign monitoring. Earlier migration
`0174` can rename duplicate Bundle campaign titles and has no down migration.
The application does not run migrations automatically at startup and does not
use `schema_migrations`.

Run the canonical production wrapper:

```bash
cd /srv/yamata
./scripts/deploy-production-beta.sh --domain jazebeh.ir
```

The wrapper validates production configuration and worker ownership, stops
writers for normal pending migrations, verifies required schema, recreates and
health-checks the API with its workers enabled, recreates the isolated scheduler
from the same image, and runs `check-yamata-production.sh`. This recreation is
required: `docker start` or `docker restart` would retain the import-phase
environment and would not reload `.env.beta`.

Start or verify the periodic backup container:

```bash
docker compose --env-file .env.beta -f docker-compose.beta.yml \
  up -d postgres-backup-beta
sudo /usr/local/sbin/check-yamata-production /srv/yamata
```

Before DNS cutover, test Nginx through the destination address:

```bash
curl --fail --resolve 'jazebeh.ir:443:NEW_SERVER_IP' \
  'https://jazebeh.ir/api/v1/health'
```

Check imported relationships and sequences:

```bash
sudo docker exec yamata-postgres-beta sh -lc \
  'psql -X -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "
   SELECT count(*) AS audience_profiles FROM public.audience_profiles;
   SELECT count(*) AS audience_selections FROM public.audience_selections;
   SELECT count(*) AS processed_campaigns FROM public.processed_campaigns;
   SELECT count(*) AS payam_sms_send_responses FROM public.payam_sms_send_responses;
   SELECT * FROM public.sequence_counters;
   SELECT count(*) AS broken_fk
   FROM public.processed_campaigns p
   LEFT JOIN public.audience_selections a ON a.id=p.audience_selection_id
   WHERE p.audience_selection_id IS NOT NULL AND a.id IS NULL;
   SELECT count(*) AS broken_bundle_fk
   FROM public.processed_campaigns p
   LEFT JOIN public.bundle_audience_selections b
     ON b.id=p.bundle_audience_selection_id
   WHERE p.bundle_audience_selection_id IS NOT NULL AND b.id IS NULL;"'
```

Both broken-FK counts must be zero. Also check uploads, report downloads,
Grafana, GlitchTip, Redis, persistent scheduler logs, and external short-link
sync/redirect behavior before accepting the move.

## 7. Cut over and finish acceptance

At the planned cutover, stop source writes and record any intentional gap between
the selected main dump and shutdown. Keep the source stopped and intact. Point
the applicable DNS records to the destination, then repeat public health and
functional checks from an external network.

The scheduler publishes no ports, restarts with `unless-stopped`, and persists
logs in `yamata-campaign-scheduler-logs-beta`, including separate
`payamsms_scheduler.log`, `candoo_scheduler.log`, `bale_scheduler.log`,
`rubika_scheduler.log`, and `splus_scheduler.log` files. It shares PostgreSQL,
Redis, and the Compose network with the API. Its bot client uses
`http://app-beta:8080`; do not map `jazebeh.ir` to `172.30.0.20` for HTTPS.
Port 443 belongs to `yamata-nginx-beta` (`172.30.0.30`), not the app container.

Do not roll back by merely pointing DNS at the source after the destination has
accepted writes. Stop writers and perform an approved reconciliation or restore
so the two databases cannot diverge silently. Keep DNS TTLs low and retain the
source until the acceptance window and restore verification complete. Configure
certificate renewal separately, raise TTLs after stability is proven, and only
then revoke source access and decommission it.

## 8. Future deployments and environment changes

Always deploy production with:

```bash
cd /srv/yamata
./scripts/deploy-production-beta.sh --domain jazebeh.ir
```

This recreates the API, applies pending migrations through the checked-in head,
and recreates the standalone scheduler from the same image and the API's
effective environment. A Docker restart does not reload environment variables.
After changing `.env.beta`—including `BOT_PASSWORD`—the production wrapper must
run.

Keep these values in `.env.beta`:

```env
CAMPAIGN_EXECUTION_ENABLED=false
CAMPAIGN_DELIVERY_RATE_MONITOR_ENABLED=true
CAMPAIGN_CLICK_INTEGRITY_MONITOR_ENABLED=true
SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED=true
SMART_TARGETING_TEST_SAMPLING_SCHEDULER_ENABLED=true
SMART_TARGETING_EXECUTION_CALCULATION_SCHEDULER_ENABLED=true
TAG_TEST_PERFORMANCE_SCHEDULER_ENABLED=true
CLICK_RATE_SCHEDULER_ENABLED=true
CAMPAIGN_AUDIENCE_REPORT_SCHEDULER_ENABLED=true
BUNDLE_ACTION_FILE_SCHEDULER_ENABLED=true
CAMPAIGN_REFUND_RECONCILIATION_SCHEDULER_ENABLED=true
SMART_TAG_EVALUATION_ENABLED=true
SMART_TAG_EVALUATION_SCHEDULER_ENABLED=true
CAMPAIGN_MESSAGE_SEND_MOCK_ENABLED=false
```

Verify effective settings without exposing credentials:

```bash
sudo docker exec yamata-app-beta printenv CAMPAIGN_EXECUTION_ENABLED
sudo docker exec yamata-campaign-scheduler-beta printenv CAMPAIGN_EXECUTION_ENABLED
sudo docker exec yamata-app-beta printenv SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED
sudo docker exec yamata-campaign-scheduler-beta printenv SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED
sudo docker exec yamata-app-beta printenv SMART_TAG_EVALUATION_SCHEDULER_ENABLED
sudo docker exec yamata-campaign-scheduler-beta printenv SMART_TAG_EVALUATION_SCHEDULER_ENABLED
sudo docker exec yamata-app-beta printenv EXTERNAL_SHORTLINK_ENABLED
sudo docker exec yamata-campaign-scheduler-beta printenv EXTERNAL_SHORTLINK_ENABLED
sudo docker exec yamata-app-beta sh -c 'printf %s "$BOT_PASSWORD" | sha256sum'
sudo docker exec yamata-campaign-scheduler-beta sh -c 'printf %s "$BOT_PASSWORD" | sha256sum'
```

Expected campaign-execution values are `false` and `true`. Expected capacity and
smart-tag scheduler values are `true` and `false`. The scheduler's external
short-link value must be `false`; the API is its sole sync owner. Password hashes
must match. The production checker verifies the complete worker split, not only
the examples above.

## Certificate policy

Migration restores and validates `/etc/letsencrypt`; it never runs `acme.sh`,
issues certificates, edits crontab, or installs renewal jobs. Check at any time:

```bash
sudo YAMATA_CERT_MIN_VALID_DAYS=7 \
  /usr/local/sbin/check-yamata-certificates \
  /srv/yamata/docker/nginx/sites-available/generated/beta/yamata.conf
```

`yamata-cert-monitor-beta` only checks expiry and alerts; it does not renew.
Configure renewal separately under an authorized system account before restored
certificates expire.

## Common failures

- `processed_campaigns.bundle_audience_selection_id does not exist`: stop both
  writers and run `sudo /usr/local/sbin/apply-yamata-required-migrations --repair
  /srv/yamata`, then start a new restore unit. The installed helper defaults to
  verification only; normal deployments do not use repair mode.
- `Migration 0119 must already be applied`: do not bypass the check. Migration
  0119 truncates smart-tag evaluation history; review and apply it deliberately,
  then rerun the required-migrations helper.
- A table is not empty during selective import: do not force the restore. Confirm
  the correct main recovery point and preserve/audit existing rows before
  choosing a fresh target or a separate merge procedure.
- `open SMART_TAG_...: permission denied`: run `chmod 644
  /srv/yamata/SMART_TAG_EVALUATION_*` and redeploy with the production wrapper.
- `https://jazebeh.ir ... 172.30.0.20:443: connection refused`: remove that host
  mapping and redeploy the scheduler; its canonical bot URL is
  `http://app-beta:8080`.
- An `.env.beta` change is absent from the scheduler, or API-owned workers remain
  disabled after restore: a restart is insufficient; run
  `./scripts/deploy-production-beta.sh --domain jazebeh.ir`.
- A failed transient restore unit cannot be reused: fix the root error and use a
  new unit name. Atomic imports roll back before returning failure.
- Do not query `schema_migrations` or invent its `dirty` state. Production uses
  `.migration_tracker_beta`; the current schema must still be verified by the
  deployment and production-check scripts.
