#!/usr/bin/env bash
# Off-site backup of every school (tenant) to S3 Object Lock. Run by
# estude-saas-backup.timer. Dumps stay on this host only while uploading.
set -euo pipefail
umask 077

fail() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }
cd "${SAAS_DEPLOY_DIR:-$HOME/estude-saas-backend}"
[[ -f .env && -f compose.yml ]] || fail 'Existing SaaS deployment is required'
exec 9> .backup.lock
flock -n 9 || fail 'Another backup is running'

compose=(docker compose --project-name estude-saas-prod --project-directory "$PWD" --env-file .env -f compose.yml)
[[ -n "$("${compose[@]}" ps --status running -q postgres)" ]] || fail 'postgres must be running'
mkdir -p backups
work="$(mktemp -d backups/.offsite.XXXXXX)"
trap 'rm -rf "$work"' EXIT

upload() { # name file
  local size
  size="$(stat -c %s "$2")"
  ((size > 0)) || fail "$1 dump is empty"
  "${compose[@]}" run --rm -T --no-deps --pull never backup \
    /app/backup upload --name "$1" --size "$size" < "$2"
}

"${compose[@]}" run --rm -T --no-deps --pull never backup /app/backup check > /dev/null

# Tenant roles are cluster objects that pg_dump omits; restore needs them for
# schema ownership and grants. Login passwords come from .env, not the backup.
"${compose[@]}" exec -T postgres pg_dumpall -U estude_owner --roles-only --no-role-passwords > "$work/roles.sql"
grep -q '^CREATE ROLE' "$work/roles.sql" || fail 'Role dump is incomplete'

# Custom format is one consistent snapshot of platform + every tenant schema.
"${compose[@]}" exec -T postgres pg_dump -U estude_owner -d estude_saas -Fc > "$work/database.dump"
"${compose[@]}" exec -T postgres pg_restore --list < "$work/database.dump" > /dev/null

# Verified files only: a failed dump must never become a locked recovery point.
upload roles "$work/roles.sql"
upload database "$work/database.dump"
