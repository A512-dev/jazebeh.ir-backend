# Local development
Local and CI builds write generated binaries to the Git-ignored root `bin/` directory.

Manual admin approval schedules the campaign for 15 seconds after approval. Each dispatched tracking batch gets two provider status checks, due after 15 and 30 seconds. Workers pick up due work on their next poll.

Install and start PostgreSQL and Redis yourself. Create a dedicated PostgreSQL database and user manually as described below, or let setup create them with `./scripts/setup-development.sh --bootstrap-postgres`. Do not use a production database. Redis may use a password; put a percent-encoded Redis URL in the configuration. On Arch Linux, Ubuntu 24.04+, and macOS 14+, run:

```sh
./scripts/configure-development-env.sh
./scripts/setup-development.sh
```

The first script creates `.env.development` when needed and opens it in `$EDITOR`; supply database connection settings and `CACHE_REDIS_URL`. The setup script checks PostgreSQL and Redis, downloads Go modules, applies migrations to an empty database, and installs a VS Code launch configuration if one does not already exist. If Go is missing, setup installs it with pacman on Arch Linux, apt on Ubuntu, or Homebrew on macOS; on macOS it installs Homebrew first if needed. On Arch, `sudo pacman -Syu --needed go` performs a full system upgrade as part of the installation and keeps pacman's confirmation prompt. These installations can request administrator approval. PostgreSQL and Redis are not installed or started by these scripts. Both scripts have Bash shebangs and can be invoked directly from Bash or Fish.

Select **Yamata development** in VS Code and press Run. If an existing `.vscode/launch.json` was retained, add the configuration from `config/development.launch.json`. The API listens at `http://127.0.0.1:8080`; point the frontend there. The process owns all schedulers and creates a local bot using the configured `BOT_USERNAME` and `BOT_PASSWORD`. Use `./scripts/verify-development.sh` to check the dependencies and, when running, the health endpoint.

`MESSAGE_PLATFORM_SETTINGS_DEACTIVATED_TEMPLATE` in `.env.development` controls the SMS sent when an admin deactivates a platform service. Its two `{}` placeholders are the service name and platform, in that order.


The default browser frontend origins are `http://localhost:8081` and `http://127.0.0.1:8081`. Existing `.env.development` files are not overwritten: update `CORS_ALLOWED_ORIGINS` there if they still contain the old port. Mock payment callbacks require the owning customer's bearer token; the path and reservation invoice numbers must match. Production gateway callbacks remain unauthenticated and use real gateway verification.

## Structured invoice PDF rendering

Install Chromium locally for the customer transaction-invoice endpoint. The service looks for `chromium`, `chromium-browser`, or `google-chrome` on `PATH`; set `CHROMIUM_EXECUTABLE` in `.env.development` or the application environment when the executable has another path. The renderer validates the browser and embedded resources at startup and blocks network and file subresources while rendering. Chromium's own sandbox is disabled; run the application in an appropriately isolated environment.

Run the real-browser integration test with:

```sh
CHROMIUM_EXECUTABLE=/path/to/chromium go test ./app/services -run TestTransactionInvoicePDFServiceChromiumIntegration -count=1 -v
```

The production image installs Alpine's `chromium` package and uses `/usr/bin/chromium` as `appuser`. The API Compose service sets `HOME=/tmp` so Chromium can write its runtime files on the read-only container filesystem. Chromium's own sandbox is disabled; the container's existing isolation and `no-new-privileges` setting remain active. Browser processes consequently share the API container's access to its environment and mounted files.

Setup creates the configured `MOCK_SEED_ADMIN_USERNAME` administrator once with `superadmin`; the development template sets `ADMIN_2FA_MOBILES=devadmin:989120000000` for login. Match the mapping key to `MOCK_SEED_ADMIN_USERNAME` if you change the username, and add this mapping to existing `.env.development` files if it is empty. Change `MOCK_SEED_ADMIN_PASSWORD` before the first seed if desired; retries intentionally do not rotate an existing password. `bootstrap-mock-admin.sh` remains available only for an empty mock database. Start the usual login challenge. With `APP_ENV=development`, users and admins can enter any six-digit OTP for login. Signup and password reset require the issued code. The test mobile must use the `989...` format. Do not use production credentials or data.

Demo user and campaign scripts read the newly generated signup OTP from `MOCK_OTP_OUTBOX`, waiting for asynchronous delivery. The outbox path must be accessible to the scripts. For another OTP provider, set `DEMO_OTP` to the received code. `MOCK_OTP_CODE` no longer controls OTP generation.

To preview delivery, clicks and actions for a saved Smart Targeting campaign, see [Simulate a saved campaign](campaign-tag-performance.md#simulate-a-saved-campaign). The simulator creates a copy in the same bundle and includes it in bundle reports.

The development migration tracker refuses an existing untracked database and records an incomplete migration before applying it. Once the underlying SQL or data problem has been repaired, rerun setup: it retries that incomplete migration before proceeding to later files. Do not delete or mark the tracker complete to bypass a failed migration. Setup inserts missing mock fixtures without overwriting existing rows: the three account types, one mock admin and bot, 100 tags (10 inactive), 100,000 deterministic audience profiles, sender lines, prices, hierarchy references, segment factors, and sequence counters. An existing bot's password is not rotated; `BOT_PASSWORD` must match the stored password when campaign execution is enabled. Store runtime files under `data/`, and keep `.env.development` private. Simulated OTP messages are written to the mode-0600 `data/mock-otp.jsonl` outbox so a developer can complete sign-in; this file contains sensitive codes and must not be shared.

Migration output can include PostgreSQL `NOTICE` messages for existing extensions, absent objects removed with `IF EXISTS`, and indexes already created by unique constraints; these are not migration failures.

## Automatic PostgreSQL bootstrap

After configuring `.env.development` (including a nonempty `DB_PASSWORD` and the Redis URL), run:

```sh
./scripts/configure-development-env.sh
./scripts/setup-development.sh --bootstrap-postgres
```

This creates the configured login role and database, grants `CONNECT` and `USAGE, CREATE` on `public`, and installs `uuid-ossp`, `pgcrypto`, `pg_trgm`, `pg_stat_statements`, and `pgstattuple` before running migrations as the application role. It also repairs missing extensions when retrying a migration such as 0131. Ordinary setup without the flag continues to use an existing database without administrator access.

On all platforms, bootstrap connects directly as the PostgreSQL administrator `postgres` using `DB_HOST` and `DB_PORT`. It prompts for that role's PostgreSQL password when required; bootstrap does not use sudo. An administrator connection is required because an application role cannot grant itself superuser-only extensions. To provide another PostgreSQL administrator username, run:

```sh
./scripts/setup-development.sh --bootstrap-postgres --postgres-admin-user my_admin
```

You can also set `DEVELOPMENT_PG_ADMIN_USER` in your environment or `.env.development`; the command-line option takes precedence. For a nonstandard socket directory, set `DEVELOPMENT_PG_ADMIN_HOST=/path/to/socket/directory`; it may also be `127.0.0.1`, `localhost`, or `::1`. The administrator connection uses `DB_PORT` and the maintenance database `postgres`. For password authentication, use the administrator's `.pgpass` file or the interactive psql password prompt. Application `DB_PASSWORD` is not used for administrator authentication.

Bootstrap only accepts local hosts and database names ending in `_development`. Existing roles keep their passwords; `DB_PASSWORD` must match. It refuses an existing privileged/non-login application role or a database owned by another role. It does not install PostgreSQL extension packages, start services, or change `shared_preload_libraries`; see below if an extension is unavailable or query statistics need enabling.

## Create the PostgreSQL user and database manually

For a new local installation, open `psql` as a PostgreSQL administrator. On Linux with the standard `postgres` system account:

```sh
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d postgres
```

On macOS, if your login role is the PostgreSQL administrator, use `psql -X -v ON_ERROR_STOP=1 -U "$(whoami)" -d postgres` instead. Inside `psql`, run:

```sql
CREATE ROLE yamata_development LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;
\password yamata_development
CREATE DATABASE yamata_development OWNER yamata_development;
\connect yamata_development
GRANT CONNECT ON DATABASE yamata_development TO yamata_development;
GRANT USAGE, CREATE ON SCHEMA public TO yamata_development;
\quit
```

The password command prompts securely. These creation commands are for a new role and database; if they already exist, inspect them before changing anything. The database name must end in `_development`. The application role owns the database and runs the migrations, so it owns the tables and sequences it creates; additional table grants or default privileges are unnecessary for this setup. It does not need superuser privileges.

Run `./scripts/configure-development-env.sh` and set these values in `.env.development`, using the password you entered:

```dotenv
DB_HOST=127.0.0.1
DB_PORT=5432
DB_NAME=yamata_development
DB_USER=yamata_development
DB_PASSWORD=your-local-development-password
DB_SSL_MODE=disable
```

Check the connection, then run setup after configuring Redis too:

```sh
psql -h 127.0.0.1 -p 5432 -U yamata_development -d yamata_development -W \
  -c 'SELECT current_user, current_database();'
./scripts/setup-development.sh
```

## PostgreSQL extensions and query statistics

If migration 0131 reports `permission denied to create extension "pg_stat_statements"` / `Must be superuser to create this extension`, rerun `./scripts/setup-development.sh --bootstrap-postgres`, or use the manual administrator commands below. Do not grant superuser to the application role or change the migration tracker.

The migrations use `uuid-ossp`, `pgcrypto`, `pg_trgm`, `pg_stat_statements`, and `pgstattuple`. To avoid extension permission errors during manual setup, install all five as a PostgreSQL administrator before running setup. The empty-database check permits extension-owned objects such as the `pg_stat_statements` views, while still rejecting existing untracked application tables or views.

For example, on Linux, open `sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d yamata_development` and run:

```sql
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
CREATE EXTENSION IF NOT EXISTS pgstattuple;
\dx
\quit
```

Then run `./scripts/setup-development.sh` again as your normal OS user.

Migration 0131 creates `pg_stat_statements` and `pgstattuple`. If setup reports permission denied, create them in the development database using a PostgreSQL superuser. For example, if the current macOS username is a PostgreSQL superuser and the database uses the default local address:

```sh
psql -h 127.0.0.1 -p 5432 -U "$(whoami)" -d yamata_development \
  -c 'CREATE EXTENSION IF NOT EXISTS pg_stat_statements;'
psql -h 127.0.0.1 -p 5432 -U "$(whoami)" -d yamata_development \
  -c 'CREATE EXTENSION IF NOT EXISTS pgstattuple;'
./scripts/setup-development.sh
```

Use the actual database host, port, name and PostgreSQL administrator role if they differ; the macOS username is not necessarily a PostgreSQL superuser. If an extension is unavailable, install the matching PostgreSQL extension package for the server version first. Setup retries the incomplete migration; do not modify the tracker.

Creating `pg_stat_statements` allows the migration to proceed, but querying it also requires its library to be preloaded at PostgreSQL server startup. If `SELECT count(*) FROM pg_stat_statements;` reports that it must be loaded via `shared_preload_libraries`, inspect the active server configuration as an administrator:

```sh
psql -h 127.0.0.1 -p 5432 -U "$(whoami)" -d yamata_development \
  -c 'SHOW config_file;' -c 'SHOW shared_preload_libraries;'
```

Add `pg_stat_statements` to `shared_preload_libraries` in the active PostgreSQL configuration, preserving any other listed libraries (for example, `shared_preload_libraries = 'existing_library,pg_stat_statements'`). Restart the PostgreSQL server using the method appropriate to its installation; a configuration reload alone is insufficient. This server-wide setting affects all databases on that instance. Verify the setting and query the view again after the restart:

```sh
psql -h 127.0.0.1 -p 5432 -U yamata_development -d yamata_development \
  -c 'SHOW shared_preload_libraries;' -c 'SELECT count(*) FROM pg_stat_statements;'
```

The count can be zero. Preloading is needed for query statistics, not for migration 0131 to create the extension; `pgstattuple` does not require this preload.

Audience-spec Redis entries are populated from PostgreSQL on the first request for each platform and expire after five minutes. An empty Redis cache immediately after setup is expected; the application rebuilds it on demand.

In mock mode, provider sends and status lookups, certificate alerts, short-link publication, smart-tag evaluation and payments are simulated. Delivery outcomes are stable per message and approximately 20% fail. Mock delivery still changes campaign records, statistics, refunds and wallet data. SMS log entries intentionally omit message bodies and OTPs. Ticket attachment downloads from remote URLs are disabled.

The backend's default Go HTTP transport blocks remote destinations in development. Staging additionally permits its own host and internal application/GlitchTip names. This is defense in depth, not a firewall: a custom transport or another process can bypass it, so use OS/container egress restrictions when validating complete isolation.

The Atipay backend returns a mock token and accepts a simulated callback; it cannot control a separately built frontend that may redirect the browser to the real gateway. The frontend must recognize mock tokens and use a local mock-payment flow before end-to-end payment testing. The OxaPay mock returns a local wallet path, but does not emulate a complete gateway UI.

## Campaign review configuration

Automatic campaign review stays disabled: `CAMPAIGN_REVIEW_ENABLED`,
`CAMPAIGN_REVIEW_TEST_ENABLED` and `CAMPAIGN_REVIEW_AI_ENABLED` default to
`false`, and finalized campaigns continue to manual admin review. The loader and
the read-only Compose mount are wired but only load the policy when an
enforcement gate is enabled.

Campaign review uses a development policy manifest, local prohibited phrase
list and local system prompt. The tracked example templates are intentionally
incomplete; keep `prohibited-phrases.development.txt` and
`system-prompt.development.txt` as ignored local files, prepared from the
examples, before enabling review:

```dotenv
CAMPAIGN_REVIEW_POLICY_FILE=./config/campaign-review/policy.development.json
CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT=./config/campaign-review/system-prompt.development.txt
CAMPAIGN_REVIEW_TEST_TIMEOUT=120s
```

A development profile is accepted only with `EXTERNAL_SERVICES_MODE=mock`.
Production and staging Compose mount the bundle directory read-only at
`/etc/yamata/campaign-review`; staging mounts `./config/campaign-review`, while
the beta Compose file reads the host-only `CAMPAIGN_REVIEW_CONFIG_DIR` variable
and fails if the directory is missing. See
[`config/campaign-review/README.md`](../config/campaign-review/README.md) for the
manifest fields, phrase format and bundle procedure.

PersiaFava campaign sends can be exercised offline with the existing mock external-services and campaign-message-send settings. Live configuration uses `PERSIAFAVA_SMS_ENABLED` and `PERSIAFAVA_SMS_API_KEY`; never add provider credentials to development templates.
