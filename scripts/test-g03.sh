#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
bash scripts/g03/check.sh frontend-build
export ESTUDE_BROWSER_PRODUCTION=1
export ESTUDE_G03_BROWSER=1
bash scripts/test-g02.sh
