#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [ "${ESTUDE_G12_API_ONLY:-0}" = "1" ];then
 bash scripts/g12/check.sh final-api
else
 for check_name in go-checks frontend-unit frontend-lint frontend-build admin-checks admin-build integration final-api browser console-browser docker-build container-smoke;do bash scripts/g12/check.sh "$check_name";done
fi
