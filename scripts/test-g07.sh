#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [ "${ESTUDE_G07_API_ONLY:-0}" = "1" ];then
 bash scripts/test-g01.sh
else
 if [ "${ESTUDE_G07_SKIP_BUILD:-0}" != "1" ];then bash scripts/g07/check.sh frontend-build;fi
 export ESTUDE_BROWSER_PRODUCTION=1 ESTUDE_G03_BROWSER=1 ESTUDE_G04_BROWSER=1 ESTUDE_G05_BROWSER=1 ESTUDE_G06_BROWSER=1 ESTUDE_G07_BROWSER=1
 bash scripts/test-g02.sh
fi
