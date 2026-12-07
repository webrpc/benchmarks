#!/usr/bin/env bash
# Builds, runs the whole benchmark and renders charts. Flags pass through to cmd/bench (see -h).
set -euo pipefail
cd "$(dirname "$0")/.."
# cmd/bench prints the run directory on stdout and logs to stderr.
run_dir=$(go run ./cmd/bench "$@")
scripts/micro.sh "$run_dir" >&2
go run ./cmd/charts -summary "$run_dir/summary.json"
echo "charts: $run_dir/charts/index.html"
