#!/usr/bin/env bash
# Builds, runs the whole benchmark and renders charts. Flags pass through to cmd/bench (see -h).
set -euo pipefail
cd "$(dirname "$0")/.."
go run ./cmd/bench "$@"
summary=$(ls -dt results/*/ | head -1)summary.json
go run ./cmd/charts -summary "$summary"
echo "charts: $(dirname "$summary")/charts/index.html"
