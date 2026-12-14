#!/usr/bin/env bash
# Go testlari alohida bazada (eduplatform_test): avval migratsiya, keyin go test.
# Dev worker ishlab tursa ham testlarga ta'sir qilmaydi.
#   scripts/test.sh                  — hammasi
#   scripts/test.sh ./internal/modules/finance/ -run TestFinanceFlow -v
set -euo pipefail
cd "$(dirname "$0")/.."
set -a
. ./.env
set +a

: "${TEST_DATABASE_URL:?TEST_DATABASE_URL kerak}"
: "${TEST_MIGRATE_DATABASE_URL:?TEST_MIGRATE_DATABASE_URL kerak}"
db() { local u="${1%%\?*}"; echo "${u##*/}"; }
if [ "$(db "$TEST_DATABASE_URL")" = "$(db "${DATABASE_URL:-}")" ]; then
  echo "TEST_DATABASE_URL dev bazasiga qarab turibdi ($(db "$TEST_DATABASE_URL")) — alohida baza ko'rsating" >&2
  exit 1
fi

if ! out=$(MIGRATE_DATABASE_URL="$TEST_MIGRATE_DATABASE_URL" go run ./cmd/manage migrate up 2>&1); then
  echo "$out" >&2
  exit 1
fi
if [ $# -eq 0 ]; then set -- ./...; fi
go test -count=1 "$@"
