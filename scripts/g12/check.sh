#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
export GOMEMLIMIT="${GOMEMLIMIT:-256MiB}"
check_name="${1:?check name required}"
check_dir="${ESTUDE_G12_EVIDENCE_DIR:-/tmp/estude-g12-evidence}"
mkdir -p "$check_dir"
rm -f "$check_dir/$check_name.exit"
set +e
(
 set -e
 case "$check_name" in
 go-checks)
  test -z "$(gofmt -l cmd internal migrations tests)"
  node --check scripts/g12/browser.cjs
  go vet ./...
  go test -race -count=1 ./...
  go build ./cmd/...
  ;;
 integration) ESTUDE_G02_BROWSER=0 bash scripts/test-g01.sh ;;
 final-api) ESTUDE_TEST_RUN=TestG12 bash scripts/test-g01.sh ;;
 browser)
  export ESTUDE_BROWSER_PRODUCTION=1 ESTUDE_G03_BROWSER=1 ESTUDE_G04_BROWSER=1 ESTUDE_G05_BROWSER=1 ESTUDE_G06_BROWSER=1 ESTUDE_G07_BROWSER=1 ESTUDE_G08_BROWSER=1 ESTUDE_G09_BROWSER=1 ESTUDE_G10_BROWSER=1 ESTUDE_G11_BROWSER=1 ESTUDE_G12_BROWSER=1
  ESTUDE_TEST_RUN='TestG02Identity/chrome_four_portals_and_cross_tab_ui' bash scripts/test-g02.sh
  ;;
 docker-build) docker build -t estude-go:local . ;;
 container-smoke) bash scripts/smoke-container.sh; bash scripts/g10/smoke-pdf.sh ;;
 local-upgrade) bash scripts/g12/local-upgrade.sh ;;
 frontend-unit) cd ../estude-frontend; node --test --test-concurrency=2 tests/*.test.cjs ;;
 frontend-build)
  cd ../estude-frontend
  check_backup="$(mktemp -d)"
  cp tsconfig.json next-env.d.ts "$check_backup/"
  trap 'cp "$check_backup/tsconfig.json" tsconfig.json; cp "$check_backup/next-env.d.ts" next-env.d.ts; rm -rf "$check_backup"' EXIT
  NEXT_PUBLIC_API_URL=/api/v1 NEXT_PUBLIC_AUTH_PORTAL= ESTUDE_APP_ROLE= NEXT_DIST_DIR=.next npm run build
  ;;
 frontend-lint)
  cd ../estude-frontend
  mapfile -t check_files < <(git ls-files -m -o --exclude-standard -- '*.ts' '*.tsx' '*.mjs')
  ./node_modules/.bin/eslint "${check_files[@]}"
  ;;
 admin-checks)
  cd ../estude-saas-admin
  npm test
  npm run typecheck
  npm run lint
  ;;
 admin-build)
  cd ../estude-saas-admin
  NEXT_DIST_DIR=.next-console-test npm run build
  ;;
 console-browser)
  ESTUDE_CONSOLE_BROWSER=1 ESTUDE_G12_BROWSER=1 ESTUDE_TEST_RUN=TestSaaSConsole bash scripts/test-g01.sh
  ;;
 *) echo "Unknown check: $check_name" >&2;exit 2 ;;
 esac
) > "$check_dir/$check_name.txt" 2>&1
check_result=$?
printf '%s\n' "$check_result" > "$check_dir/$check_name.exit"
tail -8 "$check_dir/$check_name.txt"
exit "$check_result"
