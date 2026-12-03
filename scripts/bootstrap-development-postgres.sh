#!/usr/bin/env bash
set -Eeuo pipefail
set +x
# Called by setup after loading the development configuration.
[[ "${APP_ENV:-}" == development && "${EXTERNAL_SERVICES_MODE:-}" == mock ]] || {
	echo 'Development mock mode required' >&2; exit 1;
}
: "${DB_HOST:?}" "${DB_PORT:?}" "${DB_NAME:?}" "${DB_USER:?}" "${DB_PASSWORD:?}"
[[ "$DB_NAME" == *_development && "$DB_USER" != postgres ]] || {
	echo 'Bootstrap requires a database ending in _development and a dedicated application role' >&2; exit 1;
}
case "$DB_HOST" in
localhost | 127.0.0.1 | ::1) ;;
*) echo 'PostgreSQL bootstrap requires a local database host' >&2; exit 1 ;;
esac

# Clear application connection settings: administrator authentication is separate.
# Use PostgreSQL credentials directly on all platforms, defaulting to postgres.
admin=(env -u PGHOST -u PGUSER -u PGDATABASE -u PGPASSWORD -u PGSERVICE -u PGSERVICEFILE)
admin+=(psql -X -v ON_ERROR_STOP=1 --set=ECHO=none --set=VERBOSITY=terse -p "$DB_PORT" -d postgres)
admin_user="${DEVELOPMENT_PG_ADMIN_USER:-postgres}"
admin_host="${DEVELOPMENT_PG_ADMIN_HOST:-$DB_HOST}"
case "$admin_host" in
localhost | 127.0.0.1 | ::1 | /*) ;;
*) echo 'Administrator connection must use a local host or socket directory' >&2; exit 1 ;;
esac
admin+=(-U "$admin_user" -h "$admin_host")
printf 'Bootstrapping local PostgreSQL database %s as %s (PostgreSQL password may be required).\n' "$DB_NAME" "$admin_user"
python3 - <<'PY' | "${admin[@]}"
import os


def literal(value):
    return "'" + value.replace("'", "''") + "'"


def identifier(value):
    return '"' + value.replace('"', '""') + '"'


name, role, password = (os.environ[key] for key in ("DB_NAME", "DB_USER", "DB_PASSWORD"))
# psql meta commands are line based; reject line breaks before generating SQL.
if any(c in value for value in (name, role, password) for c in "\r\n\x00"):
    raise SystemExit("Database bootstrap values must not contain line breaks or NUL")
n, r = literal(name), literal(role)
ni, ri = identifier(name), identifier(role)
print("SET standard_conforming_strings = on;")
print(f"""
SELECT NOT EXISTS (
    SELECT 1 FROM pg_roles WHERE rolname = {r}
    AND (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls OR NOT rolcanlogin)
) AND NOT EXISTS (
    SELECT 1 FROM pg_database WHERE datname = {n}
    AND pg_get_userbyid(datdba) <> {r}
) AS safe \\gset
\\if :safe
\\else
DO $$ BEGIN RAISE EXCEPTION 'Refusing an existing privileged/non-login role or a database owned by another role.'; END $$;
\\endif
"""
)
create_role = f"CREATE ROLE {ri} LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD {literal(password)}"
print(f"SELECT {literal(create_role)} WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = {r}) \\gexec")
print(f"SELECT {literal(f'CREATE DATABASE {ni} OWNER {ri}')} WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = {n}) \\gexec")
# Use a quoted connection string to avoid psql interpreting special database names.
conninfo = "dbname='" + name.replace("\\", "\\\\").replace("'", "\\'") + "'"
print('\\connect -reuse-previous=on ' + identifier(conninfo))
print(f"GRANT CONNECT ON DATABASE {ni} TO {ri};")
print(f"GRANT USAGE, CREATE ON SCHEMA public TO {ri};")
for extension in ("uuid-ossp", "pgcrypto", "pg_trgm", "pg_stat_statements", "pgstattuple"):
    print(f"CREATE EXTENSION IF NOT EXISTS {identifier(extension)};")
PY
