# Production configuration

This document describes the configuration consumed by the current application
and production Compose stack. The complete variable inventory is
[`env.template`](../env.template); parsing, defaults, and startup validation live
in [`config/production.go`](../config/production.go).

## Configuration files

The standalone Go process reads environment variables and then fills unset
values from a repository-root `.env` file. Existing process variables win over
`.env` values.

The production scripts use a separate `.env.beta` file. They parse it as dotenv
data through `scripts/load_dotenv.py`; they do not execute it as shell code.
The file must be a regular, non-symlink file and is changed to mode `0600`.
Use one `KEY=VALUE` entry per line. Quoted values and comments are supported,
but shell expansion and command substitution are not.

To prepare a new file:

```bash
cp env.template .env.beta
chmod 600 .env.beta
```

Replace every provisioning placeholder such as `$domain`, `$db_password`, and
`$jwt_secret`. Set `APP_ENV=production` and `EXTERNAL_SERVICES_MODE=live` in
this production file. The strict production loader rejects unresolved placeholders.
Do not commit `.env`, `.env.beta`, credentials, private keys, or provider
tokens.

## Required startup values

`LoadProductionConfig` validates these values on every startup:

- Database: non-empty `DB_HOST`, `DB_NAME`, `DB_USER`, and `DB_PASSWORD`, with
  `DB_PORT` in the valid TCP port range.
- JWT: `JWT_SECRET_KEY` of at least 32 characters, positive access/refresh
  token TTLs, and non-empty issuer and audience. A secret is currently required
  even when the optional RSA fields are populated.
- System identities: valid UUIDs in `SYSTEM_USER_UUID`, `TAX_USER_UUID`,
  `SYSTEM_WALLET_UUID`, and `TAX_WALLET_UUID`; non-empty system/tax mobiles and
  emails; and a valid `SYSTEM_SHEBA_NUMBER`.
- Crypto: no provider credential is needed when `CRYPTO_ENABLED=false`. When
  enabled, `CRYPTO_DEFAULT_PLATFORM=oxapay` and non-empty `OXA_BASE_URL` and
  `OXA_API_KEY` are required.
- Email: because `EMAIL_HOST` defaults to a non-empty SMTP host, username,
  password, and sender address must normally be configured.
- SMS: `mock` needs no external credential; `payamsms` needs source number,
  username, and password; other provider domains need an API key and source
  number.
- Cache: a Redis URL is required when Redis caching is enabled.
- Smart-tag evaluation: when enabled, a model and valid scheduler, batching,
  validation, retry, rate-limit, and timeout settings are required. Both prompt
  files at the repository root must also be readable.

Invalid numeric, Boolean, duration, or optional floating-point text currently
falls back to the code default rather than producing a parse error. Use Go
duration syntax (`23ms`, `30s`, `15m`, `24h`) and verify effective container
values after deployment.

## Variable groups

| Group | Prefixes or principal variables | Notes |
|---|---|---|
| Build/runtime identity | `APP_ENV`, `EXTERNAL_SERVICES_MODE`, `VERSION`, `COMMIT_HASH`, `BUILD_TIME` | Valid pairs are `development`/`mock`, `staging`/`mock`, and `production`/`live`. The supported application configuration has no `local` mode; Swagger is exposed in `development`. |
| PostgreSQL | `DB_*`, `POSTGRES_SHM_SIZE` | Compose forces the app host to `postgres-beta`; PostgreSQL 15 uses a configurable shared-memory mount. |
| HTTP server | `SERVER_*` | The API defaults to port 8080; the metrics listener is separate. |
| JWT/authentication | `JWT_*`, `PASSWORD_*`, `SESSION_*` | See the required-value caveat above. |
| Edge/security | `TLS_*`, `CORS_ALLOWED_ORIGINS` | The CORS origins value applies to the development router; production edge policy is static. |
| Logging/observability | `LOG_*`, `METRICS_*`, `SENTRY_*` | Metrics default to port 9090 and path `/metrics`. |
| Redis/cache | `CACHE_*`, `REDIS_PASSWORD` | Compose injects `redis://redis-beta:6379` for the app. |
| Deployment | `DOMAIN`, `API_DOMAIN`, `MONITORING_DOMAIN`, `SENTRY_*_DOMAIN`, `PGADMIN_*`, `CERTBOT_EMAIL`, `GRAFANA_ADMIN_PASSWORD`, backup variables | The deployment script renders nginx from the explicit domain argument. pgAdmin credential paths refer to protected host files; they are not credential values. |
| Business identities | `ADMIN_*`, `SYSTEM_*`, `TAX_*` | UUIDs must match the database identities and wallets. |
| Messaging | `SMS_*`, `PAYAM_SMS_*`, `BALE_*`, `BALE_ADMIN_*`, `RUBIKA_*`, `SPLUS_*`, `MESSAGE_*`, `IR_HTTPS_PROXY` | The optional IR proxy applies to OTP SMS, campaign sends, test sends, and Payam/Candoo balance checks. Bale provider behavior is documented in [`bale.md`](bale.md); campaign-scheduler admin notifications are described in [Admin notifications](#admin-notifications). |
| Payments | `ATIPAY_*`, `CRYPTO_*`, `OXA_*` | Set `CRYPTO_ENABLED=false` to disable crypto payments; only OxaPay is accepted when enabled. |
| Bot/schedulers | `BOT_*`, `CAMPAIGN_*`, `SMART_TARGETING_*_SCHEDULER_*`, `TAG_TEST_PERFORMANCE_SCHEDULER_*`, `CLICK_RATE_SCHEDULER_*`, `BUNDLE_ACTION_FILE_SCHEDULER_*` | Production deliberately splits API-owned and campaign-execution workers. The API exclusively owns daily delivery-rate and click-integrity monitors. |
| Smart-tag evaluation | `SMART_TAG_EVALUATION_*`, `OPENAI_API_KEY` | The API owns these jobs in the current production topology. Use `SMART_TAG_EVALUATION_OPENAI_HTTP_PROXY` for a dedicated OpenAI proxy. |
| Certificate monitor | `CERT_ALERT_*`, `DOMAIN_MONITOR_*` | Monitoring checks and alerts; it does not issue or renew certificates. |

Comma-separated values are used for string slices such as origins, supported
coins, admin mobiles, API keys, and IP lists. `ADMIN_2FA_MOBILES` is a
comma-separated `mobile:value` map.

## Outbound proxies

`IR_HTTPS_PROXY` configures the shared PayamSMS, Candoo, Bale, Rubika, and Splus
provider transport. `SMART_TAG_EVALUATION_OPENAI_HTTP_PROXY` configures only the
OpenAI client. A non-empty explicit proxy overrides the standard environment
proxy on that transport. Empty, whitespace-only, and case-insensitive `null`
values mean no explicit proxy; the default Go transport then continues to honor
`HTTP_PROXY`, `HTTPS_PROXY`, their lowercase forms, and `NO_PROXY`/`no_proxy`.

Explicit proxy URLs must be absolute and use `http`, `https`, or `socks5`.
Invalid non-empty standard or explicit proxy URLs fail configuration or client
initialization instead of surfacing later as provider request errors. Proxy
credentials are redacted from test-send logs and omitted from parser errors.
The beta Compose file passes standard proxy variables through with empty
defaults and supplies internal application, PostgreSQL, and Redis hosts in the
default `NO_PROXY` bypass list.

## Admin notifications

The application sends admin alerts to a configured Bale group through the Bot
API. This uses a separate bot from the `BALE_*` campaign messaging:

- `BALE_ADMIN_ENABLED` (default `false`) enables the notifier. When enabled for
  live sending, `BALE_ADMIN_BOT_TOKEN` and `BALE_ADMIN_CHAT_ID` are required.
- `BALE_ADMIN_BASE_URL` (default `https://tapi.bale.ai`) and
  `BALE_ADMIN_TIMEOUT` (default `10s`) bound the send.
- `BALE_ADMIN_FORCE_LIVE` (default `false`) is a development/staging-only escape
  hatch that sends real messages while the rest of the app remains mocked; never
  set it in production.

Campaign scheduler failures and audience-shortfall alerts are asynchronous and
best-effort. Campaign-monitor and Payam/Candoo balance alerts wait for the Bale
send result before updating their state. Uncertain campaign-monitor outcomes
require manual reconciliation; failed balance alerts can be attempted on the
next scheduled check. Each alert makes one attempt. The bot and group must
already exist and the bot must be able to post to the group.

New-ticket and customer-reply alerts use Bale asynchronously after saving.
Signup and login send new-user admin alerts asynchronously after verification
commits. Platform-settings and segment-price alerts also use Bale.
Campaign submission, rejection, cancellation, and automatic approval keep
admin SMS alongside Bale, and customer SMS remains where applicable. Automatic
approval reuses the existing notification ledger with a separate `bale` row;
existing claims, including failed or incomplete ones, suppress another automatic
attempt. An accepted row means the sender returned success, including a mock
send, not that the message was read. Disabled Bale delivery creates no Bale
claim.

Deposit receipt and invoice request alerts reach both the configured Bale group
and deposit reviewers by SMS. Invoice requests still require a reviewer; their
success and rate-limit cleanup depend on the synchronous reviewer SMS result,
while Bale is best-effort. When disabled, Bale returns unavailable. Enabled mock
delivery simulates success without a network request unless force-live is set.
See [Bale admin notifications](bale.md#admin-notifications) for the full event
matrix and delivery behavior.

## Production scheduler ownership

The checked-in production workflow requires the following `.env.beta` values:

```env
CAMPAIGN_EXECUTION_ENABLED=false
CAMPAIGN_DELIVERY_RATE_MONITOR_ENABLED=true
CAMPAIGN_DELIVERY_RATE_MONITOR_SCHEDULE=02:00
CAMPAIGN_CLICK_INTEGRITY_MONITOR_ENABLED=true
CAMPAIGN_CLICK_INTEGRITY_MONITOR_SCHEDULE=03:00
CAMPAIGN_MONITOR_LOOKBACK_DAYS=5
CAMPAIGN_DELIVERY_RATE_THRESHOLD=0.8
CAMPAIGN_MONITOR_NOTIFICATION_MAX_ATTEMPTS=3
CAMPAIGN_MONITOR_NOTIFICATION_RETRY_DELAY=1s
CAMPAIGN_MONITOR_JOB_TIMEOUT=15m
SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED=true
SMART_TARGETING_TEST_SAMPLING_SCHEDULER_ENABLED=true
SMART_TARGETING_EXECUTION_CALCULATION_SCHEDULER_ENABLED=true
# Default is 1. Increase only after verifying PostgreSQL can sustain concurrent audience scans.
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

Both campaign monitors are independent of `CAMPAIGN_EXECUTION_ENABLED`. The API
owns them exclusively; the isolated worker and staging campaign worker explicitly
disable them. Each run selects the single Tehran calendar day
`CAMPAIGN_MONITOR_LOOKBACK_DAYS` before the run date. A delivery rate below
`CAMPAIGN_DELIVERY_RATE_THRESHOLD` or any click-integrity discrepancy triggers an
administrator warning. Ambiguous provider notification outcomes require manual
reconciliation rather than automatic resending.

`scripts/deploy-campaign-scheduler-beta.sh` derives a private worker from the
running API container and overrides those responsibilities:

| Process | Campaign execution | Capacity / Test / execution calculation | Reports, action files, refunds | Smart-tag / short-link sync |
|---|---:|---:|---:|---:|
| `yamata-app-beta` | off | on | on | on |
| `yamata-campaign-scheduler-beta` | on | off | off | off |

The capacity, Test-sampling, and execution-calculation switches are independent.
The API is also the sole click-rate scheduler owner; the isolated campaign
worker explicitly disables it. The staging Compose overlay follows the same
ownership rule. PostgreSQL serializes click-rate batches and validates the
cursor across accidental overlaps, but this is not lifetime leader election;
keep one designated scheduler owner.
The application default for `CLICK_RATE_SCHEDULER_INTERVAL` is `2m`; the
production Compose stack supplies `1m`. Each run processes at most
`CLICK_RATE_SCHEDULER_MAX_BATCHES_PER_RUN` batches (default `100`) of
`CLICK_RATE_SCHEDULER_BATCH_SIZE` ID positions (default `5000`), and each
batch is bounded by `CLICK_RATE_SCHEDULER_JOB_TIMEOUT` (default `30s`). The
Backfill is partial until the scheduler reports completion, so do not treat
click counts or rates as complete immediately after migration `0173`.
Existing `.env.beta` files are not updated when `env.template` changes;
explicitly enable the audience-report, bundle action-file, and refund
reconciliation schedulers in them and redeploy the API.
When either of the latter switches is omitted, it inherits the capacity switch
for backward compatibility; set both explicitly in production. The API also
owns campaign-audience report generation, bundle action-file processing, refund
reconciliation, smart-tag evaluation, and external short-link synchronization
because they use its persistent data volumes or central scheduling state. Test
sampling has one worker by default. Set
`SMART_TARGETING_TEST_SAMPLING_MAX_PARALLEL_RUNS=2` only after confirming that
PostgreSQL has headroom for two simultaneous large audience scans.

`CAMPAIGN_REFUND_RECONCILIATION_ELIGIBILITY_DELAY` is `96h` in the current
template and Compose stack. It intentionally exceeds the latest scheduled
non-Candoo delivery-status poll (88 hours), so zero-delivery refunds cannot be
reconciled while a provider outcome is still pending.

This prevents two processes from claiming the same job family. Run
`scripts/deploy-production-beta.sh` after any image or environment change;
restarting a container does not reload its environment.

## Smart-tag prompt and API-key handling

When `SMART_TAG_EVALUATION_ENABLED=true`, these repository-root files are
required and bind-mounted read-only by Compose:

```text
SMART_TAG_EVALUATION_PERSONA_ANALYSIS_SYSTEM_PROMPT
SMART_TAG_EVALUATION_TAG_SCORING_SYSTEM_PROMPT
```

`SMART_TAG_EVALUATION_OPENAI_API_KEY_ENV` names the environment variable that
contains the API key and defaults to `OPENAI_API_KEY`. Configure the named
variable, not the prompt files, with the credential.

## Campaign review AI prompt handling

For the complete private bundle setup and updates, see
[`PRODUCTION_DEPLOYMENT.md`](PRODUCTION_DEPLOYMENT.md#campaign-review-policy-bundle).
The automated review and third-page preview enforcement are implemented.
Development and staging default to enabled with mock AI; explicit false values
opt out. Production remains disabled pending deployment verification; keep
`CAMPAIGN_REVIEW_ENABLED`, `CAMPAIGN_REVIEW_TEST_ENABLED` and
`CAMPAIGN_REVIEW_AI_ENABLED` false there until deployment verification has
passed. `CAMPAIGN_REVIEW_TEST_ENABLED` refers only to the single-number
`/test-send` preview, not campaigns with `phase=test`. `/test-send` uses the
generic `/api/` proxy location and its default proxy timeout settings.

Campaign review AI ships disabled in production, so no prompt file is needed
there and every finalized campaign continues to manual admin review. When the
stage is enabled in production, the file named by
`CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT` must exist in the container (mount it
read-only, like the smart-tag prompt files). Missing or invalid review settings
produce sanitized diagnostics instead of aborting startup and leave the review
in manual handling. With an enabled valid policy, a complete approved review can
use the guarded automatic approval transaction.
`CAMPAIGN_REVIEW_OPENAI_API_KEY_ENV` names the variable that holds the
credential and defaults to `OPENAI_API_KEY`.
`CAMPAIGN_REVIEW_AI_TRANSPORT` is independently set to `mock` or `live`;
development and staging default to `mock`, production defaults to `live`.
Staging can opt into live campaign-review AI while other external services
remain mocked. This requires destination-restricted proxy egress and does not
enable direct public egress.

Only `pass` and `suspicious` are accepted from the provider. A missing,
unparseable, or out-of-range answer is recorded as a stage error and never as an
accusation, so an enabled stage cannot approve a campaign on its own.

The pipeline runs for every campaign finalized through the customer update
endpoint: one review row is written after the budget transaction commits, and a
review failure is logged instead of failing finalization. With the stage
disabled the row stays in manual review, so the approval queue behaves exactly as
it did before the pipeline existed.

## Runtime caveats

- TLS terminates at nginx in the production stack; `TLS_ENABLED=false` is appropriate
  for the internal HTTP hop. Certificate paths in the nginx template must
  already exist under `/etc/letsencrypt`.
- Fiber currently hard-codes its CORS allowlist (except development origins),
  security headers, global limit of 2,000 requests/minute, and auth limit of
  20 requests/minute in `app/router/routes.go`. Nginx defines separate per-IP zones of 100 API
  requests/minute, 5 auth requests/minute, and 200 general requests/minute in
  `docker/nginx/nginx.conf`.
- The app’s default body limit is 100 MiB. Nginx separately allows 100 MiB for
  media and bot audience uploads and 50 MiB for admin short-link CSV uploads.
- The public health endpoint is `/api/v1/health`; nginx also maps `/health` to
  it on the main domain.
- pgAdmin is served only at `https://pg.<domain>:14433`, behind Nginx Basic Auth
  and pgAdmin internal authentication. Nginx binds that port only to
  `PGADMIN_LISTEN_BIND_IP`, the selected host interface address. Its password
  and htpasswd sources are Docker secrets referenced by protected, Git-ignored
  files in the checkout's `.secrets` directory. Follow
  [PGADMIN_DEPLOYMENT.md](PGADMIN_DEPLOYMENT.md) for the required permissions,
  firewall rule, certificate SAN/wildcard check, and credential rotation rules.

## Verification

Validate configuration and behavior before cutover:

```bash
go test ./config ./app/router ./app/middleware
docker compose --env-file .env.beta -f docker-compose.beta.yml config --quiet
./scripts/deploy-production-beta.sh --domain example.com
./scripts/check-yamata-production.sh /srv/yamata
curl --fail https://example.com/api/v1/health
```

Use [`PRODUCTION_DEPLOYMENT.md`](PRODUCTION_DEPLOYMENT.md) for deployment and
[`../PRODUCTION_MIGRATION.md`](../PRODUCTION_MIGRATION.md) for a server
migration or restored production database.

PersiaFava campaign routing is disabled by default. Set `PERSIAFAVA_SMS_ENABLED=true`, `PERSIAFAVA_SMS_API_KEY`, and an HTTPS `PERSIAFAVA_SMS_BASE_URL` to enable it. Balance monitoring uses `PERSIAFAVA_BALANCE_MONITOR_*` settings and is disabled by default. PersiaFava request IDs are six-character base-36 values allocated by a non-reusing database sequence; do not use overlapping IDs from another system on the same account. The provider has not documented its ID retention period or request limits.
