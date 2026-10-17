#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
node scripts/inventory-legacy.cjs
node scripts/plan-migration.cjs
node scripts/g00/extract-contracts.cjs
node scripts/g00/design-data.cjs
node scripts/g00/build-fixtures.cjs
node scripts/g00/enrich-inventory.cjs
node scripts/g00/verify.cjs
