#!/usr/bin/env bash
# Invoked by CI over SSH. Registry token arrives on stdin, never in argv or .env.
set -euo pipefail
umask 077

fail() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }
[[ $# == 3 ]] || fail 'Usage: deploy.sh IMAGE@sha256:DIGEST COMPOSE_FILE REGISTRY_USER'
image="$1"
[[ "$image" =~ ^ghcr\.io/[a-z0-9._/-]+/estude-saas-backend@sha256:[a-f0-9]{64}$ ]] || fail 'Invalid SaaS image digest'
[[ "$3" =~ ^[a-zA-Z0-9][a-zA-Z0-9-]*(\[bot\])?$ ]] || fail 'Invalid registry username'
registry_user="$3"
candidate="$(realpath "$2")"
[[ -f "$candidate" ]] || fail 'Missing release compose file'
# Override is used by the isolated deployment tests; CI uses the default path.
cd "${SAAS_DEPLOY_DIR:-$HOME/estude-saas-backend}"
[[ -f .env && -f compose.yml ]] || fail 'Existing SaaS deployment is required'
exec 9> .deploy.lock
flock -n 9 || fail 'Another SaaS deployment is running'

apps=(api control worker dispatcher scheduler provisioner)
current=(docker compose --project-name estude-saas-prod --project-directory "$PWD" --env-file .env -f compose.yml)
next=(docker compose --project-name estude-saas-prod --project-directory "$PWD" --env-file .env -f "$candidate")
phase=preflight
registry_config=''
env_tmp=''
backup=''
migration_container=''
cleanup() {
  code=$?
  trap - EXIT
  if [[ -n "$migration_container" ]]; then
    docker rm --force "$migration_container" > /dev/null 2>&1 || true
  fi
  if [[ -n "$registry_config" ]]; then rm -rf "$registry_config"; fi
  if [[ -n "$env_tmp" ]]; then rm -f "$env_tmp"; fi
  if ((code != 0)); then
    if [[ "$phase" == stopped ]]; then
      # No migration has started, so resuming the original version is safe.
      "${current[@]}" up -d --no-deps --pull never "${apps[@]}" </dev/null || true
    elif [[ "$phase" == migrating || "$phase" == starting ]]; then
      printf 'SaaS deployment failed during %s. Database may have changed; no automatic rollback.\nBackup: %s\n' "$phase" "$backup" >&2
    fi
  fi
  exit "$code"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

# Compare the existing Node deployment before/after, without changing its files.
legacy_before="$(docker inspect --format '{{.Id}} {{.RestartCount}}' estude-backend-dev)"
nginx_before="$(sha256sum /etc/nginx/conf.d/estude-backend.conf)"
"${current[@]}" config --quiet
SAAS_IMAGE="$image" "${next[@]}" config --quiet
for service in postgres redis; do
  [[ -n "$("${current[@]}" ps --status running -q "$service")" ]] || fail "$service must already be running"
done
registry_config="$(mktemp -d .registry.XXXXXX)"
docker --config "$registry_config" login ghcr.io --username "$registry_user" --password-stdin
docker --config "$registry_config" pull "$image"

release="$(basename "$(dirname "$candidate")")"
[[ "$release" =~ ^[0-9]+-[0-9]+$ ]] || fail 'Invalid release directory (expected RUN_ID-ATTEMPT)'
mkdir -p backups
release_backup="backups/release-$release"
mkdir "$release_backup"
cp -p compose.yml "$release_backup/compose.yml"
cp -p .env "$release_backup/.env"
backup="$PWD/$release_backup/database.dump"

phase=stopped
"${current[@]}" stop --timeout 60 "${apps[@]}" </dev/null
"${current[@]}" exec -T postgres pg_dump -U estude_owner -d estude_saas -Fc > "$backup"
[[ -s "$backup" ]] || fail 'Database backup is empty'
"${current[@]}" exec -T postgres pg_restore --list < "$backup" > /dev/null

phase=migrating
migration_container="estude-saas-migrate-$release"
for command in migrate-control migrate-tenants; do
  timeout --signal=TERM --kill-after=15s 10m env SAAS_IMAGE="$image" "${next[@]}" \
    run --name "$migration_container" --rm -T --no-deps --pull never provisioner /app/estude "$command" </dev/null
done
migration_container=''

# Persist only the image selection; retain all existing credentials and comments.
env_tmp="$(mktemp .env.deploy.XXXXXX)"
awk -v image="$image" '
  /^[[:space:]]*SAAS_IMAGE[[:space:]]*=/ { if (!seen++) print "SAAS_IMAGE=" image; next }
  { print }
  END { if (!seen) print "SAAS_IMAGE=" image }
' .env > "$env_tmp"
chmod 600 "$env_tmp"
mv "$env_tmp" .env
env_tmp=''
cp "$candidate" compose.yml
phase=starting
"${current[@]}" up -d --no-deps --pull never "${apps[@]}" </dev/null

ready=false
for ((attempt=0; attempt<30; attempt++)); do
  if curl --fail --silent --max-time 3 http://127.0.0.1:8090/readyz > /dev/null \
    && curl --fail --silent --max-time 3 http://127.0.0.1:8092/readyz > /dev/null; then
    ready=true
    break
  fi
  sleep 2
done
[[ "$ready" == true ]] || fail 'SaaS API/control did not become ready'
for service in "${apps[@]}"; do
  container="$("${current[@]}" ps --status running -q "$service")"
  [[ -n "$container" && "$container" != *$'\n'* ]] || fail "$service is not running"
  [[ "$(docker inspect --format '{{.Config.Image}}' "$container")" == "$image" ]] || fail "$service image differs from release"
done
curl --fail --silent --show-error --max-time 15 https://saas-api.estude.io.vn/readyz > /dev/null
[[ "$(docker inspect --format '{{.Id}} {{.RestartCount}}' estude-backend-dev)" == "$legacy_before" ]] || fail 'Legacy Node container changed during deployment'
[[ "$(sha256sum /etc/nginx/conf.d/estude-backend.conf)" == "$nginx_before" ]] || fail 'Legacy Nginx configuration changed during deployment'
curl --fail --silent --show-error --max-time 15 https://api.estude.io.vn/api/v1/health > /dev/null
printf '%s\n' "$image" > deployed-image.txt
phase=complete
printf 'SaaS deployment succeeded: %s\nBackup: %s\n' "$image" "$backup"
