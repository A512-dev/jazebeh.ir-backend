# Yamata no Orochi Fresh-Server Runbook

This document is for a brand-new Ubuntu server with Docker and Docker Compose already installed.

This is not a migration guide.

You should use this flow when the target server starts empty:

- empty PostgreSQL data
- empty Redis data
- empty uploads volume
- no copied `.env.beta`
- no copied certificates

## What This Repo Actually Requires

Before you start, be aware of these repo-specific constraints:

1. The compose stack expects locally built images named `yamata-no-orochi` and `yamata-cert-monitor-beta`.
2. The compose stack also expects a `yamata-frontend-beta` image, but this repository does not include the frontend source or Dockerfile. You must either:
   - load or pull that image from somewhere else, or
   - change the nginx template and compose file before deployment.
3. The nginx template includes hardcoded HTTPS vhosts for `jaazebeh.ir`, `jo1n.ir`, and `joinsahel.ir`. If you are not serving those domains on this server, remove those server blocks before generating the final nginx config. Otherwise nginx will require valid certs for them too.
4. The app is served behind nginx on `https://$DOMAIN`. The current nginx config does not expose a separate `api.$DOMAIN` vhost.
5. The app will not start unless required system/tax env vars are present. On first boot, the app creates those records automatically from config.

## 1. Install Helper Packages

```bash
sudo apt update
sudo apt install -y git curl openssl gettext-base apache2-utils postgresql-client
```

`gettext-base` provides `envsubst`, which is required to render the nginx template.

## 2. Clone The Repo

```bash
sudo mkdir -p /srv
sudo chown "$USER":"$USER" /srv
cd /srv
git clone <your-repo-url> yamata-no-orochi
cd yamata-no-orochi
```

## 3. Prepare `.env.beta`

The deployment scripts and helper scripts expect `.env.beta`.

```bash
cp env.template .env.beta
chmod 600 .env.beta
```

Fill at least these values before starting anything:

- `APP_ENV=production`
- `EXTERNAL_SERVICES_MODE=live`
- `DB_NAME`, `DB_USER`, `DB_PASSWORD`
- `JWT_SECRET_KEY`
- `DOMAIN`, `MONITORING_DOMAIN`, `SENTRY_UI_DOMAIN`, `CERTBOT_EMAIL`
- `PGADMIN_DOMAIN`, `PGADMIN_LISTEN_BIND_IP`, and the three pgAdmin secret-file paths; provision the files as described in [the pgAdmin deployment guide](PGADMIN_DEPLOYMENT.md)
- `GRAFANA_ADMIN_PASSWORD`
- `SENTRY_POSTGRES_DB`, `SENTRY_POSTGRES_USER`, `SENTRY_POSTGRES_PASSWORD`
- `SENTRY_GLITCHTIP_SECRET_KEY`
- `SENTRY_SUPERUSER_USERNAME`, `SENTRY_SUPERUSER_PASSWORD`, `SENTRY_SUPERUSER_EMAIL`
- `SYSTEM_USER_UUID`, `TAX_USER_UUID`, `SYSTEM_USER_MOBILE`, `TAX_USER_MOBILE`
- `SYSTEM_USER_EMAIL`, `TAX_USER_EMAIL`
- `SYSTEM_WALLET_UUID`, `TAX_WALLET_UUID`
- `SYSTEM_SHEBA_NUMBER`
- `BOT_USERNAME`, `BOT_PASSWORD`
- real provider settings for SMS, payment, and crypto if you plan to use them

Recommended one-liners for generating values:

```bash
uuidgen
openssl rand -hex 32
openssl rand -hex 24
```

Recommended first-boot settings:

- `TLS_ENABLED="false"` because nginx terminates TLS
- `CACHE_REDIS_URL="redis://redis-beta:6379"`
- `CAMPAIGN_EXECUTION_ENABLED="false"` on the API; the separate campaign worker enables execution after credentials are verified
- Configure the API-owned scheduler settings described in [Production configuration](PRODUCTION_CONFIGURATION.md), and set `SENTRY_DSN` for the campaign worker.

## 4. Decide What To Do About Extra Hardcoded Domains

Open [`docker/nginx/sites-available/yamata-beta.conf`](../docker/nginx/sites-available/yamata-beta.conf) and decide:

- If this server must also serve `jaazebeh.ir`, `jo1n.ir`, and `joinsahel.ir`, keep those blocks and provision certs for them.
- If this server is only for your own domain, remove those hardcoded server blocks before rendering the generated config.

Also note:

- `api.$DOMAIN` proxies to the separate Jazebeh Messaging Gateway. Its Compose
  stack must already have created `jazebeh-messaging-gateway-mvp_egress`, and
  the gateway container must have the DNS name
  `jazebeh-messaging-gateway-mvp-app-1`. The `${DOMAIN}` certificate must cover
  `api.$DOMAIN`. Change the network name and upstream together if the gateway
  Compose project name differs. The gateway network must reserve `172.19.0.3`
  outside its dynamic allocation range for the trusted Nginx proxy; see
  [gateway proxy network setup](changes/messaging-gateway-api-proxy.md).

## 5. Prepare Required Local Directories

```bash
mkdir -p docker/nginx/sites-available/generated/beta
mkdir -p docker/nginx/sites-available/generated/pgadmin
mkdir -p docker/prometheus/rules
```

## 6. Obtain TLS Certificates

The compose stack mounts `/etc/letsencrypt` from the host. Certificates must exist before nginx starts.
Load the deployment values before using them in the commands below:

```bash
source scripts/load-yamata-env.sh
load_yamata_env_file "$PWD/.env.beta"
```

If you use `acme.sh`:

```bash
curl https://get.acme.sh | sh
source ~/.bashrc 2>/dev/null || true
```

Issue a certificate for your main deployment domain:

```bash
~/.acme.sh/acme.sh --issue \
  -d "$DOMAIN" \
  -d "www.$DOMAIN" \
  -d "$MONITORING_DOMAIN" \
  -d "$SENTRY_UI_DOMAIN" \
  -d "$PGADMIN_DOMAIN" \
  --standalone
```

Install it into the path nginx expects:

```bash
sudo mkdir -p "/etc/letsencrypt/live/$DOMAIN"
~/.acme.sh/acme.sh --install-cert -d "$DOMAIN" \
  --cert-file "/etc/letsencrypt/live/$DOMAIN/cert.pem" \
  --key-file "/etc/letsencrypt/live/$DOMAIN/privkey.pem" \
  --fullchain-file "/etc/letsencrypt/live/$DOMAIN/fullchain.pem" \
  --chain-file "/etc/letsencrypt/live/$DOMAIN/chain.pem"
```

If you kept the hardcoded `jaazebeh.ir`, `jo1n.ir`, or `joinsahel.ir` nginx blocks, provision those certs too.

## 7. Generate Repo-Side Runtime Files

Load `.env.beta` into the shell first:

```bash
source scripts/load-yamata-env.sh
load_yamata_env_file "$PWD/.env.beta"
```

Generate the Postgres init files expected by compose:

```bash
bash docker/postgres/process-init-beta.sh
```

Render the nginx config used by the container:

```bash
envsubst '$DOMAIN $API_DOMAIN $MONITORING_DOMAIN $SENTRY_UI_DOMAIN $PGADMIN_DOMAIN' \
  < docker/nginx/sites-available/yamata-beta.conf \
  > docker/nginx/sites-available/generated/beta/yamata.conf
envsubst '$DOMAIN $PGADMIN_DOMAIN' \
  < docker/nginx/sites-available/pgadmin-beta.conf \
  > docker/nginx/sites-available/generated/pgadmin/pgadmin.conf
```

Normalize permissions for Docker bind-mounted configs. Keep `.env.beta` private, but files and directories under `docker/` must be readable/traversable by container users such as `postgres`, `nginx`, `nobody`, and `grafana`.

```bash
find docker -type d -exec chmod 755 {} +
find docker -type f -exec chmod 644 {} +
chmod 755 docker/postgres/process-init-beta.sh docker/redis/start-redis.sh
```

Verify the generated file exists:

```bash
ls -l docker/nginx/sites-available/generated/beta/yamata.conf
ls -l docker/postgres/postgresql.conf docker/postgres/pg_hba.conf
ls -l docker/postgres/init-beta-processed.sql docker/postgres/init-database-beta-processed.sql
```

Postgres is configured for non-SSL traffic only on the private Docker bridge network. Keep `DB_SSL_MODE="disable"` in `.env.beta`; `docker/postgres/pg_hba.conf` allows the `172.30.0.0/24` compose subnet with SCRAM authentication.

## 8. Build Or Load Docker Images

Build the backend and cert-monitor images from this repo:

```bash
./scripts/ensure-openresty-base-image.sh
docker build -f docker/Dockerfile.production -t yamata-no-orochi .
docker build -f docker/cert-monitor/Dockerfile -t yamata-cert-monitor-beta docker/cert-monitor
```

If the backend build reports `WARNING: fetching ... APKINDEX.tar.gz` followed
by packages reported as unavailable, check access to the Alpine repositories
from both the host and a container. The package errors can be a consequence of
the failed index downloads:

```bash
curl -Iv --connect-timeout 10 https://dl-cdn.alpinelinux.org/alpine/v3.22/main/x86_64/APKINDEX.tar.gz
docker run --rm alpine:3.22 wget -S -O /dev/null https://dl-cdn.alpinelinux.org/alpine/v3.22/main/x86_64/APKINDEX.tar.gz
docker run --rm alpine:3.22 wget -S -O /dev/null https://dl-cdn.alpinelinux.org/alpine/v3.22/community/x86_64/APKINDEX.tar.gz
```

The builder also needs access to Alpine 3.23 repositories and Go module
servers. If the host succeeds but the container fails, investigate Docker's
DNS, bridge networking, firewall, or proxy settings. If both fail, investigate
the host's DNS, outbound HTTPS connectivity, and proxy. On a Linux Docker host,
the following build can help isolate a bridge-network problem; it uses the
host network for build steps and does not repair the underlying network:

```bash
docker build --network=host -f docker/Dockerfile.production -t yamata-no-orochi .
```

For the frontend image, because this repo does not contain its source:

- either `docker pull <registry>/yamata-frontend-beta:<tag>`
- or `docker load -i yamata-frontend-beta.tar`

Confirm all required images exist:

```bash
docker image ls | grep -E 'yamata-no-orochi|yamata-cert-monitor-beta|yamata-frontend-beta'
```

## 9. Start Infrastructure First

Bring up databases, Redis, and monitoring first:

```bash
docker compose --env-file .env.beta -f docker-compose.beta.yml up -d \
  postgres-beta \
  redis-beta \
  sentry-postgres-beta \
  sentry-redis-beta \
  sentry-beta \
  prometheus-beta \
  grafana-beta \
  postgres-backup-beta \
  postgres-exporter-beta \
  node-exporter-beta \
  cadvisor-beta
```

Check status:

```bash
docker compose --env-file .env.beta -f docker-compose.beta.yml ps
```

Optional Postgres auth sanity check:

```bash
docker exec yamata-postgres-beta psql -U "$DB_USER" -d "$DB_NAME" -tAc "show hba_file;"
docker exec yamata-postgres-beta psql -U "$DB_USER" -d "$DB_NAME" -tAc "show ssl;"
```

The first command should point at `/etc/postgresql/pg_hba.conf`; the second should print `off`.

## 10. Initialize The Empty Database

For a fresh server, run migrations.

```bash
./scripts/init-beta-database.sh
```

This script uses `.env.beta`, waits for Postgres, and applies the SQL migrations in `migrations/`.

If it fails with `Database '$DB_NAME' does not exist`, the Postgres data volume was probably initialized before the final `.env.beta` values or processed init files were ready. Create the configured database inside the running Postgres container, apply the database-specific bootstrap SQL once, then rerun the initializer:

```bash
source scripts/load-yamata-env.sh
load_yamata_env_file "$PWD/.env.beta"

docker exec -e PGPASSWORD="$DB_PASSWORD" yamata-postgres-beta \
  createdb -U "$DB_USER" -O "$DB_USER" "$DB_NAME"

docker exec -i -e PGPASSWORD="$DB_PASSWORD" yamata-postgres-beta \
  psql -v ON_ERROR_STOP=1 -U "$DB_USER" -d "$DB_NAME" \
  < docker/postgres/init-database-beta-processed.sql

./scripts/init-beta-database.sh
```

For a truly disposable fresh server, recreating the Postgres data volume also works, but that deletes all existing production database data. Prefer the manual `createdb` path above unless you are certain the volume contains nothing you need.

## 11. Start The App And Proxy Layer

Start the app first:

```bash
docker compose --env-file .env.beta -f docker-compose.beta.yml up -d app-beta
```

Check app health inside the container:

```bash
docker exec yamata-app-beta curl -f http://localhost:8080/api/v1/health
```

Then start frontend, nginx, and the log/cert sidecars:

```bash
docker compose --env-file .env.beta -f docker-compose.beta.yml up -d \
  frontend-beta \
  pgadmin-beta \
  pgadmin-nginx-beta \
  nginx-beta \
  cert-monitor-beta \
  nginx-sentry-forwarder-beta
```

## 12. First-Boot Bootstrap Data

The app will auto-create the configured system user, tax user, system wallet, and tax wallet on first successful app boot.

You still need to create at least:

- one admin user
- one bot user
- admin role assignment
- line numbers
- pricing/config tables needed by campaign flows

Generate a bcrypt hash for the admin and bot password:

```bash
htpasswd -bnBC 12 "" 'replace-with-a-strong-password' | tr -d ':\n'
```

Open a Postgres shell:

```bash
docker exec -it yamata-postgres-beta psql -U "$DB_USER" -d "$DB_NAME"
```

Example bootstrap SQL:

```sql
insert into admins (uuid, username, password_hash)
values ('11111111-1111-1111-1111-111111111111', 'admin', '<bcrypt-hash>');

update admins
set roles = array['superadmin']::text[]
where username = 'admin';

insert into bots (uuid, username, password_hash)
values ('22222222-2222-2222-2222-222222222222', 'bot', '<bcrypt-hash>');

insert into line_numbers(name, line_number, price_factor, priority)
values ('default line', '2000023', 1.12, 1);
```

After that, use the admin APIs or direct SQL to populate:

- `platform_base_prices`
- `segment_price_factors`
- `platform_settings`

Without those, the app may be healthy but campaign creation and pricing flows will not be usable.

After provisioning the bot with the configured `BOT_USERNAME` and `BOT_PASSWORD` and verifying provider credentials, start the separate campaign worker:

```bash
./scripts/deploy-campaign-scheduler-beta.sh yamata-no-orochi
docker logs --tail 100 yamata-campaign-scheduler-beta
```

The script checks the running API's scheduler settings and Sentry DSN before creating the worker. Keep campaign execution disabled in the API; the worker enables it. For subsequent releases use `./scripts/deploy-production-beta.sh --domain "$DOMAIN"` to deploy the API and recreate the worker together.

## 13. Smoke Tests

Container status:

```bash
docker compose --env-file .env.beta -f docker-compose.beta.yml ps
```

Health endpoints:

```bash
curl -f "https://$DOMAIN/health"
curl -f "https://$DOMAIN/api/v1/health"
curl -I "https://$MONITORING_DOMAIN/grafana/"
curl -I "https://$SENTRY_UI_DOMAIN/"
```

Basic login tests:

```bash
curl -X POST "https://$DOMAIN/api/v1/admin/auth/captcha"
curl -X POST "https://$DOMAIN/api/v1/bot/auth/login" \
  -H "Content-Type: application/json" \
  -H "User-Agent: BotClient/1.0" \
  -d '{"username":"'"$BOT_USERNAME"'","password":"'"$BOT_PASSWORD"'"}'
```

## 14. Recreate A Container With `.env.beta`

Always include `--env-file .env.beta` when recreating production services. A plain `docker compose -f docker-compose.beta.yml ...` may start containers with blank or shell-default values instead of the deployment env file.

For most config or env changes, use Compose to recreate the service in place:

```bash
docker compose --env-file .env.beta -f docker-compose.beta.yml up -d --force-recreate <service-name>
```

Examples:

```bash
docker compose --env-file .env.beta -f docker-compose.beta.yml up -d --force-recreate app-beta
docker compose --env-file .env.beta -f docker-compose.beta.yml up -d --force-recreate postgres-beta app-beta
docker compose --env-file .env.beta -f docker-compose.beta.yml up -d --force-recreate nginx-beta
```

### Large Smart Targeting reservation capacity

Prior versions took a transaction-scoped PostgreSQL advisory lock for every
selected audience. Migration `0149` instead takes one lock per Bundle, which
keeps the cross-table claim guard while avoiding lock-table exhaustion and
opposite-order audience lock waits. `out of shared memory (SQLSTATE 53200)`
from an older deployment means PostgreSQL's shared lock table is full; it does
**not** mean that the host has run out of RAM. The production defaults provide
a 48 GiB PostgreSQL `/dev/shm` capacity (not preallocated), 16 GiB shared
buffers, and `max_locks_per_transaction = 8192`. The remaining host memory is
deliberately available to the kernel page cache and the application containers;
do not allocate all 64 GiB to PostgreSQL buffers.

Deploy migration `0149` through the normal deployment process. For an existing
database that was initialized with the former lock-table setting, also apply
the new value before recreating PostgreSQL (this does not alter data):

```bash
docker exec yamata-postgres-beta psql -U "$DB_USER" -d "$DB_NAME" \
  -c "ALTER SYSTEM SET max_locks_per_transaction = '8192';"
docker exec yamata-postgres-beta psql -U "$DB_USER" -d "$DB_NAME" \
  -c "ALTER SYSTEM SET shared_buffers = '16GB';"
docker compose --env-file .env.beta -f docker-compose.beta.yml up -d --force-recreate postgres-beta
docker exec yamata-postgres-beta psql -U "$DB_USER" -d "$DB_NAME" \
  -c "SHOW max_locks_per_transaction; SHOW shared_buffers;"
```

Ensure `.env.beta` contains `POSTGRES_SHM_SIZE="48gb"` and
`CAMPAIGN_EXECUTION_MAX_PARALLEL_RUNS="2"` before recreating the
container. Do not remove the PostgreSQL volume for this change.

The execution cap is shared by SMS, Bale, Rubika, and Splus schedulers during
the audience-selection/allocation phase. It prevents a ready-campaign burst
from starting unbounded simultaneous allocations; raise it only after
monitoring lock waits and database headroom.

`SMS_CAMPAIGN_BATCH_SEND_CONCURRENCY` controls the per-campaign SMS submission
window (default `5`, valid range `1`–`5`). Bale, Rubika, and Splus have independent
`BALE_CAMPAIGN_BATCH_SEND_CONCURRENCY`, `RUBIKA_CAMPAIGN_BATCH_SEND_CONCURRENCY`,
and `SPLUS_CAMPAIGN_BATCH_SEND_CONCURRENCY` settings. Their default `1` preserves
sequential provider submission; increase a provider window only after confirming
its API capacity. All platforms retain `CAMPAIGN_MESSAGE_SEND_DELAY` between batch
admissions. Candoo remains bounded by `CANDOO_SMS_MAX_REQUESTS_PER_SECOND`, which
defaults to `20` (one request per 50 ms); adjust that separate vendor limit only
after confirming gateway capacity.

The API exclusively owns the daily campaign delivery-rate and click-integrity
monitors, which default to `02:00` and `03:00` Asia/Tehran. Keep both
`CAMPAIGN_DELIVERY_RATE_MONITOR_ENABLED=true` and
`CAMPAIGN_CLICK_INTEGRITY_MONITOR_ENABLED=true` in `.env.beta`; the isolated
worker disables both. `CAMPAIGN_MONITOR_LOOKBACK_DAYS=5` selects the fifth
previous Tehran calendar day, not yesterday. The default delivery warning
threshold is `CAMPAIGN_DELIVERY_RATE_THRESHOLD=0.8`. Review the retry, schedule,
and timeout settings in `env.template` before deployment. Migration `0183` must
be applied before these monitors start.

If you specifically need to remove the old container object first, stop and remove only that service container, then start it again through Compose with `.env.beta`:

```bash
docker compose --env-file .env.beta -f docker-compose.beta.yml stop <service-name>
docker compose --env-file .env.beta -f docker-compose.beta.yml rm -f <service-name>
docker compose --env-file .env.beta -f docker-compose.beta.yml up -d <service-name>
```

For container-name commands, use the explicit container name:

```bash
docker stop yamata-app-beta
docker rm yamata-app-beta
docker compose --env-file .env.beta -f docker-compose.beta.yml up -d app-beta
```

Do not remove volumes unless you intentionally want to delete persisted data. For example, removing `postgres_data_beta` deletes the production database.

## 15. Important Notes

- Do not use `migration-plan.md` for this scenario. That file is for copying an existing live environment.
- Do not run `scripts/init-beta-database.sh` on a migrated database restore unless you intentionally want to apply new migrations.
- If `frontend-beta` is unavailable, full nginx startup will fail unless you change the nginx template and compose file accordingly.
- If nginx fails immediately, missing certificates for hardcoded vhosts are the first thing to check.
- If the app logs `no pg_hba.conf entry ... no encryption`, make sure the current compose file mounts `docker/postgres/pg_hba.conf`, then recreate or restart `postgres-beta` and `app-beta`.
