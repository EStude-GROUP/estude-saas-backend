#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
console_root="$PWD"
console_backup="$(mktemp -d)"
cp ../estude-saas-admin/tsconfig.json ../estude-saas-admin/next-env.d.ts "$console_backup/"
cleanup(){ cp "$console_backup/tsconfig.json" "$console_root/../estude-saas-admin/tsconfig.json"; cp "$console_backup/next-env.d.ts" "$console_root/../estude-saas-admin/next-env.d.ts"; rm -rf "$console_backup"; }
trap cleanup EXIT
(
 cd ../estude-saas-admin
 npm test
 npm run typecheck
 npm run lint
 NEXT_DIST_DIR=.next-console-test npm run build
)
ESTUDE_TEST_RUN='TestSaaS(Console|TenantAdminPasswords)' bash scripts/test-g01.sh
