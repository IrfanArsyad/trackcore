#!/usr/bin/env bash
# First-start initialisation of the TrackCore database (postgis/postgis
# image, /docker-entrypoint-initdb.d). Runs once, as the bootstrap
# superuser, only when the data volume is empty.
#
#   TRACKCORE_DB_OWNER  owns the schema; used for migrations and for
#                       pg_dump/pg_restore. BYPASSRLS is required because
#                       every tenant table uses FORCE ROW LEVEL SECURITY and
#                       backups/restores must see and write all tenants.
#   TRACKCORE_DB_APP_USER  runtime role (NOSUPERUSER, NOBYPASSRLS): row-level
#                       security is enforced for every request; it receives
#                       DML grants from the migrator (database.runtimeRole).
#
# PostGIS and pgcrypto are created here by the superuser so the
# non-superuser owner can run the migrations (CREATE EXTENSION IF NOT
# EXISTS is then a no-op).
set -euo pipefail

: "${TRACKCORE_DB_NAME:=trackcore}"
: "${TRACKCORE_DB_OWNER:=trackcore_owner}"
: "${TRACKCORE_DB_APP_USER:=trackcore_app}"
: "${TRACKCORE_DB_OWNER_PASSWORD:?TRACKCORE_DB_OWNER_PASSWORD is required}"
: "${TRACKCORE_DB_APP_PASSWORD:?TRACKCORE_DB_APP_PASSWORD is required}"

ident='^[a-z_][a-z0-9_]{0,62}$'
for v in "$TRACKCORE_DB_NAME" "$TRACKCORE_DB_OWNER" "$TRACKCORE_DB_APP_USER"; do
  if [[ ! "$v" =~ $ident ]]; then
    echo "invalid identifier: $v" >&2
    exit 1
  fi
done
if [[ "$TRACKCORE_DB_OWNER" == "$TRACKCORE_DB_APP_USER" ]]; then
  echo "owner and runtime roles must differ" >&2
  exit 1
fi

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres \
  -v owner="$TRACKCORE_DB_OWNER" -v owner_pw="$TRACKCORE_DB_OWNER_PASSWORD" \
  -v app="$TRACKCORE_DB_APP_USER" -v app_pw="$TRACKCORE_DB_APP_PASSWORD" \
  -v db="$TRACKCORE_DB_NAME" <<'SQL'
CREATE ROLE :"owner" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION BYPASSRLS PASSWORD :'owner_pw';
CREATE ROLE :"app" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'app_pw';
CREATE DATABASE :"db" OWNER :"owner" ENCODING 'UTF8' TEMPLATE template0;
REVOKE ALL ON DATABASE :"db" FROM PUBLIC;
GRANT CONNECT, TEMPORARY ON DATABASE :"db" TO :"app";
SQL

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$TRACKCORE_DB_NAME" \
  -v owner="$TRACKCORE_DB_OWNER" -v app="$TRACKCORE_DB_APP_USER" <<'SQL'
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS pgcrypto;
ALTER SCHEMA public OWNER TO :"owner";
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO :"app";
-- objects the owner creates later are usable by the runtime role
ALTER DEFAULT PRIVILEGES FOR ROLE :"owner" IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO :"app";
ALTER DEFAULT PRIVILEGES FOR ROLE :"owner" IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO :"app";
ALTER DEFAULT PRIVILEGES FOR ROLE :"owner" IN SCHEMA public GRANT EXECUTE ON FUNCTIONS TO :"app";
SQL

echo "trackcore: database ${TRACKCORE_DB_NAME} ready (owner ${TRACKCORE_DB_OWNER}, runtime ${TRACKCORE_DB_APP_USER})"
