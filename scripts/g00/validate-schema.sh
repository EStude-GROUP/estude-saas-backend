#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
test_project="estude-g00-schema-$$"
cleanup() { docker compose -p "$test_project" -f compose.test.yml down --volumes --remove-orphans >/dev/null; }
trap cleanup EXIT
docker compose -p "$test_project" -f compose.test.yml up -d --wait postgres
{
  echo 'BEGIN; CREATE SCHEMA g00_design; SET LOCAL search_path = g00_design, pg_catalog;'
  cat docs/g00/schema.target.sql
  cat scripts/g00/schema-assertions.sql
  echo 'ROLLBACK;'
} | docker compose -p "$test_project" -f compose.test.yml exec -T postgres psql -v ON_ERROR_STOP=1 -U estude_owner -d estude_saas_test
