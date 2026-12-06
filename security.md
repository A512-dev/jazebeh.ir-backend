# Security assessment scope — Yamata no Orochi

**Repository:** [amirphl/Yamata-no-Orochi](https://github.com/amirphl/Yamata-no-Orochi)

This document defines a current, repository-specific security assessment. It is
not a completed audit and does not assert that the controls below are effective
or that every review target is exploitable. Record evidence, affected versions,
and exploitability separately for each confirmed finding.

## Objective

Assess the application, its isolated workers, external integrations, production
deployment, operational tooling, and software supply chain from offensive and
defensive perspectives. Prioritize paths that expose customer data, permit
cross-tenant or privilege access, alter money or campaign delivery, execute
untrusted files or dump content, or weaken recovery.

Use OWASP Top 10, OWASP API Security Top 10, and OWASP ASVS as test guides, but
base conclusions on this repository's actual routes and trust boundaries rather
than a generic checklist.

## Current system and assets

The assessment must cover:

- A Go 1.26 application using Fiber v3, GORM, JWT, PostgreSQL, and Redis. The
  production images use the Go 1.26.2 toolchain; dependencies are recorded in
  `go.mod` and `go.sum`.
- Customer, admin, and bot authentication; admin captcha/OTP flows; customer
  sessions; route-based admin permissions; and maker-checker access-control
  requests.
- Bundles, multi-platform campaigns, Smart Targeting, audience profiles and
  phone numbers, short links/clicks, multimedia, tickets, reports, and durable
  asynchronous jobs.
- Wallets, immutable transactions, agency discounts, deposit receipts, invoices,
  Atipay callbacks, crypto-payment requests/callbacks, refunds, taxes, and Sheba
  data.
- PayamSMS, Candoo, Bale, Rubika, Soroush Plus, email, OpenAI, Atipay, Oxapay,
  Sentry/GlitchTip, proxy, and external short-link credentials and egress paths.
- The beta-named production Compose stack: PostgreSQL 15, Redis 8, OpenResty/
  Nginx, GlitchTip with its own PostgreSQL/Redis, Prometheus, Grafana, exporters,
  cAdvisor, pgAdmin, a frontend image, and monitoring sidecars.
- The isolated `yamata-campaign-scheduler-beta`, which is the sole campaign
  execution process. The API owns the other schedulers and external short-link
  synchronization; duplicate ownership can cause duplicate sends or writes.
- The separate Rust 1.85/Axum external short-link service for `jzbe.ir`, its
  bearer-token API, optional source-IP allowlist, PostgreSQL database, and durable
  SQLite click spool. Its source and lockfile are under `external-shortlink/`.
- Python operational/AI/import utilities and their dependency sets, Windows
  PostgreSQL dump scripts, shell deployment/restore scripts, GitHub Actions, and
  GHCR image publication.

The frontend is referenced as `yamata-frontend-beta`, but its source is not in
this repository. Obtain its source, image configuration, and build provenance or
explicitly record that portion as unassessed.

High-value data includes audience and customer PII, phone numbers, Sheba and
invoice data, wallet balances and transactions, campaign/recipient reports,
uploaded files, JWTs and sessions, admin identities, provider/API credentials,
database dumps, `.env.beta`, TLS private keys, pgAdmin secrets, prompts, logs,
Sentry events, backups, and Docker images.

## Existing controls to verify

These are implementation facts and assessment starting points, not assurance
claims:

- `config/production.go` requires `APP_ENV=production` with
  `EXTERNAL_SERVICES_MODE=live`; non-production environments use mock mode.
  Production deployment scripts reject unsafe environment pairings and staging
  container targets.
- `scripts/load-yamata-env.sh` and `scripts/load_dotenv.py` parse dotenv content
  as data instead of executing it. Deployment rejects symlinked `.env.beta` and
  requires key production secrets to be non-template values.
- `app/router/routes.go` configures request IDs, trusted-proxy restrictions,
  body/connection timeouts, security headers, CORS, compression, recovery,
  API/authentication rate limits, and separate customer/admin/bot JWT middleware.
  Swagger routes are registered only for development/local environments.
- `app/middleware/authorization_middleware.go` resolves admin permissions through
  a central route registry and denies unmapped routes. Token validation includes
  revocation checks.
- Nginx terminates public TLS, adds security headers, applies request/connection
  limits, blocks common sensitive file paths, restricts metrics locations, and
  keeps application and stateful services off published host ports.
- PostgreSQL uses SCRAM initialization/configuration. pgAdmin has no published
  port and sits on isolated networks behind a dedicated Nginx proxy on a selected
  host interface and port 14433, with Nginx Basic Auth plus pgAdmin login.
- The API and several supporting containers use non-root users, read-only root
  filesystems, `no-new-privileges`, tmpfs, and capability restrictions. The
  isolated scheduler additionally drops all capabilities and publishes no port.
- Selective restores treat plain dumps as untrusted input: an allowlist filter
  emits only accepted `COPY` sections, imports run in one transaction, and target
  schema/emptiness/data invariants are checked. Backup archives use SHA-256
  manifests and protected files.
- Production migration/deployment scripts stop writers where required and check
  API/scheduler image identity and worker ownership. Certificate tooling
  validates and alerts but does not issue or renew certificates.

Verify each control with negative tests and effective runtime configuration, not
only by observing that code or configuration exists.

## Source-informed priority review targets

The following observations deserve early review. They are not, by themselves,
proof of a vulnerability:

1. **Configured API-key and IP-list controls are not an active boundary.**
   `REQUIRE_API_KEY`, `ALLOWED_API_KEYS`, `IP_WHITELIST`, and `IP_BLACKLIST` are
   loaded in `config/production.go`, but the router does not consume those
   fields. `apiKeyMiddleware` hardcodes its requirement to false and contains a
   placeholder key; the custom IP check contains only an example address. Do not
   claim those environment settings protect production. Confirm intended
   behavior and remove or implement the unused controls deliberately.
2. **Session environment settings are not used by login/signup persistence.**
   `SESSION_TIMEOUT` and `SESSION_CLEANUP_INTERVAL` are loaded, while the current
   login/signup flows use `utils.SessionTimeout`. Test actual expiry, revocation,
   cleanup, refresh behavior, and administrative/session invalidation rather
   than assuming the environment changes them.
3. **Production CORS is a fixed router list.** `CORS_ALLOWED_ORIGINS` supplies
   development origins; production uses the list in `app/router/routes.go`.
   Verify wildcard handling, credentialed requests, actual public domains, and
   consistency between Fiber and Nginx.
4. **Public payment callbacks require strong application-level verification.**
   The live Atipay callback and crypto provider webhook are intentionally
   unauthenticated routes. Test provider authentication, signature/shared-secret
   handling where supported, replay protection, invoice/customer binding,
   amount/currency verification, state transitions, and idempotency. Never rely
   on callback secrecy or invoice-number guessing.
5. **Administrative OTP exceptions are high-risk configuration.** Review
   `ADMIN_OTP_BYPASS_MOBILES`, admin 2FA mappings, and login-OTP forwarding for
   authorization, production enablement, data disclosure, audit evidence, and
   safe behavior when lists are empty or malformed.
6. **Redis network isolation is the visible protection boundary.** Compose
   currently comments out the Redis config/command and uses a URL without
   credentials despite exposing password-related environment fields. Confirm
   effective `requirepass`/ACL settings and network reachability; do not assume
   setting `REDIS_PASSWORD` enables authentication.
7. **Build reproducibility needs improvement or explicit risk acceptance.**
   The production Dockerfile installs `swag@latest`; the Compose file currently
   references `glitchtip/glitchtip:latest`; several base images/actions use tags
   rather than immutable digests/SHAs; Python requirements include unpinned or
   ranged dependencies. Go and Rust lockfiles provide stronger resolution but do
   not remove image/tool/action risk. Check for known vulnerabilities and pin or
   verify update provenance according to the project's release policy.
8. **Host observability has elevated access.** cAdvisor is privileged with host
   mounts/devices, and node exporter mounts host filesystems read-only. Assess
   container escape, metadata exposure, image provenance, and whether this access
   is required. Compare it with the more restrictive API/scheduler profiles.
9. **Long-running and large-data routes need resource-abuse tests.** Review the
   100 MiB application body limit, large upload/report overrides, 50–70 minute
   budgets, CSV/XLSX processing, large exports, audience scans, and scheduler
   concurrency for memory/disk/connection exhaustion and timeout mismatches.
10. **Migration and backup artifacts are operationally sensitive.** Migration
    `0119` destroys smart-tag history and `0174` renames duplicate campaign
    titles without a down migration. Server archives contain secrets and private
    keys. Test authorization, confirmation gates, encryption, retention,
    checksum validation, rollback, and restore handling without exposing real
    secrets in evidence.

## Application and API test plan

### Authentication, authorization, and tenancy

- Build a route/middleware matrix from `app/router/routes.go`, including admin,
  bot, customer, callback, health, report, upload, and every short-link route.
- Test missing, malformed, expired, revoked, replayed, and algorithm-confused
  tokens; issuer/audience enforcement; customer/admin/bot token confusion; and
  authorization after account deactivation or permission changes.
- Test object-level ownership for campaign, Bundle, wallet, transaction, agency,
  report, ticket, multimedia, deposit-receipt, and short-link identifiers.
- Verify every admin route has an intentional permission mapping and that
  maker-checker requests prevent self-approval or unauthorized privilege changes.
- Test OTP/captcha brute force, replay, expiry, resend abuse, enumeration,
  race conditions, bypass lists, and rate-limit evasion through proxy headers.
- Check cache behavior for authenticated responses and ensure request IDs,
  errors, logs, metrics, and Sentry events do not disclose tokens or PII.

### Injection, files, redirects, and business logic

- Review GORM/raw SQL, dynamic sorting/filtering, JSONB fields, templates, shell
  invocation, and Python subprocesses for injection and unsafe evaluation.
- Test multimedia, ticket, receipt, action-file, CSV, and XLSX workflows for type
  confusion, parser exploits, formula injection, path traversal, overwrite,
  symlink, decompression/resource bombs, unauthorized download, and stored XSS.
- Test short-link creation/visits for open redirects, unsafe schemes, host and
  Unicode confusion, UID enumeration, cache poisoning, duplicate allocation,
  test-click exclusion, and redirect-log privacy.
- Exercise wallet charge, payment, discount, invoice, refund, campaign pricing,
  cancellation, and approval flows for negative/overflow values, rounding,
  replay, double spend/refund/send, stale state, and cross-agency access.
- Flood or concurrently claim asynchronous jobs to test leases, retries,
  idempotency, sequence resets, current-row elections, scheduler separation, and
  graceful-shutdown flushing.
- Test Payam status-batch timeouts, transaction rollback, and restart recovery:
  each batch's results and remaining-ID cursor must advance together. Treat the
  cursor as remaining work, not an audit history; verify reporting against sent
  SMS rows and account for different database backup recovery points.

### External short-link and provider boundaries

- Test the Rust `/api/` bearer token independently of its optional IP allowlist;
  use constant-time comparison expectations, token-file permissions, replay and
  pagination limits, malformed mapping/click data, and idempotent acknowledgments.
- Verify public redirects cannot reach administrative or internal API routes and
  that health/readiness endpoints expose no sensitive data.
- Back up and restore PostgreSQL plus the SQLite spool and its `-wal`/`-shm`
  files; test duplicate or missing click delivery during recovery.
- Review provider callback/client TLS, proxy bypass, redirect following,
  certificate validation, timeouts, response-size bounds, credential redaction,
  and mock-to-live egress guards.

## Infrastructure and operations review

- Enumerate authorized DNS records and exposed services. On the main host,
  distinguish public 80/443 from the interface-bound pgAdmin listener on 14433;
  confirm PostgreSQL, Redis, the API, scheduler, and monitoring services have no
  unintended host publication.
- Review host firewall rules independently of Docker, including the pgAdmin
  source-IP policy, SSH restrictions, sudo, patching, fail2ban, and system tuning.
- Validate all four Compose subnets, internal pgAdmin networks, SCRAM-only
  pgAdmin database access, Basic Auth secret readability, Host-header limits,
  TLS ciphers/protocols, HSTS/CSP compatibility, and proxy-header trust.
- Inspect actual container users, capabilities, writable mounts, seccomp/AppArmor,
  image digests, health checks, restart policies, log rotation, and secrets in
  image layers or `docker inspect` output. Treat environment variables as
  accessible to sufficiently privileged operators and avoid printing them.
- Review backup/restore and migration scripts for unsafe paths, symlink races,
  shell injection, archive traversal, partial recovery, secret persistence,
  unintended source shutdown, and recovery-point/data-gap handling.
- Follow `PRODUCTION_MIGRATION.md` for restore testing. Never use the aggregate
  down manifest or an unknown production database as a test target.

## Dependency and supply-chain review

Inventory direct and transitive Go, Rust, Python, Docker, frontend, GitHub Action,
and OS dependencies. Run appropriate lockfile-aware vulnerability, secret, and
static-analysis scanners in an isolated environment; manually triage reachability
and version evidence rather than forwarding raw scanner output as findings.

Review CI/CD permissions, third-party action provenance, artifact retention,
GHCR publishing, mutable tags, base-image updates, generated Swagger tooling,
branch/release controls, and whether the deployed image matches the reviewed
commit. Record the frontend and externally managed GlitchTip components
explicitly when their provenance cannot be verified.

## Testing rules

- Obtain authorization for every non-public host, account, provider, and external
  service. Prefer staging/mock mode and synthetic data.
- Do not run destructive tests, mass messaging, real payments/refunds, credential
  rotation, migration repair, or high-impact load tests against production
  without a separate approved window and rollback plan.
- Coordinate availability tests, bound request rates and payload sizes, and stop
  at the agreed impact threshold.
- Do not place real secrets, phone numbers, tokens, dumps, or customer reports in
  tickets, screenshots, logs, or proof-of-concept artifacts.
- Include authenticated and unauthenticated tests, manual review, and negative
  regression cases. Preserve a clean reproduction using synthetic identities.

## Required deliverables

Provide:

- An executive summary and an explicit statement of tested, excluded, and
  inaccessible components.
- Findings rated Critical/High/Medium/Low with affected asset/version,
  preconditions, reproduction steps, technical and business impact,
  exploitability, and minimal redacted evidence.
- Concrete remediation and verification steps, plus infrastructure, deployment,
  backup, and supply-chain hardening recommendations.
- Chained attack paths showing how individually lower-risk issues combine.
- A prioritized remediation roadmap and regression-test recommendations.
- A separate list of unverified hypotheses and scanner-only results so they are
  not mistaken for confirmed vulnerabilities.
