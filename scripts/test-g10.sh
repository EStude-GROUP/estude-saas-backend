#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
docker compose -f compose.test.yml build postgres
if [ "${ESTUDE_G10_API_ONLY:-0}" = "1" ];then
 bash scripts/g10/check.sh integration
else
 bash scripts/g10/check.sh frontend-build
 bash scripts/g10/check.sh integration
 bash scripts/g10/check.sh browser
fi
