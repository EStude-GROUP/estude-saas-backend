#!/usr/bin/env bash
set -euo pipefail
# Fixture tests exercise restricted production-style roles, regardless of local mode.
export DATABASE_ROLE_MODE=separate APP_ENV=development
cd "$(dirname "$0")/.."
test_project="estude-g01-test-$$"
test_tmp="$(mktemp -d)"
test_s3_pid=""
cleanup(){
 if [ -n "$test_s3_pid" ];then kill "$test_s3_pid" 2>/dev/null || true;wait "$test_s3_pid" 2>/dev/null || true;fi
 docker compose -p "$test_project" -f compose.test.yml down --volumes --remove-orphans >/dev/null
 rm -rf "$test_tmp"
}
trap cleanup EXIT
if [ ! -d scripts/g01/tooling/node_modules/s3rver ];then npm ci --prefix scripts/g01/tooling --ignore-scripts --no-audit --no-fund;fi
node scripts/g01/s3-fixture.cjs "$test_tmp/objects" "$test_tmp/address" > "$test_tmp/s3.txt" 2>&1 &
test_s3_pid=$!
for attempt in {1..100};do if [ -s "$test_tmp/address" ];then break;fi;if ! kill -0 "$test_s3_pid" 2>/dev/null;then cat "$test_tmp/s3.txt";exit 1;fi;sleep 0.1;done
test -s "$test_tmp/address"
docker compose -p "$test_project" -f compose.test.yml up -d --wait
test_pg_address="$(docker compose -p "$test_project" -f compose.test.yml port postgres 5432)"
test_redis_address="$(docker compose -p "$test_project" -f compose.test.yml port redis 6379)"
export ESTUDE_TEST_OWNER_URL="postgres://estude_owner:local_owner_password@${test_pg_address}/estude_saas_test?sslmode=disable"
export ESTUDE_TEST_REDIS_URL="redis://${test_redis_address}/0"
export ESTUDE_TEST_S3_URL="$(cat "$test_tmp/address")"
export ESTUDE_INTEGRATION_ISOLATED=1
go test -race -count="${ESTUDE_TEST_COUNT:-1}" -v -run "${ESTUDE_TEST_RUN:-.}" ./tests/integration
