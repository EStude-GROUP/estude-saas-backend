#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
test -f ../estude-frontend/node_modules/next/dist/bin/next || { echo 'G02 browser test requires the frontend checkout and npm ci' >&2; exit 1; }
command -v google-chrome >/dev/null || { echo 'G02 browser test requires Google Chrome' >&2; exit 1; }
if [ ! -d scripts/g02/tooling/node_modules/playwright-core ]; then
  npm ci --prefix scripts/g02/tooling --ignore-scripts --no-audit --no-fund
fi
export ESTUDE_G02_BROWSER=1
bash scripts/test-g01.sh
