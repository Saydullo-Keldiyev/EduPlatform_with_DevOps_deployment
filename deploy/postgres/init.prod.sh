#!/bin/sh
set -eu

: "${EDU_APP_PASSWORD:?EDU_APP_PASSWORD kerak}"
: "${EDU_WORKER_PASSWORD:?EDU_WORKER_PASSWORD kerak}"

psql --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" \
  --set=app_password="$EDU_APP_PASSWORD" \
  --set=worker_password="$EDU_WORKER_PASSWORD" <<'SQL'
SELECT format('CREATE ROLE edu_app LOGIN PASSWORD %L NOSUPERUSER NOBYPASSRLS', :'app_password') \gexec
SELECT format('CREATE ROLE edu_worker LOGIN PASSWORD %L NOSUPERUSER BYPASSRLS', :'worker_password') \gexec
SQL
