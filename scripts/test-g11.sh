#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
docker compose -f compose.test.yml build postgres
if [ "${ESTUDE_G11_API_ONLY:-0}" = "1" ];then
 bash scripts/g11/check.sh integration
else
 for check_name in go-checks frontend-unit frontend-lint frontend-build integration final-api browser docker-build container-smoke;do bash scripts/g11/check.sh "$check_name";done
fi
