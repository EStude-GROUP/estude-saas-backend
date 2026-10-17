#!/usr/bin/env bash
# Explicit local-only upgrade. Reuses owner credentials in the existing Compose
# provisioner; never exports credentials or removes/resets a database volume.
set -euo pipefail
cd "$(dirname "$0")/../.."
test -f .env.platform-local
local_project="$(docker inspect estude-saas-postgres-1 --format '{{ index .Config.Labels "com.docker.compose.project" }}')"
test "$local_project" = estude-saas
local_registry_before="$(docker exec estude-saas-postgres-1 psql -U estude_owner -d estude_saas -Atqc 'SELECT md5(string_agg(id::text||slug||schema_name,chr(10) ORDER BY id)) FROM platform.tenants')"
test -n "$local_registry_before"
local_volume_before="$(docker inspect estude-saas-postgres-1 --format '{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql/data"}}{{.Name}}{{end}}{{end}}')"
test -n "$local_volume_before"
local_users_before="$(docker exec estude-saas-postgres-1 psql -U estude_owner -d estude_saas -Atqc "SELECT query_to_xml(format('SELECT count(*) FROM %I.users',schema_name),false,true,'') FROM platform.tenants ORDER BY id")"
for local_service in api worker dispatcher scheduler control provisioner;do docker tag estude-go:local "estude-saas-$local_service";done
local_compose=(docker compose --env-file .env --env-file .env.platform-local --profile app --profile control)
"${local_compose[@]}" run --rm --no-deps --entrypoint /app/estude provisioner migrate-control
"${local_compose[@]}" run --rm --no-deps --entrypoint /app/estude provisioner migrate-tenants
"${local_compose[@]}" up -d --no-build api worker dispatcher scheduler control provisioner
for local_try in {1..25};do
 if curl --max-time 2 -fsS http://127.0.0.1:8090/readyz >/dev/null 2>&1;then break;fi
 sleep 1
done
test "$(curl --max-time 3 -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8090/readyz)" = 200
test "$(curl --max-time 3 -s -o /dev/null -w '%{http_code}' -H 'Host: admin.demo-school.localhost' http://127.0.0.1:8090/api/v1/tenant)" = 200
test "$(curl --max-time 3 -s -o /dev/null -w '%{http_code}' -H 'Host: teacher.demo-school.localhost' http://127.0.0.1:8090/api/v1/dashboard/overview)" = 401
test "$(curl --max-time 3 -s -o /dev/null -w '%{http_code}' -H 'Host: parent.demo-school.localhost' http://127.0.0.1:8090/api/v1/parent/overview)" = 401
test "$(curl --max-time 3 -s -o /dev/null -w '%{http_code}' -H 'Host: platform.localhost' http://127.0.0.1:8092/api/platform/v1/tenants)" = 401
local_registry_after="$(docker exec estude-saas-postgres-1 psql -U estude_owner -d estude_saas -Atqc 'SELECT md5(string_agg(id::text||slug||schema_name,chr(10) ORDER BY id)) FROM platform.tenants')"
test "$local_registry_before" = "$local_registry_after"
local_users_after="$(docker exec estude-saas-postgres-1 psql -U estude_owner -d estude_saas -Atqc "SELECT query_to_xml(format('SELECT count(*) FROM %I.users',schema_name),false,true,'') FROM platform.tenants ORDER BY id")"
test "$local_users_before" = "$local_users_after"
test "$(docker inspect estude-saas-postgres-1 --format '{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql/data"}}{{.Name}}{{end}}{{end}}')" = "$local_volume_before"
test "$(docker exec estude-saas-postgres-1 psql -U estude_owner -d estude_saas -Atqc "SELECT count(*) FROM platform.schema_migrations WHERE version='control/006_console_jobs.sql'")" = 1
local_image="$(docker image inspect estude-go:local --format '{{.Id}}')"
for local_service in api worker dispatcher scheduler control provisioner;do
 test "$(docker inspect "estude-saas-$local_service-1" --format '{{.State.Status}}')" = running
 test "$(docker inspect "estude-saas-$local_service-1" --format '{{.Image}}')" = "$local_image"
done
printf 'PASS: local G12 control 006 and tenant 015 migrations; six Go services running on verified image; readyz/tenant 200 and protected school/control API 401; tenant registry, user counts and PostgreSQL volume retained\n'
