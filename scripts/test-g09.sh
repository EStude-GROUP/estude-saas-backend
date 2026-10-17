#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export GOMEMLIMIT="${GOMEMLIMIT:-256MiB}"
# Reclaim the large account-import fixture before starting Chrome. Both passes
# still use real isolated Go/PostgreSQL/Redis/S3/SMTP services and all assertions.
if [ "${ESTUDE_G09_API_ONLY:-0}" = "1" ];then
 ESTUDE_G02_BROWSER=0 bash scripts/test-g01.sh
else
 if [ "${ESTUDE_G09_SKIP_BUILD:-0}" != "1" ];then bash scripts/g09/check.sh frontend-build;fi
 ESTUDE_G02_BROWSER=0 bash scripts/test-g01.sh
 export ESTUDE_BROWSER_PRODUCTION=1 ESTUDE_G03_BROWSER=1 ESTUDE_G04_BROWSER=1 ESTUDE_G05_BROWSER=1 ESTUDE_G06_BROWSER=1 ESTUDE_G07_BROWSER=1 ESTUDE_G08_BROWSER=1 ESTUDE_G09_BROWSER=1
 ESTUDE_TEST_RUN='TestG02Identity/chrome_four_portals_and_cross_tab_ui' bash scripts/test-g02.sh
fi
