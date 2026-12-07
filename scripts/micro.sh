#!/usr/bin/env bash
# Runs the Go codec microbenchmarks and saves the raw output: scripts/micro.sh [run dir].
set -euo pipefail
cd "$(dirname "$0")/.."
if [ -n "${1:-}" ]; then
  out="$1/micro.txt"
else
  mkdir -p results
  out="results/micro-$(date -u +%Y-%m-%dT%H%M%SZ).txt"
fi
go test -run '^$' -bench . -benchmem -count 5 ./micro | tee "$out"
echo "saved $out"
