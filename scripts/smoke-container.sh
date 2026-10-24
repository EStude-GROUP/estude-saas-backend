#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
test_project="estude-saas-smoke-$$"
test_image="${ESTUDE_TEST_IMAGE:-estude-go:local}"
cleanup() {
  docker rm -f "$test_project-api" "$test_project-worker" "$test_project-dispatcher" "$test_project-scheduler" "$test_project-control" >/dev/null 2>&1 || true
  docker compose -p "$test_project" -f compose.test.yml down --volumes --remove-orphans >/dev/null
  rm -rf "$test_tmp"
}
test_tmp="$(mktemp -d)"
trap cleanup EXIT
trap 'echo "Container smoke test failed at line $LINENO" >&2' ERR
docker compose -p "$test_project" -f compose.test.yml up -d --wait
test_network="${test_project}_default"
test_owner_url="postgres://estude_owner:local_owner_password@postgres:5432/estude_saas_test?sslmode=disable"
docker run --rm --network "$test_network" -e MIGRATION_DATABASE_URL="$test_owner_url" "$test_image" /app/estude migrate-control
docker run --rm --network "$test_network" \
  -e MIGRATION_DATABASE_URL="$test_owner_url" -e BOOTSTRAP_ADMIN_PASSWORD='ContainerSmoke123!' \
  "$test_image" /app/estude tenant-create --slug smoke-school --name 'Smoke School' \
  --account admin --base-domain localhost --operator container-smoke > "$test_tmp/tenant.json"
docker run --rm --network "$test_network" -e MIGRATION_DATABASE_URL="$test_owner_url" -e BOOTSTRAP_OPERATOR_PASSWORD='OperatorSmoke123!' "$test_image" /app/estude operator-create --account smoke-operator
 test_jwt_secret='container-smoke-secret-with-at-least-32-bytes'
for process in api worker dispatcher scheduler control; do
  case "$process" in
    api) test_role=estude_api; test_pass=local_api_password ;;
    worker|scheduler) test_role=estude_worker; test_pass=local_worker_password ;;
    dispatcher) test_role=estude_dispatcher; test_pass=local_dispatcher_password ;;
    control) test_role=estude_control; test_pass=local_control_password ;;
  esac
  test_port_args=()
  if [ "$process" = api ]; then test_port_args=(-p '127.0.0.1::8090'); fi
  test_env_args=(-e "DATABASE_URL=postgres://${test_role}:${test_pass}@postgres:5432/estude_saas_test?sslmode=disable" -e "JWT_ACCESS_SECRET=$test_jwt_secret")
  if [ "$process" = control ];then
    test_port_args=(-p '127.0.0.1::8092')
    test_env_args=(-e "CONTROL_DATABASE_URL=postgres://${test_role}:${test_pass}@postgres:5432/estude_saas_test?sslmode=disable" -e 'PLATFORM_JWT_SECRET=independent-operator-smoke-secret-at-least-32')
  fi
  docker run -d --name "$test_project-$process" --network "$test_network" "${test_port_args[@]}" \
    "${test_env_args[@]}" -e REDIS_URL=redis://redis:6379/0 \
    "$test_image" "/app/$process" >/dev/null
done
test_http_address="$(docker port "$test_project-api" 8090/tcp)"
test_ready=false
for attempt in {1..40}; do
  if curl --fail --silent "http://${test_http_address}/readyz" > "$test_tmp/ready.json"; then test_ready=true; break; fi
  sleep 0.25
done
if [ "$test_ready" != true ]; then echo 'Container API failed readiness' >&2; exit 1; fi
curl --fail --silent --show-error -H 'Host: admin-smoke-school.localhost' -H 'Content-Type: application/json' \
  --data '{"accountName":"admin","password":"ContainerSmoke123!"}' \
  "http://${test_http_address}/api/v1/auth/admin/login" > "$test_tmp/login.json"
# Assert the CLI, API and queue processes in the built image worked together.
test_schema="$(docker compose -p "$test_project" -f compose.test.yml exec -T postgres \
  psql -U estude_owner -d estude_saas_test -Atc "SELECT schema_name FROM platform.tenants WHERE slug = 'smoke-school'")"
if [[ ! "$test_schema" =~ ^tenant_[0-9a-f]{32}$ ]]; then echo 'Invalid provisioned schema' >&2; exit 1; fi
test_delivered=false
for attempt in {1..40}; do
  test_count="$(docker compose -p "$test_project" -f compose.test.yml exec -T postgres \
    psql -U estude_owner -d estude_saas_test -Atc "SELECT count(*) FROM ${test_schema}.notifications")"
  if [ "$test_count" = 1 ]; then test_delivered=true; break; fi
  sleep 0.25
done
if [ "$test_delivered" != true ]; then echo 'Container worker failed delivery' >&2; exit 1; fi
test_runtime_user="$(docker image inspect "$test_image" --format '{{.Config.User}}')"
if [ "$test_runtime_user" != 10001 ]; then echo 'Image runtime is not the expected unprivileged user' >&2; exit 1; fi
test_control_address="$(docker port "$test_project-control" 8092/tcp)"
curl --fail --silent --show-error -H 'Host: platform.localhost' -H 'Content-Type: application/json' --data '{"accountName":"smoke-operator","password":"OperatorSmoke123!"}' "http://${test_control_address}/api/platform/v1/login" > "$test_tmp/operator-login.json"
test_control_token="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["data"]["accessToken"])' "$test_tmp/operator-login.json")"
test_school_token="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["data"]["accessToken"])' "$test_tmp/login.json")"
test_status="$(curl --silent --output /dev/null --write-out '%{http_code}' -H 'Host: admin-smoke-school.localhost' -H "Authorization: Bearer $test_control_token" "http://${test_http_address}/api/v1/auth/me")"
test "$test_status" = 401
test_status="$(curl --silent --output /dev/null --write-out '%{http_code}' -H 'Host: platform.localhost' -H "Authorization: Bearer $test_school_token" "http://${test_control_address}/api/platform/v1/me")"
test "$test_status" = 401
curl --fail --silent --show-error "http://${test_http_address}/api/v1/health" > "$test_tmp/health.json"
echo 'PASS: container CLI, API, control API, scheduler, dispatcher, worker, notification, separate credentials and non-root runtime' 
