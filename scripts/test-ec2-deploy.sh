#!/usr/bin/env bash
# Exercise deployment sequencing and recovery without SSH or production Docker.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT
mkdir -p "$fixture/bin"
TEST_IMAGE="ghcr.io/saas-estude/estude-saas-backend@sha256:$(printf 'a%.0s' {1..64})"
export TEST_IMAGE
export PATH="$fixture/bin:$PATH"

cat > "$fixture/bin/docker" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "$TEST_LOG"
if [[ "$1" == --config ]]; then shift 2; fi
case "$1" in
  login) cat > /dev/null; exit 0 ;;
  pull) [[ "$TEST_MODE" != pull ]]; exit ;;
  rm) [[ "$*" == 'rm --force estude-saas-migrate-123-1' ]]; exit ;;
  inspect)
    if [[ "${*: -1}" == estude-backend-dev ]]; then
      echo 'unchanged-legacy-container 0'
    elif [[ "$TEST_MODE" == wrong-image ]]; then
      echo old-image
    else
      echo "$TEST_IMAGE"
    fi
    exit 0 ;;
esac
[[ "$1" == compose ]]
case " $* " in
  *' config --quiet '*) [[ "$TEST_MODE" != config ]]; exit ;;
  *' ps --status running -q '* ) echo "container-${*: -1}"; exit 0 ;;
  *' stop --timeout 60 '*) exit 0 ;;
  *' pg_dump '*) [[ "$TEST_MODE" != backup ]]; printf 'database archive'; exit 0 ;;
  *' pg_restore --list '*) cat > /dev/null; [[ "$TEST_MODE" != archive ]]; exit ;;
  *' migrate-control '*) [[ "$TEST_MODE" != control ]]; exit ;;
  *' migrate-tenants '*) [[ "$TEST_MODE" != tenants ]]; exit ;;
  *' up -d '*) [[ "$TEST_MODE" != start ]]; exit ;;
esac
echo "Unexpected mock Docker command: $*" >&2
exit 1
MOCK
cat > "$fixture/bin/sha256sum" <<'MOCK'
#!/usr/bin/env bash
echo 'unchanged-legacy-nginx /etc/nginx/conf.d/estude-backend.conf'
MOCK
cat > "$fixture/bin/curl" <<'MOCK'
#!/usr/bin/env bash
printf 'curl %s\n' "$*" >> "$TEST_LOG"
[[ "$TEST_MODE" != health ]]
MOCK
cat > "$fixture/bin/sleep" <<'MOCK'
#!/usr/bin/env bash
exit 0
MOCK
chmod +x "$fixture/bin/"*

assert_contains() { grep -Fq -- "$2" "$1" || { echo "Missing: $2" >&2; exit 1; }; }
assert_absent() { if grep -Fq -- "$2" "$1"; then echo "Unexpected: $2" >&2; exit 1; fi; }
count=0
run_case() {
  export TEST_MODE="$1"
  case_dir="$fixture/$TEST_MODE"
  export SAAS_DEPLOY_DIR="$case_dir/estude-saas-backend"
  export TEST_LOG="$case_dir/docker.log"
  mkdir -p "$SAAS_DEPLOY_DIR/releases/123-1"
  deploy_dir="$SAAS_DEPLOY_DIR"
  cat > "$deploy_dir/.env" <<'ENV'
# Keep comments and secrets verbatim.
SAAS_IMAGE='old-image'
DATABASE_PASSWORD='private-value'
BASE_DOMAIN=saas.estude.io.vn
ENV
  cp "$deploy_dir/.env" "$case_dir/original.env"
  printf 'old compose\n' > "$deploy_dir/compose.yml"
  printf 'new compose\n' > "$deploy_dir/releases/123-1/compose.yml"
  : > "$TEST_LOG"
  rc=0
  printf 'ephemeral-token' | bash "$root/deploy/ec2/deploy.sh" "$TEST_IMAGE" \
    "$deploy_dir/releases/123-1/compose.yml" 'github-actions[bot]' > "$case_dir/output" 2>&1 || rc=$?
  if [[ "$TEST_MODE" == success ]]; then
    [[ "$rc" == 0 ]] || { cat "$case_dir/output"; exit 1; }
    assert_contains "$deploy_dir/.env" "SAAS_IMAGE=$TEST_IMAGE"
    assert_contains "$deploy_dir/.env" "DATABASE_PASSWORD='private-value'"
    assert_contains "$deploy_dir/.env" '# Keep comments and secrets verbatim.'
    [[ "$(stat -c '%a' "$deploy_dir/.env")" == 600 ]]
    cmp "$case_dir/original.env" "$deploy_dir/backups/release-123-1/.env"
    cmp "$deploy_dir/compose.yml" "$deploy_dir/releases/123-1/compose.yml"
    assert_contains "$deploy_dir/deployed-image.txt" "$TEST_IMAGE"
    # Backup is validated before migrations; both migrations precede startup.
    dump_line="$(grep -n 'pg_restore --list' "$TEST_LOG" | cut -d: -f1)"
    control_line="$(grep -n 'migrate-control' "$TEST_LOG" | cut -d: -f1)"
    tenant_line="$(grep -n 'migrate-tenants' "$TEST_LOG" | cut -d: -f1)"
    up_line="$(grep -n 'up -d' "$TEST_LOG" | cut -d: -f1)"
    ((dump_line < control_line && control_line < tenant_line && tenant_line < up_line))
  else
    [[ "$rc" != 0 ]] || { echo "Expected $TEST_MODE failure" >&2; exit 1; }
    [[ ! -f "$deploy_dir/deployed-image.txt" ]]
    case "$TEST_MODE" in
      config|pull)
        assert_absent "$TEST_LOG" 'stop --timeout'
        assert_absent "$TEST_LOG" 'migrate-control'
        cmp "$case_dir/original.env" "$deploy_dir/.env" ;;
      backup|archive)
        assert_absent "$TEST_LOG" 'migrate-control'
        assert_contains "$TEST_LOG" 'up -d --no-deps --pull never api control worker dispatcher scheduler provisioner'
        cmp "$case_dir/original.env" "$deploy_dir/.env" ;;
      control|tenants)
        assert_absent "$TEST_LOG" 'up -d'
        assert_contains "$case_dir/output" 'no automatic rollback'
        cmp "$case_dir/original.env" "$deploy_dir/.env" ;;
      start|health|wrong-image)
        assert_contains "$case_dir/output" 'no automatic rollback' ;;
    esac
  fi
  # No registry credentials remain, and neither tokens nor env secrets leak.
  [[ -z "$(find "$deploy_dir" -maxdepth 1 -name '.registry.*' -print)" ]]
  assert_absent "$case_dir/output" ephemeral-token
  assert_absent "$case_dir/output" private-value
  assert_absent "$TEST_LOG" 'down'
  assert_absent "$TEST_LOG" 'prune'
  assert_absent "$TEST_LOG" 'up -d postgres'
  assert_contains "$TEST_LOG" "--project-directory $deploy_dir"
  ((count+=1))
  printf 'PASS deployment: %s\n' "$TEST_MODE"
}

for mode in success config pull backup archive control tenants start health wrong-image; do
  run_case "$mode"
done

# Remote lock prevents concurrent manual/CI deploys before Docker is touched.
export TEST_MODE=locked
case_dir="$fixture/locked"
export SAAS_DEPLOY_DIR="$case_dir/estude-saas-backend"
export TEST_LOG="$case_dir/docker.log"
mkdir -p "$SAAS_DEPLOY_DIR/releases/123-1"
touch "$SAAS_DEPLOY_DIR/"{.env,compose.yml}
touch "$SAAS_DEPLOY_DIR/releases/123-1/compose.yml" "$TEST_LOG"
exec 8> "$SAAS_DEPLOY_DIR/.deploy.lock"
flock -n 8
if printf token | bash "$root/deploy/ec2/deploy.sh" "$TEST_IMAGE" \
  "$SAAS_DEPLOY_DIR/releases/123-1/compose.yml" actor > "$case_dir/output" 2>&1; then
  echo 'Concurrent deployment was not rejected' >&2
  exit 1
fi
[[ ! -s "$TEST_LOG" ]]
assert_contains "$case_dir/output" 'Another SaaS deployment is running'
flock -u 8
((count+=1))
printf 'PASS deployment: locked\n%s deployment tests passed\n' "$count"
