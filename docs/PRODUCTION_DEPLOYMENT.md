# Production deployment

The supported deployment is the checked-in beta Docker Compose stack. The
canonical release command starts the API-owned workers, recreates the isolated
campaign scheduler, and runs topology checks.

For migration to a new host, restoring Docker volumes, or importing the large
audience/scheduler dumps, follow
[`../PRODUCTION_MIGRATION.md`](../PRODUCTION_MIGRATION.md) instead. Its ordering
and downtime rules take precedence over this fresh-deployment guide.

## Deployed topology

`docker-compose.beta.yml` defines:

- PostgreSQL 15 and Redis 8 for the application;
- a PostgreSQL backup container;
- the Go API and nginx edge proxy;
- pgAdmin behind a dedicated hardened Nginx proxy, with HTTP Basic Auth and
  pgAdmin's own login as separate authentication layers;
- GlitchTip with a separate PostgreSQL and Redis;
- an nginx-to-Sentry forwarder and certificate monitor;
- Prometheus, Grafana, PostgreSQL exporter, node exporter, and cAdvisor;
- the frontend image.

The Nginx edge containers publish host ports: 80 and 443 for the public
application, plus 14433 bound exclusively to the selected host interface for
the dedicated pgAdmin proxy. The API, databases, Redis,
monitoring services, pgAdmin, and standalone campaign scheduler stay on private
Docker networks. The checked-in networks use `172.28.0.0/28` for the dedicated
pgAdmin proxy edge, `172.29.0.0/28` for the pgAdmin-to-PostgreSQL link,
`172.30.0.0/24` for the application, and `172.31.0.0/28` for the
proxy-to-pgAdmin link, so all four subnets must be available on the host. See
[PGADMIN_DEPLOYMENT.md](PGADMIN_DEPLOYMENT.md) before the first deployment.

## Campaign review policy bundle

The new automatic review and the third-page single-number preview gate are
not complete. Leave all three review flags false until the remaining milestones
and production verification are complete. The versioned production prompt is
also not available yet; the example prompt is a placeholder and cannot be
used to enable enforcement.

Compose creates a missing host mount directory so the application can start
with an empty review bundle. Review then records sanitized configuration
diagnostics if an enforcement gate is enabled. Create a private release
directory before enabling review, and copy the templates into it (choose an
appropriate owner and permissions):

```bash
sudo mkdir -p /srv/jazebeh/campaign-review/releases/v1
sudo cp config/campaign-review/policy.example.json /srv/jazebeh/campaign-review/releases/v1/policy.json
sudo cp config/campaign-review/prohibited-phrases.example.txt /srv/jazebeh/campaign-review/releases/v1/prohibited-phrases.txt
sudo cp config/campaign-review/system-prompt.example.txt /srv/jazebeh/campaign-review/releases/v1/system-prompt.txt
```

These copies are placeholders, not a usable production policy. Edit the host
copies with your preferred editor; for example,
`sudoedit /srv/jazebeh/campaign-review/releases/v1/policy.json`. In the JSON,
set `profile` to `production`, replace both `REPLACE_ME` versions with real
immutable version identifiers, and populate both exemption lists with verified
permanent account UUIDs. Configure exact authorized shortener hostnames and,
if available, verified brand-to-host mappings. Install the actual prohibited
phrase list in `prohibited-phrases.txt` and set its version in the manifest.
The manifest's phrase-file path is relative to the manifest directory unless
absolute. Replace `system-prompt.txt` with the completed production-capable
prompt once it is available. The tracked example phrases and prompt are not
production inputs. See [`config/campaign-review/README.md`](../config/campaign-review/README.md)
for the manifest and phrase format.

Give the application container user read and directory traversal access, while
restricting host access to authorized operators. Do not put credentials in the
bundle or commit the private files. Configure `.env.beta`:

```dotenv
CAMPAIGN_REVIEW_CONFIG_DIR=/srv/jazebeh/campaign-review/releases/v1
CAMPAIGN_REVIEW_POLICY_FILE=/etc/yamata/campaign-review/policy.json
CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT=/etc/yamata/campaign-review/system-prompt.txt
CAMPAIGN_REVIEW_ENABLED=false
CAMPAIGN_REVIEW_TEST_ENABLED=false
CAMPAIGN_REVIEW_AI_ENABLED=false
CAMPAIGN_REVIEW_OPENAI_API_KEY_ENV=OPENAI_API_KEY
CAMPAIGN_REVIEW_OPENAI_MODEL=
CAMPAIGN_REVIEW_OPENAI_TIMEOUT=60s
CAMPAIGN_REVIEW_TEST_TIMEOUT=120s
```

`CAMPAIGN_REVIEW_CONFIG_DIR` is a host path used by Compose. The policy and
prompt variables are paths inside the container. Compose mounts the directory
read-only, which prevents container writes but still allows authorized host
operators to edit their host copies. If the source is missing, Compose creates
an empty directory that contains none of the private configuration files.
Supply the approved model and API key via
the existing private environment handling. If preview enforcement is enabled,
its timeout must exceed the AI timeout plus `SMS_TIMEOUT` and remain below both
the 70-minute server write timeout and the 300-second route-specific
`/test-send` proxy budget. Keep `CAMPAIGN_REVIEW_TEST_TIMEOUT` below 300s and
raise the Nginx route and the variable together. See the
[campaign test-send preview recovery runbook](CAMPAIGN_TEST_PREVIEW_RUNBOOK.md)
for stuck or uncertain attempts.

Apply the required migrations before enabling review. Once implementation is
complete, validate the bundle, container access, provider settings and the
effective policy version, then enable AI and the desired enforcement
gates together. The test gate covers only the third-page `/test-send` preview;
finalized campaigns with `phase=test` use regular review. The isolated scheduler disables review settings and does not need the review
bundle.

For a policy update, copy the existing release to a new directory such as
`releases/v2`, edit and validate that copy, update its policy and phrase
versions as appropriate, change `CAMPAIGN_REVIEW_CONFIG_DIR`, and recreate the
application and scheduler through the normal deployment procedure. Avoid
editing an active release in place. To roll back enforcement, set both review
gates and the AI flag to false and redeploy; retain audit data and a compatible
schema. Do not enable the new gates until their implementation is complete.

## Prerequisites

- A Linux host with Docker Engine and Docker Compose v2.
- Git, Python 3, `envsubst` (usually from `gettext-base`), OpenSSL, `sed`,
  `find`, and `mktemp`.
- DNS records for the main, monitoring, and Sentry hostnames.
- A DNS record for `pg.<domain>`, an existing main-domain certificate that
  covers it (SAN or wildcard), and the selected host-interface IPv4 address for
  `PGADMIN_LISTEN_BIND_IP` in `.env.beta`.
- Existing, valid certificates at the paths referenced by the Nginx templates.
  Deployment validates certificates but never issues or renews them.
- Enough memory and disk for both PostgreSQL services, Redis services,
  observability services, images, uploads, logs, backups, and WAL. Size these
  from measured data; the repository does not claim a universal minimum.

On Debian/Ubuntu, the non-Docker utilities can be installed with:

```bash
sudo apt-get update
sudo apt-get install -y git python3 gettext-base openssl
docker info
docker compose version
```

## Prepare the repository

Clone or update the repository on the server and create a protected
`.env.beta`:

```bash
cd /srv/yamata
cp env.template .env.beta
chmod 600 .env.beta
```

Replace all placeholders and review the complete variable groups in
[`PRODUCTION_CONFIGURATION.md`](PRODUCTION_CONFIGURATION.md). The deployment
loader rejects unresolved provisioning placeholders and symlinked environment
files. Set `APP_ENV=production` and `EXTERNAL_SERVICES_MODE=live`; this pair is
required by the production deployment and operational scripts.

Production requires this worker split in `.env.beta`:

```env
CAMPAIGN_EXECUTION_ENABLED=false
SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED=true
SMART_TARGETING_TEST_SAMPLING_SCHEDULER_ENABLED=true
SMART_TARGETING_EXECUTION_CALCULATION_SCHEDULER_ENABLED=true
SMART_TARGETING_TEST_SAMPLING_MAX_PARALLEL_RUNS=1
TAG_TEST_PERFORMANCE_SCHEDULER_ENABLED=true
CLICK_RATE_SCHEDULER_ENABLED=true
CAMPAIGN_AUDIENCE_REPORT_SCHEDULER_ENABLED=true
BUNDLE_ACTION_FILE_SCHEDULER_ENABLED=true
CAMPAIGN_REFUND_RECONCILIATION_SCHEDULER_ENABLED=true
SMART_TAG_EVALUATION_ENABLED=true
SMART_TAG_EVALUATION_SCHEDULER_ENABLED=true
SMART_TAG_EVALUATION_DAILY_LIMIT_PER_CUSTOMER=2
CAMPAIGN_MESSAGE_SEND_MOCK_ENABLED=false
```

Also provide both root-level smart-tag prompt files. The deployment script
checks them and makes them readable by the non-root container user.

## Fresh deployment

For an empty/new application database, run:

```bash
cd /srv/yamata
./scripts/deploy-production-beta.sh --domain example.com
```

The wrapper performs these operations:

1. validates `.env.beta` and the required worker ownership;
2. validates pre-provisioned TLS certificates and renders nginx configuration;
3. builds/starts the Compose dependencies;
4. stops application writers and applies pending migrations through the current
   checked-in manifest (currently `0174_make_bundle_campaign_titles_unique.sql`);
5. starts and health-checks `yamata-app-beta`;
6. recreates `yamata-campaign-scheduler-beta` from the API image and effective
   environment, with campaign-only worker overrides;
7. runs `scripts/check-yamata-production.sh`.

Do not use that fresh-database path to restore a migrated production database.
The migration runbook deliberately restores and imports data before enabling
the scheduler.

## Verify the deployment

```bash
docker compose --env-file .env.beta -f docker-compose.beta.yml ps
./scripts/check-yamata-production.sh /srv/yamata
curl --fail https://example.com/api/v1/health
curl -I https://pg.example.com:14433 # expected: 401 HTTP Basic challenge
docker logs --tail 100 yamata-app-beta
docker logs --tail 100 yamata-campaign-scheduler-beta
```

Expected worker settings:

| Container | Campaign execution | Capacity, Test, execution calculation | Reports, action files, refunds | Smart-tag / short-link sync |
|---|---:|---:|---:|---:|
| `yamata-app-beta` | `false` | `true` | `true` | `true` |
| `yamata-campaign-scheduler-beta` | `true` | `false` | `false` | `false` |

The scheduler has no published port. Its bot callback base is the internal
`http://app-beta:8080`; port 443 belongs to nginx, not the API container.
The checked-in Nginx template serves the API through the main domain; it does
not define an `api.<domain>` virtual host.

## Updates and environment changes

Always use the production wrapper after changing application code, images, or
`.env.beta`:

```bash
cd /srv/yamata
git pull --ff-only
./scripts/deploy-production-beta.sh --domain example.com
```

A container restart does not reload environment variables. The wrapper
recreates the isolated scheduler so it receives the API’s new effective
configuration while retaining the required worker overrides.

Run database migrations only while both writer containers are stopped. See
[`../migrations/README.md`](../migrations/README.md) and prefer the deployment
or required-migrations scripts over ad hoc `psql` execution.

## Operations

Install the maintained host helpers when provisioning a server:

```bash
chmod +x scripts/*.sh
./scripts/install-yamata-operations.sh
```

The helper inventory and safety rules are documented in
[`../scripts/README.md`](../scripts/README.md). Important policies are:

- use `deploy-production-beta.sh` for releases;
- do not run audience and scheduler-runtime imports concurrently;
- stop the API and scheduler for selective imports;
- treat plain database dumps as untrusted input;
- keep certificate renewal separate—the deployed monitor only checks and
  alerts;
- keep backups encrypted and test restoration regularly.

## Troubleshooting

- If certificate validation fails, check the rendered hostnames and the
  `fullchain.pem`, `privkey.pem`, and chain files under `/etc/letsencrypt`.
- If the API is unhealthy, inspect PostgreSQL/Redis health first, then
  `yamata-app-beta` logs and startup configuration validation errors.
- If an environment change is absent from the scheduler, rerun the production
  wrapper; do not only restart the container.
- If a migration or import failed, leave both writers stopped, diagnose the
  first error, and follow the recovery instructions in the migration runbook.
- If HTTPS is accidentally directed to `172.30.0.20`, remove that mapping. The
  API listens on HTTP port 8080 internally; nginx is `172.30.0.30` in the
  checked-in stack.
