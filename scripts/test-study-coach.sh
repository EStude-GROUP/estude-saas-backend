#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
test_project="estude-study-coach-test-$$"
cleanup() { docker compose -p "$test_project" -f compose.test.yml down --volumes --remove-orphans >/dev/null; }
trap cleanup EXIT
docker compose -p "$test_project" -f compose.test.yml up -d --wait
test_pg_address="$(docker compose -p "$test_project" -f compose.test.yml port postgres 5432)"
export ESTUDE_TEST_OWNER_URL="postgres://estude_owner:local_owner_password@${test_pg_address}/estude_saas_test?sslmode=disable"
export ESTUDE_INTEGRATION_ISOLATED=1
go test -race -count=1 ./internal/modules/studycoach ./internal/transport/httpapi
